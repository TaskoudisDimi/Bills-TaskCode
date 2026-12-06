package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/firestore"
	firebasesdk "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"github.com/dimitris-taskou/cost-calculator/internal/agent"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type AgentHandler struct {
	fs           *firestore.Client
	aiKey        string // Gemini API key
	anthropicKey string // Anthropic Claude key (fallback)
	encKey       []byte // 32-byte AES key for card decryption
	app          *firebasesdk.App
}

func NewAgentHandler(fs *firestore.Client, anthropicKey string, app *firebasesdk.App) *AgentHandler {
	var encKey []byte
	if k := os.Getenv("CARD_ENCRYPTION_KEY"); len(k) == 32 {
		encKey = []byte(k)
	}
	aiKey := os.Getenv("GEMINI_API_KEY")
	return &AgentHandler{
		fs:           fs,
		aiKey:        aiKey,
		anthropicKey: anthropicKey,
		encKey:       encKey,
		app:          app,
	}
}

func normProvider(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), "_"))
}

func (h *AgentHandler) loadCookies(ctx context.Context, userID, provider string) []agent.StoredCookie {
	docID := userID + "_" + normProvider(provider)
	doc, err := h.fs.Collection("agentCookies").Doc(docID).Get(ctx)
	if err != nil || !doc.Exists() {
		return nil
	}
	data := doc.Data()
	raw, _ := data["cookies"].(string)
	if raw == "" {
		return nil
	}
	var cookies []agent.StoredCookie
	if json.Unmarshal([]byte(raw), &cookies) != nil {
		return nil
	}
	return cookies
}

func (h *AgentHandler) saveCookies(ctx context.Context, userID, provider string, cookies []agent.StoredCookie) {
	if len(cookies) == 0 {
		return
	}
	raw, err := json.Marshal(cookies)
	if err != nil {
		return
	}
	docID := userID + "_" + normProvider(provider)
	_, _ = h.fs.Collection("agentCookies").Doc(docID).Set(ctx, map[string]any{
		"user_id":  userID,
		"provider": provider,
		"cookies":  string(raw),
		"saved_at": time.Now(),
	})
}

func (h *AgentHandler) sendPushToUser(ctx context.Context, userID, title, body string) {
	if h.app == nil {
		return
	}
	tokenDoc, err := h.fs.Collection("fcmTokens").Doc(userID).Get(ctx)
	if err != nil {
		return
	}
	var td struct {
		Token string `firestore:"token"`
	}
	if tokenDoc.DataTo(&td) != nil || td.Token == "" {
		return
	}
	msgClient, err := h.app.Messaging(ctx)
	if err != nil {
		return
	}
	_, _ = msgClient.Send(ctx, &messaging.Message{
		Token: td.Token,
		Notification: &messaging.Notification{
			Title: title,
			Body:  body,
		},
		Data: map[string]string{"type": "captcha_required"},
		Webpush: &messaging.WebpushConfig{
			Notification: &messaging.WebpushNotification{Icon: "/favicon.png"},
		},
	})
}

type agentStartRequest struct {
	CredentialID string  `json:"credential_id"`
	CardID       string  `json:"card_id"`
	Amount       float64 `json:"amount"`
}

// active jobs: job_id → OTP channel
var (
	otpMu   sync.Mutex
	otpJobs = map[string]chan string{}
)

// Pay starts an AI payment job and streams SSE events back to the frontend.
func (h *AgentHandler) Pay(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	billID := c.Param("billId")

	var req agentStartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()

	// Fetch bill
	billDoc, err := h.fs.Collection("bills").Doc(billID).Get(ctx)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Bill not found"})
		return
	}
	var bill struct {
		UserID       string  `firestore:"user_id"`
		Amount       float64 `firestore:"amount"`
		PaymentCode  string  `firestore:"payment_code"`
		PaymentURL   string  `firestore:"payment_url"`
		UserProvider struct {
			Nickname string `firestore:"nickname"`
			Provider struct {
				Name       string `firestore:"name"`
				PaymentURL string `firestore:"payment_url"`
			} `firestore:"provider"`
		} `firestore:"user_provider"`
	}
	if err := billDoc.DataTo(&bill); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if bill.UserID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
		return
	}

	providerName := bill.UserProvider.Nickname
	if providerName == "" {
		providerName = bill.UserProvider.Provider.Name
	}
	paymentURL := bill.PaymentURL
	if paymentURL == "" {
		paymentURL = bill.UserProvider.Provider.PaymentURL
	}

	// Fetch credential from Firestore
	var credLabel, credUser, credPass string
	if req.CredentialID != "" {
		if credDoc, err := h.fs.Collection("userCredentials").Doc(req.CredentialID).Get(ctx); err == nil {
			var cred struct {
				UserID   string `firestore:"user_id"`
				Label    string `firestore:"label"`
				Username string `firestore:"username"`
				Password string `firestore:"password"`
			}
			if credDoc.DataTo(&cred) == nil && cred.UserID == userID {
				credLabel = cred.Label
				credUser = cred.Username
				credPass = cred.Password
			}
		}
	}

	// Fetch card from Firestore and decrypt
	var cardNum, cardExpiry, cardCVV, cardHolder string
	if req.CardID != "" && len(h.encKey) == 32 {
		if cardDoc, err := h.fs.Collection("cards").Doc(req.CardID).Get(ctx); err == nil {
			data := cardDoc.Data()
			if uid, _ := data["user_id"].(string); uid == userID {
				cardNum = h.decryptField(data, "number_enc")
				cardExpiry = h.decryptField(data, "expiry_enc")
				cardCVV = h.decryptField(data, "cvv_enc")
				if cn, ok := data["cardholder_name"].(string); ok {
					cardHolder = cn
				}
			}
		}
	}

	jobID := uuid.New().String()
	otpCh := make(chan string, 1)
	otpMu.Lock()
	otpJobs[jobID] = otpCh
	otpMu.Unlock()

	finalAmount := bill.Amount
	if req.Amount > 0 {
		finalAmount = req.Amount
	}

	storedCookies := h.loadCookies(ctx, userID, providerName)

	cfg := agent.JobConfig{
		JobID:         jobID,
		APIKey:        h.aiKey,
		AnthropicKey:  h.anthropicKey,
		ProviderName:  providerName,
		Amount:        finalAmount,
		PaymentCode:   bill.PaymentCode,
		PaymentURL:    paymentURL,
		CredLabel:     credLabel,
		CredUser:      credUser,
		CredPass:      credPass,
		CardNumber:    cardNum,
		CardExpiry:    cardExpiry,
		CardCVV:       cardCVV,
		CardHolder:    cardHolder,
		OTPCh:         otpCh,
		StoredCookies: storedCookies,
	}

	now := time.Now()
	jobRef := h.fs.Collection("agentJobs").Doc(jobID)
	_, _ = jobRef.Set(ctx, map[string]any{
		"user_id":       userID,
		"bill_id":       billID,
		"provider_name": providerName,
		"amount":        finalAmount,
		"status":        "running",
		"events":        []any{},
		"created_at":    now,
		"updated_at":    now,
	})

	// Set SSE headers
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Header("Connection", "keep-alive")

	out := make(chan agent.Event, 32)

	go func() {
		defer close(out)
		defer func() {
			otpMu.Lock()
			delete(otpJobs, jobID)
			otpMu.Unlock()
		}()
		agent.RunLoop(c.Request.Context(), cfg, out)
	}()

	var collectedEvents []map[string]any
	finalStatus := "error"

	for ev := range out {
		// Intercept cookie events — store in Firestore, never forward to SSE
		if ev.Type == "cookies" {
			go h.saveCookies(context.Background(), userID, providerName, ev.Cookies)
			continue
		}

		b, _ := json.Marshal(ev)
		fmt.Fprintf(c.Writer, "data: %s\n\n", b)
		c.Writer.Flush()

		if ev.Message != "" || ev.Type == "success" || ev.Type == "error" || ev.Type == "captcha_required" {
			collectedEvents = append(collectedEvents, map[string]any{
				"type":    ev.Type,
				"message": ev.Message,
				"ref":     ev.Ref,
				"ts":      time.Now(),
			})
		}
		if ev.Type == "success" {
			finalStatus = "success"
		}
		if ev.Type == "captcha_required" {
			finalStatus = "captcha"
			go h.sendPushToUser(context.Background(), userID,
				"Απαιτείται χειροκίνητη σύνδεση",
				fmt.Sprintf("CAPTCHA εντοπίστηκε για %s. Ανοίξτε την εφαρμογή για να προχωρήσετε.", providerName))
		}
	}

	_, _ = jobRef.Update(context.Background(), []firestore.Update{
		{Path: "status", Value: finalStatus},
		{Path: "events", Value: collectedEvents},
		{Path: "updated_at", Value: time.Now()},
	})

	fmt.Fprintf(c.Writer, "data: {\"type\":\"done\"}\n\n")
	c.Writer.Flush()
}

// ListJobs returns the authenticated user's past agent job records.
func (h *AgentHandler) ListJobs(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := c.Request.Context()

	iter := h.fs.Collection("agentJobs").
		Where("user_id", "==", userID).
		OrderBy("created_at", firestore.Desc).
		Limit(50).
		Documents(ctx)
	defer iter.Stop()

	type jobRow struct {
		ID           string         `json:"id"`
		BillID       string         `json:"bill_id"`
		ProviderName string         `json:"provider_name"`
		Amount       float64        `json:"amount"`
		Status       string         `json:"status"`
		CreatedAt    time.Time      `json:"created_at"`
		Events       []map[string]any `json:"events"`
	}

	var rows []jobRow
	for {
		doc, err := iter.Next()
		if err != nil {
			break
		}
		d := doc.Data()
		row := jobRow{
			ID:           doc.Ref.ID,
			BillID:       strVal(d["bill_id"]),
			ProviderName: strVal(d["provider_name"]),
			Amount:       floatVal(d["amount"]),
			Status:       strVal(d["status"]),
			CreatedAt:    timeVal(d["created_at"]),
		}
		if evs, ok := d["events"].([]any); ok {
			for _, e := range evs {
				if m, ok := e.(map[string]any); ok {
					row.Events = append(row.Events, m)
				}
			}
		}
		rows = append(rows, row)
	}
	if rows == nil {
		rows = []jobRow{}
	}
	c.JSON(http.StatusOK, rows)
}

func strVal(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func floatVal(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func timeVal(v any) time.Time {
	if t, ok := v.(time.Time); ok {
		return t
	}
	return time.Time{}
}

// SubmitOTP forwards an OTP to the waiting agent job.
func (h *AgentHandler) SubmitOTP(c *gin.Context) {
	jobID := c.Param("jobId")
	var body struct {
		OTP string `json:"otp"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	otpMu.Lock()
	ch, ok := otpJobs[jobID]
	otpMu.Unlock()

	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
		return
	}
	select {
	case ch <- body.OTP:
		c.JSON(http.StatusOK, gin.H{"ok": true})
	default:
		c.JSON(http.StatusConflict, gin.H{"error": "OTP already submitted"})
	}
}

// GetCredentials returns the user's credential list (labels only) for the agent UI.
func (h *AgentHandler) GetCredentials(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	docs, err := h.fs.Collection("userCredentials").
		Where("user_id", "==", userID).
		OrderBy("created_at", firestore.Desc).
		Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	type credSummary struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		URL   string `json:"url"`
	}
	result := make([]credSummary, 0, len(docs))
	for _, d := range docs {
		data := d.Data()
		label, _ := data["label"].(string)
		url, _ := data["url"].(string)
		result = append(result, credSummary{ID: d.Ref.ID, Label: label, URL: url})
	}
	c.JSON(http.StatusOK, result)
}

func (h *AgentHandler) decryptField(data map[string]any, field string) string {
	enc, _ := data[field].(string)
	if enc == "" || len(h.encKey) != 32 {
		return ""
	}
	plain, err := agent.Decrypt(h.encKey, enc)
	if err != nil {
		return ""
	}
	return plain
}
