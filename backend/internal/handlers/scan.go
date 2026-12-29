package handlers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/gin-gonic/gin"
)

var scanHTTPClient = &http.Client{Timeout: 45 * time.Second}

// dailyScanLimit is the maximum AI scan calls a user can make per day across all scan endpoints.
const dailyScanLimit = 30

type ScanHandler struct {
	apiKey string
	fs     *firestore.Client
}

func NewScanHandler(apiKey string, fs *firestore.Client) *ScanHandler {
	return &ScanHandler{apiKey: apiKey, fs: fs}
}

// checkRateLimit returns (allowed, currentCount, error).
// It increments the counter on the first call and resets it daily.
func (h *ScanHandler) checkRateLimit(ctx context.Context, userID string) (bool, int, error) {
	if h.fs == nil {
		return true, 0, nil
	}
	today := time.Now().UTC().Format("2006-01-02")
	docRef := h.fs.Collection("scanUsage").Doc(userID + "_" + today)

	var count int
	err := h.fs.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		doc, err := tx.Get(docRef)
		if err != nil {
			// First scan of the day
			return tx.Set(docRef, map[string]interface{}{
				"user_id":    userID,
				"date":       today,
				"count":      1,
				"expires_at": time.Now().UTC().Add(48 * time.Hour), // TTL-ish
			})
		}
		var data struct {
			Count int `firestore:"count"`
		}
		if err := doc.DataTo(&data); err != nil {
			return err
		}
		count = data.Count
		if count >= dailyScanLimit {
			return nil // will check outside
		}
		return tx.Update(docRef, []firestore.Update{{Path: "count", Value: count + 1}})
	})
	if err != nil {
		return true, 0, err // fail open
	}
	return count < dailyScanLimit, count + 1, nil
}

type ScanResult struct {
	ProviderName string   `json:"provider_name"`
	Amount       *float64 `json:"amount"`
	DueDate      string   `json:"due_date"`
	IssuedDate   string   `json:"issued_date"`
	Notes        string   `json:"notes"`
	PaymentCode  string   `json:"payment_code"`
}

func (h *ScanHandler) ScanEmails(c *gin.Context) {
	if h.apiKey == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "bill scanning is not configured"})
		return
	}
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()
	// Each email in the batch counts as 1 scan call
	if allowed, used, _ := h.checkRateLimit(ctx, userID); !allowed {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": fmt.Sprintf("daily scan limit reached (%d/%d)", used, dailyScanLimit)})
		return
	}

	var req struct {
		Emails []struct {
			Subject string `json:"subject"`
			From    string `json:"from"`
			Body    string `json:"body"`
			Date    string `json:"date"`
		} `json:"emails" binding:"required,min=1,max=20"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	results := make([]*ScanResult, 0, len(req.Emails))
	for _, e := range req.Emails {
		content := fmt.Sprintf("Subject: %s\nFrom: %s\nDate: %s\n\n%s", e.Subject, e.From, e.Date, e.Body)
		result, err := extractBillFromEmail(h.apiKey, content)
		if err != nil || result == nil || result.Amount == nil {
			results = append(results, nil)
			continue
		}
		results = append(results, result)
	}

	c.JSON(http.StatusOK, results)
}

func (h *ScanHandler) ParseEmail(c *gin.Context) {
	if h.apiKey == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "bill scanning is not configured"})
		return
	}
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()
	if allowed, used, _ := h.checkRateLimit(ctx, userID); !allowed {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": fmt.Sprintf("daily scan limit reached (%d/%d)", used, dailyScanLimit)})
		return
	}

	var req struct {
		Content string `json:"content" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	result, err := extractBillFromEmail(h.apiKey, req.Content)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not parse email: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *ScanHandler) ScanBill(c *gin.Context) {
	if h.apiKey == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "bill scanning is not configured"})
		return
	}
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()
	if allowed, used, _ := h.checkRateLimit(ctx, userID); !allowed {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": fmt.Sprintf("daily scan limit reached (%d/%d)", used, dailyScanLimit)})
		return
	}

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "file is required"})
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, 10<<20)) // 10 MB limit
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not read file"})
		return
	}

	mediaType := detectMediaType(header.Filename, header.Header.Get("Content-Type"))
	encoded := base64.StdEncoding.EncodeToString(data)

	result, err := extractBillFromFile(h.apiKey, encoded, mediaType)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not analyse file: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, result)
}

func detectMediaType(filename, contentType string) string {
	if contentType != "" && contentType != "application/octet-stream" {
		return contentType
	}
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".pdf":
		return "application/pdf"
	default:
		return "image/jpeg"
	}
}

// scanModel is the Gemini model that reads bills. Free tier is enough for
// the daily per-user limit above. GEMINI_SCAN_MODEL overrides it.
func scanModel() string {
	if m := strings.TrimSpace(os.Getenv("GEMINI_SCAN_MODEL")); m != "" {
		return m
	}
	return "gemini-3.5-flash-lite"
}

const scanFields = `{"provider_name":"company or issuer name","amount":0.00,"due_date":"YYYY-MM-DD","issued_date":"YYYY-MM-DD","notes":"brief note","payment_code":"RF code or payment reference number if present, else empty string"}`

const scanSystem = "You extract billing information from Greek and English utility bills, invoices and payment notices. " +
	"amount is the total amount due in EUR as a number. due_date is the payment deadline. " +
	"payment_code is the RF code (starts with RF) or the electronic payment code; copy it exactly, without spaces. " +
	"Return ONLY valid JSON."

// extractBillFromFile reads a photo or PDF of a bill.
func extractBillFromFile(apiKey, base64Data, mediaType string) (*ScanResult, error) {
	return callGeminiScan(apiKey, []map[string]any{
		{"inline_data": map[string]any{"mime_type": mediaType, "data": base64Data}},
		{"text": "Extract billing information from this document. Return ONLY this JSON (null for any field you cannot find):\n" + scanFields},
	})
}

// extractBillFromEmail reads the text of a bill notification email.
func extractBillFromEmail(apiKey, emailContent string) (*ScanResult, error) {
	return callGeminiScan(apiKey, []map[string]any{
		{"text": "Extract billing information from this email. Return ONLY this JSON (null for any field you cannot find):\n" + scanFields + "\n\nEmail content:\n" + emailContent},
	})
}

func callGeminiScan(apiKey string, parts []map[string]any) (*ScanResult, error) {
	body := map[string]any{
		"system_instruction": map[string]any{"parts": []map[string]any{{"text": scanSystem}}},
		"contents":           []map[string]any{{"role": "user", "parts": parts}},
		"generationConfig": map[string]any{
			"maxOutputTokens":  1024,
			"temperature":      0,
			"responseMimeType": "application/json",
		},
	}
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	// Key in a header, never in the URL, so it cannot leak through error text.
	url := "https://generativelanguage.googleapis.com/v1beta/models/" + scanModel() + ":generateContent"
	req, err := http.NewRequest("POST", url, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)

	resp, err := scanHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("AI request failed")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		msg := string(b)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return nil, fmt.Errorf("AI API error %d: %s", resp.StatusCode, strings.ReplaceAll(msg, apiKey, "[redacted]"))
	}

	var gr struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(b, &gr); err != nil {
		return nil, err
	}
	if len(gr.Candidates) == 0 || len(gr.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("empty AI response")
	}
	var sb strings.Builder
	for _, p := range gr.Candidates[0].Content.Parts {
		sb.WriteString(p.Text)
	}
	return parseScanJSON(sb.String())
}

func parseScanJSON(text string) (*ScanResult, error) {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	text = strings.TrimSpace(text)
	var result ScanResult
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return nil, fmt.Errorf("could not parse AI response")
	}
	result.PaymentCode = strings.ReplaceAll(strings.TrimSpace(result.PaymentCode), " ", "")
	return &result, nil
}
