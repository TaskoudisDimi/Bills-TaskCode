package handlers

import (
	"context"
	"net/http"

	"cloud.google.com/go/firestore"
	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type SettingsHandler struct {
	fs *firestore.Client
}

func NewSettingsHandler(fs *firestore.Client) *SettingsHandler {
	return &SettingsHandler{fs: fs}
}

type UserSettings struct {
	NotifEnabled bool               `json:"notif_enabled" firestore:"notif_enabled"`
	NotifDays    int                `json:"notif_days" firestore:"notif_days"`
	Currency     string             `json:"currency" firestore:"currency"`
	BudgetLimits map[string]float64 `json:"budget_limits" firestore:"budget_limits"`
	// PayDay is the day of month (1–31) salary arrives; 0 = not set.
	PayDay int `json:"pay_day" firestore:"pay_day"`
	// PriceAlerts: nil (never set) means enabled.
	PriceAlerts *bool `json:"price_alerts" firestore:"price_alerts"`
	// StandingOrderAlerts: push the day before a standing order is charged.
	// nil (never set) means enabled.
	StandingOrderAlerts *bool `json:"standing_order_alerts" firestore:"standing_order_alerts"`
}

func (h *SettingsHandler) GetSettings(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	doc, err := h.fs.Collection("userSettings").Doc(userID).Get(ctx)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			c.JSON(http.StatusOK, UserSettings{NotifEnabled: false, NotifDays: 3, Currency: "EUR"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var s UserSettings
	doc.DataTo(&s)
	if s.Currency == "" {
		s.Currency = "EUR"
	}
	if s.NotifDays == 0 {
		s.NotifDays = 3
	}
	c.JSON(http.StatusOK, s)
}

func (h *SettingsHandler) UpdateSettings(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	var req UserSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.Currency == "" {
		req.Currency = "EUR"
	}
	if req.NotifDays <= 0 {
		req.NotifDays = 3
	}
	if req.PayDay < 0 || req.PayDay > 31 {
		req.PayDay = 0
	}

	if _, err := h.fs.Collection("userSettings").Doc(userID).Set(ctx, req); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, req)
}

// DeleteAccount removes all user data from Firestore (Firebase Auth deletion happens on the frontend)
func (h *SettingsHandler) DeleteAccount(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	collections := []string{"bills", "userProviders", "userProviderTemplates", "expenses", "income", "fcmTokens", "members", "bankConnections", "bankTransactions", "bankAuthStates", "settlements", "inboundAddresses", "inboxItems", "inboundUsage"}

	for _, col := range collections {
		docs, err := h.fs.Collection(col).Where("user_id", "==", userID).Documents(ctx).GetAll()
		if err != nil {
			continue
		}
		// A batch holds at most 500 writes.
		for start := 0; start < len(docs); start += 400 {
			batch := h.fs.Batch()
			for _, d := range docs[start:min(start+400, len(docs))] {
				batch.Delete(d.Ref)
			}
			if _, err := batch.Commit(ctx); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "could not delete account data"})
				return
			}
		}
	}

	// Delete settings doc
	if _, err := h.fs.Collection("userSettings").Doc(userID).Delete(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not delete account settings"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}
