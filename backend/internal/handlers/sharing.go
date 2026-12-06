package handlers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/dimitris-taskou/cost-calculator/internal/models"
	"github.com/gin-gonic/gin"
)

type SharingHandler struct {
	fs *firestore.Client
}

func NewSharingHandler(fs *firestore.Client) *SharingHandler {
	return &SharingHandler{fs: fs}
}

func (h *SharingHandler) col() *firestore.CollectionRef {
	return h.fs.Collection("sharedAccess")
}

// GenerateInvite creates a pending invite with an 8-char hex code, valid 48h
func (h *SharingHandler) GenerateInvite(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	userEmail, _ := c.Get("user_email")
	ownerDisplay, _ := userEmail.(string)
	ctx := context.Background()

	var req struct {
		Permission     string   `json:"permission" binding:"required,oneof=read write"`
		ProviderFilter []string `json:"provider_filter"` // empty = all bills
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not generate code"})
		return
	}
	code := hex.EncodeToString(b)

	filter := req.ProviderFilter
	if filter == nil {
		filter = []string{}
	}

	now := time.Now()
	sa := models.SharedAccess{
		OwnerUID:        userID,
		OwnerDisplay:    ownerDisplay,
		Permission:      req.Permission,
		Status:          "pending",
		InviteCode:      code,
		InviteExpiresAt: now.Add(48 * time.Hour),
		ProviderFilter:  filter,
		CreatedAt:       now,
	}

	ref, _, err := h.col().Add(ctx, sa)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create invite"})
		return
	}
	sa.ID = ref.ID
	c.JSON(http.StatusCreated, sa)
}

// AcceptInvite activates a pending invite by code
func (h *SharingHandler) AcceptInvite(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	var req struct {
		Code string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	docs, err := h.col().
		Where("invite_code", "==", req.Code).
		Where("status", "==", "pending").
		Documents(ctx).GetAll()
	if err != nil || len(docs) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "invite not found or already used"})
		return
	}

	doc := docs[0]
	var sa models.SharedAccess
	doc.DataTo(&sa)
	sa.ID = doc.Ref.ID

	if sa.OwnerUID == userID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cannot accept your own invite"})
		return
	}
	if time.Now().After(sa.InviteExpiresAt) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invite expired"})
		return
	}

	now := time.Now()
	sa.SharedWithUID = userID
	sa.Status = "active"
	sa.AcceptedAt = &now

	if _, err := doc.Ref.Update(ctx, []firestore.Update{
		{Path: "shared_with_uid", Value: userID},
		{Path: "status", Value: "active"},
		{Path: "accepted_at", Value: now},
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not accept invite"})
		return
	}
	c.JSON(http.StatusOK, sa)
}

// ListShares returns all shares the user created or accepted
func (h *SharingHandler) ListShares(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	owned, err := h.col().Where("owner_uid", "==", userID).Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	granted, err := h.col().
		Where("shared_with_uid", "==", userID).
		Where("status", "==", "active").
		Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	result := make([]models.SharedAccess, 0, len(owned)+len(granted))
	for _, d := range owned {
		var sa models.SharedAccess
		d.DataTo(&sa)
		sa.ID = d.Ref.ID
		result = append(result, sa)
	}
	for _, d := range granted {
		var sa models.SharedAccess
		d.DataTo(&sa)
		sa.ID = d.Ref.ID
		result = append(result, sa)
	}
	c.JSON(http.StatusOK, result)
}

// RevokeAccess deletes a share; only owner or grantee can revoke
func (h *SharingHandler) RevokeAccess(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	id := c.Param("id")
	ctx := context.Background()

	doc, err := h.col().Doc(id).Get(ctx)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	var sa models.SharedAccess
	doc.DataTo(&sa)
	if sa.OwnerUID != userID && sa.SharedWithUID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}
	if _, err := h.col().Doc(id).Delete(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not revoke"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "revoked"})
}
