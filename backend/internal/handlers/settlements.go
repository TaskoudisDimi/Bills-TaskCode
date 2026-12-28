package handlers

import (
	"context"
	"net/http"
	"sort"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/dimitris-taskou/cost-calculator/internal/models"
	"github.com/gin-gonic/gin"
)

// SettlementsHandler records repayments between household members, so the
// "who owes whom" balance for a month can be zeroed out.
type SettlementsHandler struct {
	fs *firestore.Client
}

func NewSettlementsHandler(fs *firestore.Client) *SettlementsHandler {
	return &SettlementsHandler{fs: fs}
}

// GET /api/settlements?month=YYYY-MM
func (h *SettlementsHandler) List(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	q := h.fs.Collection("settlements").Where("user_id", "==", userID)
	if m := c.Query("month"); m != "" {
		q = q.Where("month", "==", m)
	}
	docs, err := q.Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	out := make([]models.Settlement, 0, len(docs))
	for _, d := range docs {
		var s models.Settlement
		if d.DataTo(&s) == nil {
			s.ID = d.Ref.ID
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	c.JSON(http.StatusOK, out)
}

// POST /api/settlements
func (h *SettlementsHandler) Create(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	var req struct {
		Month        string  `json:"month" binding:"required"`
		FromMemberID string  `json:"from_member_id" binding:"required"`
		ToMemberID   string  `json:"to_member_id" binding:"required"`
		Amount       float64 `json:"amount" binding:"required,gt=0"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if _, err := time.Parse("2006-01", req.Month); err != nil || req.FromMemberID == req.ToMemberID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid settlement"})
		return
	}
	// Both members must belong to this user
	for _, mid := range []string{req.FromMemberID, req.ToMemberID} {
		doc, err := h.fs.Collection("members").Doc(mid).Get(ctx)
		if err != nil || doc.Data()["user_id"] != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "member not found"})
			return
		}
	}

	s := models.Settlement{
		UserID:       userID,
		Month:        req.Month,
		FromMemberID: req.FromMemberID,
		ToMemberID:   req.ToMemberID,
		Amount:       req.Amount,
		CreatedAt:    time.Now(),
	}
	ref, _, err := h.fs.Collection("settlements").Add(ctx, s)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not save settlement"})
		return
	}
	s.ID = ref.ID
	c.JSON(http.StatusCreated, s)
}

// DELETE /api/settlements/:id
func (h *SettlementsHandler) Delete(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()
	ref := h.fs.Collection("settlements").Doc(c.Param("id"))

	doc, err := ref.Get(ctx)
	if err != nil || doc.Data()["user_id"] != userID {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	if _, err := ref.Delete(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not delete"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
