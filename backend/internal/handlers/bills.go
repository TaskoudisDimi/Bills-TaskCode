package handlers

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/dimitris-taskou/cost-calculator/internal/models"
	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type BillsHandler struct {
	fs   *firestore.Client
	push *Pusher
}

func NewBillsHandler(fs *firestore.Client, push *Pusher) *BillsHandler {
	return &BillsHandler{fs: fs, push: push}
}

func (h *BillsHandler) bills(ctx context.Context) *firestore.CollectionRef {
	return h.fs.Collection("bills")
}

// canWriteBill returns true if userID is the bill owner, or has active write-access via sharedAccess
func (h *BillsHandler) canWriteBill(ctx context.Context, userID, billOwnerUID string) bool {
	if userID == billOwnerUID {
		return true
	}
	docs, err := h.fs.Collection("sharedAccess").
		Where("owner_uid", "==", billOwnerUID).
		Where("shared_with_uid", "==", userID).
		Documents(ctx).GetAll()
	if err != nil {
		return false
	}
	for _, d := range docs {
		var sa models.SharedAccess
		d.DataTo(&sa)
		if sa.Status == "active" && sa.Permission == "write" {
			return true
		}
	}
	return false
}

func (h *BillsHandler) ListBills(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	// Pagination: ?limit=200&cursor=<RFC3339 due_date of last loaded bill>
	const defaultLimit = 200
	const maxLimit = 500
	limit := defaultLimit
	if l := c.Query("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 && n <= maxLimit {
			limit = n
		}
	}

	// Build query: newest bills first so users always see recent data
	q := h.bills(ctx).
		Where("user_id", "==", userID).
		OrderBy("due_date", firestore.Desc).
		Limit(limit + 1) // fetch one extra to detect hasMore

	if cursorStr := c.Query("cursor"); cursorStr != "" {
		if cursor, err := time.Parse(time.RFC3339, cursorStr); err == nil {
			q = q.StartAfter(cursor)
		}
	}

	docs, err := q.Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	hasMore := len(docs) > limit
	if hasMore {
		docs = docs[:limit]
	}

	bills := make([]models.Bill, 0, len(docs))
	now := time.Now()
	batch := h.fs.Batch()
	hasBatch := false

	for _, d := range docs {
		var b models.Bill
		if err := d.DataTo(&b); err != nil {
			continue
		}
		b.ID = d.Ref.ID
		// Back-fill embedded provider for old bills that lack it
		if b.UserProvider.Provider.Name == "" && b.UserProviderID != "" {
			if upDoc, err := h.fs.Collection("userProviders").Doc(b.UserProviderID).Get(ctx); err == nil {
				var up models.UserProvider
				upDoc.DataTo(&up)
				up.ID = upDoc.Ref.ID
				b.UserProvider = up
			}
		}
		if b.Status == "pending" && now.After(b.DueDate) {
			b.Status = "overdue"
			batch.Update(d.Ref, []firestore.Update{{Path: "status", Value: "overdue"}})
			hasBatch = true
		}
		bills = append(bills, b)
	}

	if hasBatch {
		_, _ = batch.Commit(ctx)
	}

	if hasMore && len(bills) > 0 {
		last := bills[len(bills)-1]
		c.Header("X-Next-Cursor", last.DueDate.Format(time.RFC3339))
	}
	c.Header("X-Has-More", fmt.Sprintf("%t", hasMore))

	// Append bills from accounts sharing with this user (only on first page, no cursor)
	if c.Query("cursor") == "" {
		sharedDocs, _ := h.fs.Collection("sharedAccess").
			Where("shared_with_uid", "==", userID).
			Where("status", "==", "active").
			Documents(ctx).GetAll()

		// Build provider filter set for fast lookup
		for _, sd := range sharedDocs {
			var sa models.SharedAccess
			sd.DataTo(&sa)

			providerSet := make(map[string]bool, len(sa.ProviderFilter))
			for _, pid := range sa.ProviderFilter {
				providerSet[pid] = true
			}

			ownerDocs, err := h.bills(ctx).
				Where("user_id", "==", sa.OwnerUID).
				OrderBy("due_date", firestore.Desc).
				Limit(200).
				Documents(ctx).GetAll()
			if err != nil {
				continue
			}
			for _, d := range ownerDocs {
				var b models.Bill
				if d.DataTo(&b) != nil {
					continue
				}
				// Apply provider filter (empty set = share all)
				if len(providerSet) > 0 && !providerSet[b.UserProviderID] {
					continue
				}
				b.ID = d.Ref.ID
				b.SharedFrom = sa.OwnerDisplay
				b.SharedPermission = sa.Permission
				if b.UserProvider.Provider.Name == "" && b.UserProviderID != "" {
					if upDoc, err := h.fs.Collection("userProviders").Doc(b.UserProviderID).Get(ctx); err == nil {
						var up models.UserProvider
						upDoc.DataTo(&up)
						up.ID = upDoc.Ref.ID
						b.UserProvider = up
					}
				}
				if b.Status == "pending" && now.After(b.DueDate) {
					b.Status = "overdue"
				}
				bills = append(bills, b)
			}
		}

		sort.Slice(bills, func(i, j int) bool {
			return bills[i].DueDate.After(bills[j].DueDate)
		})
	}

	c.JSON(http.StatusOK, bills)
}

type createBillRequest struct {
	UserProviderID string     `json:"user_provider_id" binding:"required"`
	MemberID       string     `json:"member_id"`
	Amount         float64    `json:"amount" binding:"required,gt=0"`
	DueDate        time.Time  `json:"due_date" binding:"required"`
	IssuedDate     *time.Time `json:"issued_date"`
	Notes          string     `json:"notes"`
	PaymentCode    string     `json:"payment_code"`
	PaymentURL     string     `json:"payment_url"`
	Recurring      bool       `json:"recurring"`
	AutoPay        bool       `json:"auto_pay"`
	PaidByMemberID string     `json:"paid_by_member_id"`
	SplitMemberIDs []string   `json:"split_member_ids"`
}

func (h *BillsHandler) CreateBill(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	var req createBillRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Verify user owns this userProvider and embed it
	upDoc, err := h.fs.Collection("userProviders").Doc(req.UserProviderID).Get(ctx)
	if err != nil || upDoc.Data()["user_id"] != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "provider not found"})
		return
	}
	var up models.UserProvider
	upDoc.DataTo(&up)
	up.ID = upDoc.Ref.ID

	// Same provider, same RF: start from the remembered code, or remember a new one.
	req.PaymentCode = strings.TrimSpace(req.PaymentCode)
	if req.PaymentCode == "" {
		if up.PaymentCode == "" {
			// Providers saved before the RF was remembered: use the latest bill's.
			if code := lastPaymentCode(ctx, h.fs, userID, up.ID); code != "" {
				rememberPaymentCode(ctx, h.fs, up.ID, code)
				up.PaymentCode = code
			}
		}
		req.PaymentCode = up.PaymentCode
	} else if req.PaymentCode != up.PaymentCode {
		rememberPaymentCode(ctx, h.fs, up.ID, req.PaymentCode)
		up.PaymentCode = req.PaymentCode
	}

	now := time.Now()
	billStatus := "pending"
	if now.After(req.DueDate) {
		billStatus = "overdue"
	}

	bill := models.Bill{
		UserID:         userID,
		MemberID:       req.MemberID,
		UserProviderID: req.UserProviderID,
		UserProvider:   up,
		Amount:         req.Amount,
		DueDate:        req.DueDate,
		IssuedDate:     req.IssuedDate,
		Status:         billStatus,
		Notes:          req.Notes,
		PaymentCode:    req.PaymentCode,
		PaymentURL:     req.PaymentURL,
		Recurring:      req.Recurring,
		AutoPay:        req.AutoPay,
		PaidByMemberID: req.PaidByMemberID,
		SplitMemberIDs: req.SplitMemberIDs,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	ref, _, err := h.bills(ctx).Add(ctx, bill)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create bill"})
		return
	}
	bill.ID = ref.ID
	if h.push != nil {
		go h.push.CheckPriceIncrease(bill)
	}
	c.JSON(http.StatusCreated, bill)
}

func (h *BillsHandler) UpdateBill(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	id := c.Param("id")
	ctx := context.Background()

	doc, err := h.bills(ctx).Doc(id).Get(ctx)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	var bill models.Bill
	doc.DataTo(&bill)
	if !h.canWriteBill(ctx, userID, bill.UserID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}

	var req struct {
		Amount         *float64   `json:"amount"`
		DueDate        *time.Time `json:"due_date"`
		IssuedDate     *time.Time `json:"issued_date"`
		Notes          *string    `json:"notes"`
		PaymentCode    *string    `json:"payment_code"`
		PaymentURL     *string    `json:"payment_url"`
		PaymentCardID  *string    `json:"payment_card_id"`
		AutoPay        *bool      `json:"auto_pay"`
		MemberID       *string    `json:"member_id"`
		AttachmentURL  *string    `json:"attachment_url"`
		PaidByMemberID *string    `json:"paid_by_member_id"`
		SplitMemberIDs *[]string  `json:"split_member_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	updates := []firestore.Update{{Path: "updated_at", Value: time.Now()}}
	if req.Amount != nil {
		bill.Amount = *req.Amount
		updates = append(updates, firestore.Update{Path: "amount", Value: *req.Amount})
	}
	if req.DueDate != nil {
		bill.DueDate = *req.DueDate
		updates = append(updates, firestore.Update{Path: "due_date", Value: *req.DueDate})
		// Recalculate status when due_date changes (don't touch paid bills)
		if bill.Status != "paid" {
			newStatus := "pending"
			if req.DueDate.Before(time.Now()) {
				newStatus = "overdue"
			}
			bill.Status = newStatus
			updates = append(updates, firestore.Update{Path: "status", Value: newStatus})
		}
	}
	if req.IssuedDate != nil {
		bill.IssuedDate = req.IssuedDate
		updates = append(updates, firestore.Update{Path: "issued_date", Value: req.IssuedDate})
	}
	if req.Notes != nil {
		bill.Notes = *req.Notes
		updates = append(updates, firestore.Update{Path: "notes", Value: *req.Notes})
	}
	if req.PaymentCode != nil {
		code := strings.TrimSpace(*req.PaymentCode)
		bill.PaymentCode = code
		updates = append(updates, firestore.Update{Path: "payment_code", Value: code})
		if code != "" && bill.UserProviderID != "" {
			rememberPaymentCode(ctx, h.fs, bill.UserProviderID, code)
		}
	}
	if req.MemberID != nil {
		bill.MemberID = *req.MemberID
		updates = append(updates, firestore.Update{Path: "member_id", Value: *req.MemberID})
	}
	if req.PaymentCardID != nil {
		bill.PaymentCardID = *req.PaymentCardID
		updates = append(updates, firestore.Update{Path: "payment_card_id", Value: *req.PaymentCardID})
	}
	if req.AutoPay != nil {
		bill.AutoPay = *req.AutoPay
		updates = append(updates, firestore.Update{Path: "auto_pay", Value: *req.AutoPay})
	}
	if req.PaymentURL != nil {
		bill.PaymentURL = *req.PaymentURL
		updates = append(updates, firestore.Update{Path: "payment_url", Value: *req.PaymentURL})
	}
	if req.AttachmentURL != nil {
		bill.AttachmentURL = *req.AttachmentURL
		updates = append(updates, firestore.Update{Path: "attachment_url", Value: *req.AttachmentURL})
	}

	if req.PaidByMemberID != nil {
		bill.PaidByMemberID = *req.PaidByMemberID
		updates = append(updates, firestore.Update{Path: "paid_by_member_id", Value: *req.PaidByMemberID})
	}
	if req.SplitMemberIDs != nil {
		bill.SplitMemberIDs = *req.SplitMemberIDs
		updates = append(updates, firestore.Update{Path: "split_member_ids", Value: *req.SplitMemberIDs})
	}

	if _, err := h.bills(ctx).Doc(id).Update(ctx, updates); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not update bill"})
		return
	}
	bill.ID = id
	c.JSON(http.StatusOK, bill)
}

// CopyMonth duplicates bills from one month into another, resetting status/payment fields.
// Body: { from_month: "YYYY-MM", to_month: "YYYY-MM", bill_ids: ["id1",...] }
// If bill_ids is empty/omitted, all bills from from_month are copied.
func (h *BillsHandler) CopyMonth(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	var req struct {
		FromMonth string   `json:"from_month" binding:"required"`
		ToMonth   string   `json:"to_month" binding:"required"`
		BillIDs   []string `json:"bill_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Parse target month (YYYY-MM) to compute due date offset
	if _, err := time.Parse("2006-01", req.FromMonth); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid from_month"})
		return
	}
	toT, err := time.Parse("2006-01", req.ToMonth)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid to_month"})
		return
	}
	// Fetch all user bills and filter by from_month (and optionally by bill_ids)
	docs, err := h.bills(ctx).Where("user_id", "==", userID).Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	idSet := make(map[string]bool, len(req.BillIDs))
	for _, id := range req.BillIDs {
		idSet[id] = true
	}

	now := time.Now()
	created := make([]models.Bill, 0)

	for _, d := range docs {
		var b models.Bill
		if err := d.DataTo(&b); err != nil {
			continue
		}
		b.ID = d.Ref.ID

		if b.DueDate.Format("2006-01") != req.FromMonth {
			continue
		}
		if len(req.BillIDs) > 0 && !idSet[b.ID] {
			continue
		}

		// Shift due date to target month, clamping day to last valid day of that month.
		// (AddDate overflows: e.g. Jul 31 + 2 months = Oct 1 instead of Sep 30.)
		newDue := clampToMonth(b.DueDate, toT.Year(), int(toT.Month()))

		newBill := models.Bill{
			UserID:         userID,
			MemberID:       b.MemberID,
			UserProviderID: b.UserProviderID,
			UserProvider:   b.UserProvider,
			Amount:         b.Amount,
			DueDate:        newDue,
			IssuedDate:     nil,
			Status:         "pending",
			PaidAt:         nil,
			Notes:          "",
			PaymentCode:    b.PaymentCode,
			PaymentURL:     b.PaymentURL,
			AttachmentURL:  "",
			Recurring:      b.Recurring,
			AutoPay:        b.AutoPay,
			PaidByMemberID: b.PaidByMemberID,
			SplitMemberIDs: b.SplitMemberIDs,
			CreatedAt:      now,
			UpdatedAt:      now,
		}

		// Auto-mark overdue if new due date is in the past
		if newDue.Before(now) {
			newBill.Status = "overdue"
		}

		ref, _, err := h.bills(ctx).Add(ctx, newBill)
		if err != nil {
			continue
		}
		newBill.ID = ref.ID
		created = append(created, newBill)
	}

	c.JSON(http.StatusCreated, created)
}

func (h *BillsHandler) DeleteBill(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	id := c.Param("id")
	ctx := context.Background()

	doc, err := h.bills(ctx).Doc(id).Get(ctx)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}
	var bill models.Bill
	doc.DataTo(&bill)
	if !h.canWriteBill(ctx, userID, bill.UserID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}

	if _, err := h.bills(ctx).Doc(id).Delete(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not delete bill"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}

type bulkDeleteBillsRequest struct {
	IDs []string `json:"ids" binding:"required,min=1"`
}

func (h *BillsHandler) BulkDeleteBills(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	var req bulkDeleteBillsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	batch := h.fs.Batch()
	deleted := 0
	for _, id := range req.IDs {
		doc, err := h.bills(ctx).Doc(id).Get(ctx)
		if err != nil {
			continue
		}
		var b models.Bill
		doc.DataTo(&b)
		if b.UserID != userID {
			continue
		}
		batch.Delete(h.bills(ctx).Doc(id))
		deleted++
	}

	if deleted > 0 {
		if _, err := batch.Commit(ctx); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"deleted": deleted})
}

func (h *BillsHandler) MarkPaid(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	id := c.Param("id")
	ctx := context.Background()

	doc, err := h.bills(ctx).Doc(id).Get(ctx)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	var bill models.Bill
	doc.DataTo(&bill)
	if !h.canWriteBill(ctx, userID, bill.UserID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}

	now := time.Now()
	bill.Status = "paid"
	bill.PaidAt = &now
	bill.PaidAmount = bill.Amount
	bill.UpdatedAt = now
	bill.ID = id

	if _, err := h.bills(ctx).Doc(id).Update(ctx, []firestore.Update{
		{Path: "status", Value: "paid"},
		{Path: "paid_at", Value: now},
		{Path: "paid_amount", Value: bill.Amount},
		{Path: "updated_at", Value: now},
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not update bill"})
		return
	}

	// Auto-create next month's bill for recurring bills, unless an earlier
	// pay → undo → pay cycle already created it.
	createNextRecurring(ctx, h.fs, bill, now)

	c.JSON(http.StatusOK, bill)
}

// createNextRecurring adds next month's bill for a recurring bill, unless
// one already exists on that day (e.g. after a pay → undo → pay cycle).
func createNextRecurring(ctx context.Context, fs *firestore.Client, bill models.Bill, now time.Time) {
	if !bill.Recurring {
		return
	}
	nextDue := nextMonthDay(bill.DueDate)
	if hasBillOnDay(ctx, fs, bill.UserID, bill.UserProviderID, nextDue) {
		return
	}
	nextStatus := "pending"
	if now.After(nextDue) {
		nextStatus = "overdue"
	}
	next := models.Bill{
		UserID:         bill.UserID,
		MemberID:       bill.MemberID,
		UserProviderID: bill.UserProviderID,
		UserProvider:   bill.UserProvider,
		Amount:         bill.Amount,
		DueDate:        nextDue,
		Status:         nextStatus,
		Notes:          bill.Notes,
		PaymentCode:    bill.PaymentCode,
		PaymentURL:     bill.PaymentURL,
		Recurring:      true,
		AutoPay:        bill.AutoPay,
		PaidByMemberID: bill.PaidByMemberID,
		SplitMemberIDs: bill.SplitMemberIDs,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	_, _, _ = fs.Collection("bills").Add(ctx, next)
}

// rememberPaymentCode stores the RF code on the user's provider so the next
// bills of that provider are created with it.
func rememberPaymentCode(ctx context.Context, fs *firestore.Client, userProviderID, code string) {
	_, _ = fs.Collection("userProviders").Doc(userProviderID).Update(ctx, []firestore.Update{
		{Path: "payment_code", Value: code},
	})
}

// lastPaymentCode returns the RF code of the most recent bill of a provider.
func lastPaymentCode(ctx context.Context, fs *firestore.Client, userID, userProviderID string) string {
	docs, err := fs.Collection("bills").
		Where("user_id", "==", userID).
		Where("user_provider_id", "==", userProviderID).
		Documents(ctx).GetAll()
	if err != nil {
		return ""
	}
	var code string
	var latest time.Time
	for _, d := range docs {
		var b models.Bill
		d.DataTo(&b)
		if c := strings.TrimSpace(b.PaymentCode); c != "" && b.DueDate.After(latest) {
			code, latest = c, b.DueDate
		}
	}
	return code
}

func hasBillOnDay(ctx context.Context, fs *firestore.Client, userID, userProviderID string, day time.Time) bool {
	docs, err := fs.Collection("bills").
		Where("user_id", "==", userID).
		Where("user_provider_id", "==", userProviderID).
		Documents(ctx).GetAll()
	if err != nil {
		return false
	}
	y, m, d := day.Date()
	for _, doc := range docs {
		var b models.Bill
		doc.DataTo(&b)
		by, bm, bd := b.DueDate.Date()
		if by == y && bm == m && bd == d {
			return true
		}
	}
	return false
}

func (h *BillsHandler) MarkPartialPaid(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	id := c.Param("id")
	ctx := context.Background()

	var req struct {
		PaidAmount float64 `json:"paid_amount" binding:"required,gt=0"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	doc, err := h.bills(ctx).Doc(id).Get(ctx)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	var bill models.Bill
	doc.DataTo(&bill)
	if !h.canWriteBill(ctx, userID, bill.UserID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}

	now := time.Now()
	bill.PaidAmount = req.PaidAmount
	bill.UpdatedAt = now
	bill.ID = id

	newStatus := "partial"
	if req.PaidAmount >= bill.Amount {
		newStatus = "paid"
		bill.PaidAt = &now
		bill.PaidAmount = bill.Amount
	}
	bill.Status = newStatus

	updates := []firestore.Update{
		{Path: "paid_amount", Value: bill.PaidAmount},
		{Path: "status", Value: newStatus},
		{Path: "updated_at", Value: now},
	}
	if newStatus == "paid" {
		updates = append(updates, firestore.Update{Path: "paid_at", Value: now})
	}

	if _, err := h.bills(ctx).Doc(id).Update(ctx, updates); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not update bill"})
		return
	}

	c.JSON(http.StatusOK, bill)
}

// nextMonthDay returns the same calendar day in the following month,
// clamped to the last day of that month (e.g. Jan 31 → Feb 28/29).
func nextMonthDay(t time.Time) time.Time {
	y, m, d := t.Date()
	firstOfNext := time.Date(y, m+1, 1, 0, 0, 0, 0, t.Location())
	lastOfNext := firstOfNext.AddDate(0, 1, -1).Day()
	if d > lastOfNext {
		d = lastOfNext
	}
	return time.Date(y, m+1, d, 0, 0, 0, 0, t.Location())
}

// clampToMonth places t into the given year/month, preserving the day but
// clamping it to the last valid day of that month (e.g. Jul 31 → Sep 30).
func clampToMonth(t time.Time, year, month int) time.Time {
	day := t.Day()
	// time.Date with day=0 gives the last day of the previous month
	lastDay := time.Date(year, time.Month(month+1), 0, 0, 0, 0, 0, t.Location()).Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(year, time.Month(month), day, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}

func (h *BillsHandler) MarkUnpaid(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	id := c.Param("id")
	ctx := context.Background()

	doc, err := h.bills(ctx).Doc(id).Get(ctx)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	var bill models.Bill
	doc.DataTo(&bill)
	if !h.canWriteBill(ctx, userID, bill.UserID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}

	now := time.Now()
	newStatus := "pending"
	if now.After(bill.DueDate) {
		newStatus = "overdue"
	}
	bill.Status = newStatus
	bill.PaidAt = nil
	bill.UpdatedAt = now
	bill.ID = id

	bill.PaidAmount = 0

	if _, err := h.bills(ctx).Doc(id).Update(ctx, []firestore.Update{
		{Path: "status", Value: newStatus},
		{Path: "paid_at", Value: nil},
		{Path: "paid_amount", Value: 0},
		{Path: "auto_paid", Value: false},
		{Path: "updated_at", Value: now},
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not update bill"})
		return
	}
	c.JSON(http.StatusOK, bill)
}

// SetStandingOrder turns the standing order (auto_pay) on or off for a bill and
// for every other unpaid bill of the same provider, so the choice sticks for
// the months already created. Future recurring bills copy it from the bill
// that was paid before them.
func (h *BillsHandler) SetStandingOrder(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	id := c.Param("id")
	ctx := context.Background()

	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enabled is required"})
		return
	}

	doc, err := h.bills(ctx).Doc(id).Get(ctx)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	var bill models.Bill
	doc.DataTo(&bill)
	if !h.canWriteBill(ctx, userID, bill.UserID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}

	now := time.Now()
	updates := []firestore.Update{
		{Path: "auto_pay", Value: *req.Enabled},
		{Path: "updated_at", Value: now},
	}
	if _, err := h.bills(ctx).Doc(id).Update(ctx, updates); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not update bill"})
		return
	}
	ids := []string{id}

	if bill.UserProviderID != "" {
		docs, err := h.bills(ctx).
			Where("user_id", "==", bill.UserID).
			Where("user_provider_id", "==", bill.UserProviderID).
			Documents(ctx).GetAll()
		if err == nil {
			for _, d := range docs {
				if d.Ref.ID == id {
					continue
				}
				var other models.Bill
				d.DataTo(&other)
				if other.Status == "paid" || other.AutoPay == *req.Enabled {
					continue
				}
				if _, err := d.Ref.Update(ctx, updates); err == nil {
					ids = append(ids, d.Ref.ID)
				}
			}
		}
	}

	bill.ID = id
	bill.AutoPay = *req.Enabled
	bill.UpdatedAt = now
	c.JSON(http.StatusOK, gin.H{"bill": bill, "updated_ids": ids})
}

type MonthStat struct {
	Month    string  `json:"month"`
	Bills    float64 `json:"bills"`
	Expenses float64 `json:"expenses"`
	Income   float64 `json:"income"`
}

func (h *BillsHandler) Analytics(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	yearStr := c.Query("year")
	if yearStr == "" {
		yearStr = strconv.Itoa(time.Now().Year())
	}
	yearInt, err := strconv.Atoi(yearStr)
	if err != nil || yearInt < 2000 || yearInt > 2100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid year"})
		return
	}

	yearStart := time.Date(yearInt, 1, 1, 0, 0, 0, 0, time.UTC)
	yearEnd := time.Date(yearInt+1, 1, 1, 0, 0, 0, 0, time.UTC)

	// Pre-populate 12 months
	monthly := make(map[string]*MonthStat, 12)
	for m := 1; m <= 12; m++ {
		key := fmt.Sprintf("%04d-%02d", yearInt, m)
		monthly[key] = &MonthStat{Month: key}
	}

	byCategory := make(map[string]float64)

	// Bills for the year
	billDocs, err := h.bills(ctx).
		Where("user_id", "==", userID).
		Where("due_date", ">=", yearStart).
		Where("due_date", "<", yearEnd).
		Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	for _, d := range billDocs {
		var b models.Bill
		d.DataTo(&b)
		key := b.DueDate.Format("2006-01")
		if ms, ok := monthly[key]; ok {
			ms.Bills += b.Amount
		}
		cat := b.UserProvider.Provider.Category
		if cat == "" {
			cat = "other"
		}
		byCategory[cat] += b.Amount
	}

	// Income for the year
	incomeDocs, err := h.fs.Collection("income").
		Where("user_id", "==", userID).
		Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, d := range incomeDocs {
		var inc models.Income
		d.DataTo(&inc)
		if !strings.HasPrefix(inc.Month, yearStr) {
			continue
		}
		if ms, ok := monthly[inc.Month]; ok {
			ms.Income += inc.Amount
		}
	}

	// Expenses for the year
	expDocs, err := h.fs.Collection("expenses").
		Where("user_id", "==", userID).
		Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, d := range expDocs {
		var e models.Expense
		d.DataTo(&e)
		if !strings.HasPrefix(e.Month, yearStr) {
			continue
		}
		if ms, ok := monthly[e.Month]; ok {
			ms.Expenses += e.Amount
		}
	}

	// Build ordered slice
	sorted := make([]MonthStat, 12)
	var totalIncome, totalBills, totalExpenses float64
	for i := 1; i <= 12; i++ {
		key := fmt.Sprintf("%04d-%02d", yearInt, i)
		ms := monthly[key]
		sorted[i-1] = *ms
		totalIncome += ms.Income
		totalBills += ms.Bills
		totalExpenses += ms.Expenses
	}

	c.JSON(http.StatusOK, gin.H{
		"year":           yearStr,
		"monthly":        sorted,
		"by_category":    byCategory,
		"total_income":   totalIncome,
		"total_bills":    totalBills,
		"total_expenses": totalExpenses,
		"total_saved":    totalIncome - totalBills - totalExpenses,
	})
}

func (h *BillsHandler) Dashboard(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := context.Background()

	month := c.Query("month")
	if month == "" {
		month = time.Now().Format("2006-01")
	}

	now := time.Now()

	// Parse month boundaries for filtering
	monthStart, _ := time.Parse("2006-01", month)
	monthEnd := monthStart.AddDate(0, 1, 0)

	// Bills — fetch all, update overdue status, then filter by due_date month
	billDocs, err := h.bills(ctx).Where("user_id", "==", userID).Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var totalPending, totalOverdue, totalPaid int64
	var amountBills, amountOverdue, amountPaid float64
	upcoming := make([]models.Bill, 0)
	batch := h.fs.Batch()
	hasBatch := false

	for _, d := range billDocs {
		var b models.Bill
		d.DataTo(&b)
		b.ID = d.Ref.ID

		// Always update overdue status regardless of selected month
		if b.Status == "pending" && now.After(b.DueDate) {
			b.Status = "overdue"
			batch.Update(d.Ref, []firestore.Update{{Path: "status", Value: "overdue"}})
			hasBatch = true
		}

		// Only count bills whose due_date falls in the selected month
		if b.DueDate.Before(monthStart) || !b.DueDate.Before(monthEnd) {
			continue
		}

		owed := b.Amount - b.PaidAmount
		if owed < 0 {
			owed = 0
		}
		amountPaid += b.PaidAmount

		switch b.Status {
		case "pending":
			totalPending++
			amountBills += owed
			upcoming = append(upcoming, b)
		case "partial":
			// Partial bills keep their status but count as overdue once past due.
			amountBills += owed
			if now.After(b.DueDate) {
				totalOverdue++
				amountOverdue += owed
			} else {
				totalPending++
			}
			upcoming = append(upcoming, b)
		case "overdue":
			totalOverdue++
			amountBills += owed
			amountOverdue += owed
			upcoming = append(upcoming, b)
		case "paid":
			totalPaid++
			if b.PaidAmount == 0 {
				amountPaid += b.Amount // bills paid before paid_amount existed
			}
		}
	}
	if hasBatch {
		_, _ = batch.Commit(ctx)
	}

	// Sort upcoming by DueDate
	for i := 0; i < len(upcoming)-1; i++ {
		for j := i + 1; j < len(upcoming); j++ {
			if upcoming[j].DueDate.Before(upcoming[i].DueDate) {
				upcoming[i], upcoming[j] = upcoming[j], upcoming[i]
			}
		}
	}
	// Income for month
	incomeDocs, err := h.fs.Collection("income").
		Where("user_id", "==", userID).
		Where("month", "==", month).
		Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var totalIncome float64
	for _, d := range incomeDocs {
		var inc models.Income
		d.DataTo(&inc)
		totalIncome += inc.Amount
	}

	// Planned expenses — fetch all planned for user, filter by month in memory
	allExpDocs, err := h.fs.Collection("expenses").
		Where("user_id", "==", userID).
		Where("status", "==", "planned").
		Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var amountExpensesPlanned float64
	plannedExpenses := make([]models.Expense, 0)
	for _, d := range allExpDocs {
		var e models.Expense
		d.DataTo(&e)
		e.ID = d.Ref.ID
		if e.Month == month {
			amountExpensesPlanned += e.Amount
			plannedExpenses = append(plannedExpenses, e)
		}
	}

	remaining := totalIncome - amountPaid - amountBills - amountExpensesPlanned

	c.JSON(http.StatusOK, gin.H{
		"month":                   month,
		"total_income":            totalIncome,
		"total_pending":           totalPending,
		"total_overdue":           totalOverdue,
		"total_paid":              totalPaid,
		"amount_bills":            amountBills,
		"amount_overdue":          amountOverdue,
		"amount_paid":             amountPaid,
		"amount_expenses_planned": amountExpensesPlanned,
		"total_expenses_planned":  int64(len(plannedExpenses)),
		"remaining":               remaining,
		"upcoming_bills":          upcoming,
		"planned_expenses":        plannedExpenses,
	})
}
