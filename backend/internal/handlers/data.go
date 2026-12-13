package handlers

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"firebase.google.com/go/v4/auth"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type DataHandler struct {
	fs         *firestore.Client
	authClient *auth.Client
}

func NewDataHandler(fs *firestore.Client, authClient *auth.Client) *DataHandler {
	return &DataHandler{fs: fs, authClient: authClient}
}

// Bills CSV columns: provider, amount, due_date, status, payment_code, notes, recurring, auto_pay
var billsCSVHeader = []string{"provider", "amount", "due_date", "issued_date", "status", "payment_code", "notes", "recurring", "auto_pay"}

// Expenses CSV columns: name, amount, month, category, status, store, notes, planned_date
var expensesCSVHeader = []string{"name", "amount", "month", "category", "status", "store", "notes", "planned_date"}

func fmtTime(v any) string {
	if t, ok := v.(time.Time); ok && !t.IsZero() {
		return t.Format("2006-01-02")
	}
	return ""
}

func fmtBool(v any) string {
	if b, ok := v.(bool); ok && b {
		return "true"
	}
	return "false"
}

func fmtFloat(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', 2, 64)
	}
	return "0.00"
}

func strField(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// ExportBills returns bills as CSV
func (h *DataHandler) ExportBills(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	docs, err := h.fs.Collection("bills").Where("user_id", "==", userID).Documents(c.Request.Context()).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(billsCSVHeader)
	for _, d := range docs {
		data := d.Data()
		provider := ""
		if up, ok := data["user_provider"].(map[string]any); ok {
			if nick, ok := up["nickname"].(string); ok && nick != "" {
				provider = nick
			} else if prov, ok := up["provider"].(map[string]any); ok {
				provider = strField(prov["name"])
			}
		}
		_ = w.Write([]string{
			provider,
			fmtFloat(data["amount"]),
			fmtTime(data["due_date"]),
			fmtTime(data["issued_date"]),
			strField(data["status"]),
			strField(data["payment_code"]),
			strField(data["notes"]),
			fmtBool(data["recurring"]),
			fmtBool(data["auto_pay"]),
		})
	}
	w.Flush()

	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename=bills.csv")
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

// ExportExpenses returns expenses as CSV
func (h *DataHandler) ExportExpenses(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	docs, err := h.fs.Collection("expenses").Where("user_id", "==", userID).Documents(c.Request.Context()).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(expensesCSVHeader)
	for _, d := range docs {
		data := d.Data()
		_ = w.Write([]string{
			strField(data["name"]),
			fmtFloat(data["amount"]),
			strField(data["month"]),
			strField(data["category"]),
			strField(data["status"]),
			strField(data["store"]),
			strField(data["notes"]),
			fmtTime(data["planned_date"]),
		})
	}
	w.Flush()

	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename=expenses.csv")
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

// ImportBills reads a CSV and creates bills for the authenticated user.
// Required columns: provider, amount, due_date, status
// Optional: issued_date, payment_code, notes, recurring, auto_pay
func (h *DataHandler) ImportBills(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := c.Request.Context()

	file, _, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "αρχείο CSV απαιτείται"})
		return
	}
	defer file.Close()

	r := csv.NewReader(file)
	records, err := r.ReadAll()
	if err != nil || len(records) < 2 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "μη έγκυρο CSV"})
		return
	}

	header := records[0]
	idx := csvIndex(header)

	batch := h.fs.Batch()
	var created, skipped int
	for _, row := range records[1:] {
		if len(row) == 0 || strings.Join(row, "") == "" {
			continue
		}
		amount, parseErr := strconv.ParseFloat(csvCol(row, idx, "amount"), 64)
		if parseErr != nil || amount <= 0 {
			skipped++
			continue
		}
		dueStr := csvCol(row, idx, "due_date")
		dueDate, dateErr := time.Parse("2006-01-02", dueStr)
		if dateErr != nil {
			skipped++
			continue
		}
		doc := map[string]any{
			"user_id":      userID,
			"amount":       amount,
			"due_date":     dueDate,
			"status":       csvColDefault(row, idx, "status", "pending"),
			"payment_code": csvCol(row, idx, "payment_code"),
			"notes":        csvCol(row, idx, "notes"),
			"recurring":    csvCol(row, idx, "recurring") == "true",
			"auto_pay":     csvCol(row, idx, "auto_pay") == "true",
			"imported_at":  time.Now(),
			"created_at":   time.Now(),
			"updated_at":   time.Now(),
			// Store provider name as a simple string field — no user_provider link
			"imported_provider": csvCol(row, idx, "provider"),
		}
		if issuedStr := csvCol(row, idx, "issued_date"); issuedStr != "" {
			if issued, err := time.Parse("2006-01-02", issuedStr); err == nil {
				doc["issued_date"] = issued
			}
		}
		batch.Set(h.fs.Collection("bills").Doc(uuid.New().String()), doc)
		created++
	}

	if created == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("0 έγκυρες γραμμές (παραλείφθηκαν %d)", skipped)})
		return
	}
	if _, err := batch.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"bills_created": created, "skipped": skipped})
}

// ImportExpenses reads a CSV and creates expenses.
// Required: name, amount, month (YYYY-MM), category, status
func (h *DataHandler) ImportExpenses(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := c.Request.Context()

	file, _, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "αρχείο CSV απαιτείται"})
		return
	}
	defer file.Close()

	r := csv.NewReader(file)
	records, err := r.ReadAll()
	if err != nil || len(records) < 2 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "μη έγκυρο CSV"})
		return
	}

	header := records[0]
	idx := csvIndex(header)

	batch := h.fs.Batch()
	var created, skipped int
	for _, row := range records[1:] {
		if len(row) == 0 || strings.Join(row, "") == "" {
			continue
		}
		amount, parseErr := strconv.ParseFloat(csvCol(row, idx, "amount"), 64)
		if parseErr != nil || amount <= 0 {
			skipped++
			continue
		}
		name := csvCol(row, idx, "name")
		month := csvCol(row, idx, "month")
		if name == "" || month == "" {
			skipped++
			continue
		}
		doc := map[string]any{
			"user_id":     userID,
			"name":        name,
			"amount":      amount,
			"month":       month,
			"category":    csvColDefault(row, idx, "category", "other"),
			"status":      csvColDefault(row, idx, "status", "planned"),
			"store":       csvCol(row, idx, "store"),
			"notes":       csvCol(row, idx, "notes"),
			"imported_at": time.Now(),
			"created_at":  time.Now(),
			"updated_at":  time.Now(),
		}
		if pdStr := csvCol(row, idx, "planned_date"); pdStr != "" {
			if pd, err := time.Parse("2006-01-02", pdStr); err == nil {
				doc["planned_date"] = pd
			}
		}
		batch.Set(h.fs.Collection("expenses").Doc(uuid.New().String()), doc)
		created++
	}

	if created == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("0 έγκυρες γραμμές (παραλείφθηκαν %d)", skipped)})
		return
	}
	if _, err := batch.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"expenses_created": created, "skipped": skipped})
}

func csvIndex(header []string) map[string]int {
	m := make(map[string]int, len(header))
	for i, h := range header {
		m[strings.TrimSpace(strings.ToLower(h))] = i
	}
	return m
}

func csvCol(row []string, idx map[string]int, col string) string {
	i, ok := idx[col]
	if !ok || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

func csvColDefault(row []string, idx map[string]int, col, def string) string {
	v := csvCol(row, idx, col)
	if v == "" {
		return def
	}
	return v
}

type transferRequest struct {
	TargetEmail string `json:"target_email" binding:"required"`
	Type        string `json:"type"` // "bills", "expenses", "all" (default: all)
}

func (h *DataHandler) Transfer(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := c.Request.Context()

	var req transferRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Find target user by email
	targetUser, err := h.authClient.GetUserByEmail(ctx, req.TargetEmail)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Δεν βρέθηκε χρήστης με αυτό το email"})
		return
	}
	if targetUser.UID == userID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Δεν μπορείς να στείλεις δεδομένα στον εαυτό σου"})
		return
	}

	transferType := req.Type
	if transferType == "" {
		transferType = "all"
	}

	var billsCount, expensesCount int
	batch := h.fs.Batch()

	if transferType == "bills" || transferType == "all" {
		docs, err := h.fs.Collection("bills").Where("user_id", "==", userID).Documents(ctx).GetAll()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		for _, d := range docs {
			data := d.Data()
			data["user_id"] = targetUser.UID
			data["transferred_from"] = userID
			data["transferred_at"] = time.Now()
			ref := h.fs.Collection("bills").Doc(uuid.New().String())
			batch.Set(ref, data)
			billsCount++
		}
	}

	if transferType == "expenses" || transferType == "all" {
		docs, err := h.fs.Collection("expenses").Where("user_id", "==", userID).Documents(ctx).GetAll()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		for _, d := range docs {
			data := d.Data()
			data["user_id"] = targetUser.UID
			data["transferred_from"] = userID
			data["transferred_at"] = time.Now()
			ref := h.fs.Collection("expenses").Doc(uuid.New().String())
			batch.Set(ref, data)
			expensesCount++
		}
	}

	if _, err := batch.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"bills_transferred":    billsCount,
		"expenses_transferred": expensesCount,
		"target_email":         req.TargetEmail,
	})
}

// AdminTransfer allows admin to transfer data between any two users
func (h *DataHandler) AdminTransfer(c *gin.Context) {
	ctx := c.Request.Context()

	var req struct {
		SourceEmail string `json:"source_email" binding:"required"`
		TargetEmail string `json:"target_email" binding:"required"`
		Type        string `json:"type"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	sourceUser, err := h.authClient.GetUserByEmail(ctx, req.SourceEmail)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Source user not found"})
		return
	}
	targetUser, err := h.authClient.GetUserByEmail(ctx, req.TargetEmail)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Target user not found"})
		return
	}
	if sourceUser.UID == targetUser.UID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Same user"})
		return
	}

	transferType := req.Type
	if transferType == "" {
		transferType = "all"
	}

	var billsCount, expensesCount int
	batch := h.fs.Batch()

	if transferType == "bills" || transferType == "all" {
		docs, err := h.fs.Collection("bills").Where("user_id", "==", sourceUser.UID).Documents(ctx).GetAll()
		if err == nil {
			for _, d := range docs {
				data := d.Data()
				data["user_id"] = targetUser.UID
				data["transferred_from"] = sourceUser.UID
				data["transferred_at"] = time.Now()
				batch.Set(h.fs.Collection("bills").Doc(uuid.New().String()), data)
				billsCount++
			}
		}
	}
	if transferType == "expenses" || transferType == "all" {
		docs, err := h.fs.Collection("expenses").Where("user_id", "==", sourceUser.UID).Documents(ctx).GetAll()
		if err == nil {
			for _, d := range docs {
				data := d.Data()
				data["user_id"] = targetUser.UID
				data["transferred_from"] = sourceUser.UID
				data["transferred_at"] = time.Now()
				batch.Set(h.fs.Collection("expenses").Doc(uuid.New().String()), data)
				expensesCount++
			}
		}
	}

	if _, err := batch.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"bills_transferred":    billsCount,
		"expenses_transferred": expensesCount,
	})
}

func (h *DataHandler) adminUserFromQuery(c *gin.Context) (string, bool) {
	email := c.Query("email")
	if email == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email required"})
		return "", false
	}
	user, err := h.authClient.GetUserByEmail(context.Background(), email)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return "", false
	}
	return user.UID, true
}

func (h *DataHandler) AdminExportBills(c *gin.Context) {
	uid, ok := h.adminUserFromQuery(c)
	if !ok {
		return
	}
	// Temporarily override user_id in context so ExportBills reuses same logic
	c.Set("user_id", uid)
	h.ExportBills(c)
}

func (h *DataHandler) AdminExportExpenses(c *gin.Context) {
	uid, ok := h.adminUserFromQuery(c)
	if !ok {
		return
	}
	c.Set("user_id", uid)
	h.ExportExpenses(c)
}
