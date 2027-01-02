package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/dimitris-taskou/cost-calculator/internal/enablebanking"
	"github.com/dimitris-taskou/cost-calculator/internal/models"
	"github.com/gin-gonic/gin"
)

// Bank connection through Enable Banking (PSD2 account information): the user
// approves read access at their own bank; every morning, and when they tap
// sync, transactions are read to mark bills paid and to log card purchases.

const (
	bankCountry       = "GR"
	bankConsentDays   = 180 // asked for; the bank may allow less
	bankFirstSyncDays = 90
	bankStateTTL      = 30 * time.Minute
	bankSyncTimeout   = 3 * time.Minute
)

type BankHandler struct {
	fs          *firestore.Client
	eb          *enablebanking.Client // nil when not configured
	push        *Pusher
	redirectURL string
}

func NewBankHandler(fs *firestore.Client, eb *enablebanking.Client, push *Pusher, redirectURL string) *BankHandler {
	return &BankHandler{fs: fs, eb: eb, push: push, redirectURL: redirectURL}
}

func (h *BankHandler) configured(c *gin.Context) bool {
	if h.eb == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "bank integration not configured"})
		return false
	}
	return true
}

func (h *BankHandler) connRef(userID string) *firestore.DocumentRef {
	return h.fs.Collection("bankConnections").Doc(userID)
}

// GET /bank/institutions — Greek banks offering account information.
func (h *BankHandler) ListInstitutions(c *gin.Context) {
	if !h.configured(c) {
		return
	}
	list, err := h.eb.ASPSPs(c.Request.Context(), bankCountry)
	if err != nil {
		log.Printf("bank: list banks: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "could not load banks"})
		return
	}
	out := make([]gin.H, 0, len(list))
	for _, a := range list {
		if len(a.PSUTypes) > 0 && !contains(a.PSUTypes, "personal") {
			continue
		}
		out = append(out, gin.H{"name": a.Name, "logo": a.Logo, "bic": a.BIC, "beta": a.Beta})
	}
	c.JSON(http.StatusOK, out)
}

// POST /bank/connect {bank} — returns the bank's page to approve access.
func (h *BankHandler) Connect(c *gin.Context) {
	if !h.configured(c) {
		return
	}
	userID := c.MustGet("user_id").(string)
	var body struct {
		Bank string `json:"bank" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bank is required"})
		return
	}
	ctx := c.Request.Context()

	// Ask for as long as the bank allows, up to bankConsentDays.
	valid := time.Now().AddDate(0, 0, bankConsentDays)
	if list, err := h.eb.ASPSPs(ctx, bankCountry); err == nil {
		for _, a := range list {
			if a.Name == body.Bank && a.MaximumConsentValidity > 0 {
				if max := time.Now().Add(time.Duration(a.MaximumConsentValidity)*time.Second - time.Hour); max.Before(valid) {
					valid = max
				}
			}
		}
	}

	state, err := randomState()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not start"})
		return
	}
	if _, err := h.fs.Collection("bankAuthStates").Doc(state).Set(ctx, map[string]any{
		"user_id": userID, "bank": body.Bank, "created_at": time.Now(),
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not start"})
		return
	}
	link, err := h.eb.StartAuth(ctx, body.Bank, bankCountry, h.redirectURL, state, valid)
	if err != nil {
		log.Printf("bank: start auth for %s: %v", userID, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "the bank could not be reached"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"link": link})
}

// POST /bank/callback {code, state} — the web app posts what the bank
// returned; the code becomes a session and the first sync runs.
func (h *BankHandler) Callback(c *gin.Context) {
	if !h.configured(c) {
		return
	}
	userID := c.MustGet("user_id").(string)
	var body struct {
		Code  string `json:"code" binding:"required"`
		State string `json:"state" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code and state are required"})
		return
	}
	ctx := c.Request.Context()

	stateRef := h.fs.Collection("bankAuthStates").Doc(body.State)
	doc, err := stateRef.Get(ctx)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown or used link, connect again"})
		return
	}
	_, _ = stateRef.Delete(ctx) // one use only
	owner, _ := doc.Data()["user_id"].(string)
	created, _ := doc.Data()["created_at"].(time.Time)
	if owner != userID || time.Since(created) > bankStateTTL {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expired link, connect again"})
		return
	}

	s, err := h.eb.CreateSession(ctx, body.Code)
	if err != nil {
		log.Printf("bank: create session for %s: %v", userID, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "the bank did not confirm access"})
		return
	}

	// One bank per user: close the previous session, if any.
	if old, err := h.connRef(userID).Get(ctx); err == nil {
		if sid, _ := old.Data()["session_id"].(string); sid != "" && sid != s.SessionID {
			_ = h.eb.DeleteSession(ctx, sid)
		}
	}

	now := time.Now()
	conn := models.BankConnection{
		UserID: userID, SessionID: s.SessionID,
		BankName: s.ASPSP.Name, BankCountry: s.ASPSP.Country,
		ValidUntil: s.Access.ValidUntil, Status: "AUTHORIZED",
		CreatedAt: now, UpdatedAt: now,
	}
	for _, a := range s.Accounts {
		conn.Accounts = append(conn.Accounts, models.BankAccount{UID: a.UID, Name: accountName(a), IBAN: maskIBAN(a.AccountID.IBAN)})
	}
	if _, err := h.connRef(userID).Set(ctx, conn); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not save the connection"})
		return
	}

	// Finish even if the user closes or reloads the page meanwhile.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bankSyncTimeout)
	defer cancel()
	res, err := h.sync(sctx, &conn, psuOf(c))
	if err != nil {
		log.Printf("bank: first sync for %s: %v", userID, err)
	}
	c.JSON(http.StatusOK, gin.H{"connection": conn, "sync": res})
}

// GET /bank/status
func (h *BankHandler) Status(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	doc, err := h.connRef(userID).Get(c.Request.Context())
	var conn models.BankConnection
	if err != nil || doc.DataTo(&conn) != nil || conn.SessionID == "" {
		c.JSON(http.StatusOK, gin.H{"connected": false, "configured": h.eb != nil})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"connected":      conn.Status == "AUTHORIZED" && time.Now().Before(conn.ValidUntil),
		"configured":     h.eb != nil,
		"status":         conn.Status,
		"bank_name":      conn.BankName,
		"accounts":       conn.Accounts,
		"valid_until":    conn.ValidUntil,
		"last_synced_at": conn.LastSyncedAt,
	})
}

// POST /bank/sync — the user asks for fresh transactions now.
func (h *BankHandler) Sync(c *gin.Context) {
	if !h.configured(c) {
		return
	}
	userID := c.MustGet("user_id").(string)
	ctx := c.Request.Context()
	doc, err := h.connRef(userID).Get(ctx)
	var conn models.BankConnection
	if err != nil || doc.DataTo(&conn) != nil || conn.SessionID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no bank connected"})
		return
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bankSyncTimeout)
	defer cancel()
	res, err := h.sync(sctx, &conn, psuOf(c))
	if errors.Is(err, errBankAccessEnded) {
		c.JSON(http.StatusConflict, gin.H{"error": "bank access ended, connect again"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "could not read transactions"})
		return
	}
	c.JSON(http.StatusOK, res)
}

// DELETE /bank/disconnect
func (h *BankHandler) Disconnect(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := c.Request.Context()
	if doc, err := h.connRef(userID).Get(ctx); err == nil {
		if sid, _ := doc.Data()["session_id"].(string); sid != "" && h.eb != nil {
			_ = h.eb.DeleteSession(ctx, sid)
		}
	}
	if _, err := h.connRef(userID).Delete(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not disconnect"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"disconnected": true})
}

// ── Sync ────────────────────────────────────────────────────────────────────

var errBankAccessEnded = errors.New("bank access ended")

// SyncResult is what one sync did.
type SyncResult struct {
	Transactions int `json:"transactions"` // read from the bank
	New          int `json:"new"`          // not seen before
	BillsPaid    int `json:"bills_paid"`
	Expenses     int `json:"expenses"` // card purchases logged
}

func (h *BankHandler) sync(ctx context.Context, conn *models.BankConnection, psu *enablebanking.PSU) (SyncResult, error) {
	var res SyncResult
	ref := h.connRef(conn.UserID)
	if time.Now().After(conn.ValidUntil) {
		_, _ = ref.Update(ctx, []firestore.Update{{Path: "status", Value: "EXPIRED"}})
		return res, errBankAccessEnded
	}

	from := time.Now().AddDate(0, 0, -bankFirstSyncDays)
	if conn.LastSyncedAt != nil {
		from = conn.LastSyncedAt.AddDate(0, 0, -7) // pending ones get booked late
	}
	var txs []accountTx
	var lastErr error
	for _, a := range conn.Accounts {
		list, err := h.eb.Transactions(ctx, a.UID, from.Format("2006-01-02"), psu)
		if err != nil {
			lastErr = err
			var apiErr *enablebanking.APIError
			if errors.As(err, &apiErr) && (apiErr.Status == http.StatusUnauthorized || apiErr.Status == http.StatusForbidden) {
				status, _ := h.eb.SessionStatus(ctx, conn.SessionID)
				if status != "" && status != "AUTHORIZED" {
					_, _ = ref.Update(ctx, []firestore.Update{{Path: "status", Value: status}})
					return res, errBankAccessEnded
				}
			}
			log.Printf("bank: transactions for %s: %v", conn.UserID, err)
			continue
		}
		for _, t := range list {
			txs = append(txs, accountTx{account: a.UID, tx: t})
		}
	}
	if len(txs) == 0 && lastErr != nil {
		return res, lastErr
	}
	res.Transactions = len(txs)

	// Only booked debits that say something: a card account often sends bare
	// amounts, and the same purchases show up with a description on the
	// current account anyway.
	var todo []accountTx
	var refs []*firestore.DocumentRef
	for _, at := range txs {
		t := at.tx
		if t.Status != "" && t.Status != "BOOK" {
			continue // pending: wait until it is booked
		}
		if amount, debit := txAmount(t); !debit || amount <= 0 || strings.TrimSpace(txText(t)) == "" {
			continue
		}
		todo = append(todo, at)
		refs = append(refs, h.fs.Collection("bankTransactions").Doc(txKey(conn.UserID, at.account, at.tx)))
	}
	seen := map[string]bool{}
	for start := 0; start < len(refs); start += 300 {
		snaps, err := h.fs.GetAll(ctx, refs[start:min(start+300, len(refs))])
		if err != nil {
			return res, err
		}
		for _, sn := range snaps {
			if sn.Exists() {
				seen[sn.Ref.ID] = true
			}
		}
	}

	bills := h.unpaidBills(ctx, conn.UserID)
	now := time.Now()
	for i, at := range todo {
		t := at.tx
		seenRef := refs[i]
		if seen[seenRef.ID] {
			continue
		}
		amount, _ := txAmount(t)
		res.New++
		record := map[string]any{"user_id": conn.UserID, "amount": amount, "date": txDate(t), "created_at": now}

		if i := matchBill(bills, amount, txText(t)); i >= 0 {
			b := bills[i]
			if _, err := h.fs.Collection("bills").Doc(b.ID).Update(ctx, []firestore.Update{
				{Path: "status", Value: "paid"},
				{Path: "paid_at", Value: now},
				{Path: "paid_amount", Value: b.Amount},
				{Path: "updated_at", Value: now},
			}); err == nil {
				createNextRecurring(ctx, h.fs, b, now)
				res.BillsPaid++
				record["bill_id"] = b.ID
				bills = append(bills[:i], bills[i+1:]...)
			}
		} else if name, category, ok := purchase(t); ok {
			day := txDate(t)
			e := models.Expense{
				UserID: conn.UserID, Month: day.Format("2006-01"), Name: name, Amount: amount,
				Category: category, Status: "bought", Store: name, Notes: "Από την τράπεζα",
				PlannedDate: &day, BoughtAt: &day, CreatedAt: now, UpdatedAt: now,
			}
			if eref, _, err := h.fs.Collection("expenses").Add(ctx, e); err == nil {
				res.Expenses++
				record["expense_id"] = eref.ID
			}
		}
		if _, err := seenRef.Set(ctx, record); err != nil {
			return res, err // try the rest next time
		}
	}
	_, _ = ref.Update(ctx, []firestore.Update{
		{Path: "last_synced_at", Value: now},
		{Path: "updated_at", Value: now},
		{Path: "status", Value: "AUTHORIZED"},
	})
	conn.LastSyncedAt = &now
	return res, nil
}

type accountTx struct {
	account string
	tx      enablebanking.Transaction
}

func (h *BankHandler) unpaidBills(ctx context.Context, userID string) []models.Bill {
	docs, err := h.fs.Collection("bills").Where("user_id", "==", userID).
		Where("status", "in", []string{"pending", "overdue", "partial"}).Documents(ctx).GetAll()
	if err != nil {
		return nil
	}
	out := make([]models.Bill, 0, len(docs))
	for _, d := range docs {
		var b models.Bill
		if d.DataTo(&b) == nil {
			b.ID = d.Ref.ID
			out = append(out, b)
		}
	}
	return out
}

// StartDailySync syncs every connected user once a day after 08:00 Athens
// time (before the 09:00 reminders, so paid bills are not reminded), and
// warns a week before the bank access ends.
func (h *BankHandler) StartDailySync(ctx context.Context) {
	if h.eb == nil {
		return
	}
	loc, err := time.LoadLocation("Europe/Athens")
	if err != nil {
		loc = time.FixedZone("EET", 2*3600)
	}
	ref := h.fs.Collection("system").Doc("bankSync")
	tick := func() {
		now := time.Now().In(loc)
		if now.Hour() < 8 {
			return
		}
		today := now.Format("2006-01-02")
		claimed := false
		err := h.fs.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
			if doc, err := tx.Get(ref); err == nil {
				if last, _ := doc.Data()["last_run"].(string); last == today {
					return nil
				}
			}
			claimed = true
			return tx.Set(ref, map[string]any{"last_run": today, "ran_at": time.Now()})
		})
		if err != nil || !claimed {
			return
		}
		synced, paid := h.runDailySync(ctx)
		log.Printf("bank sync: users=%d, bills paid=%d", synced, paid)
	}
	go func() {
		tick()
		t := time.NewTicker(15 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				tick()
			}
		}
	}()
}

func (h *BankHandler) runDailySync(ctx context.Context) (users, paid int) {
	docs, err := h.fs.Collection("bankConnections").Where("status", "==", "AUTHORIZED").Documents(ctx).GetAll()
	if err != nil {
		return 0, 0
	}
	for _, d := range docs {
		var conn models.BankConnection
		if d.DataTo(&conn) != nil || conn.SessionID == "" {
			continue
		}
		res, err := h.sync(ctx, &conn, nil)
		if errors.Is(err, errBankAccessEnded) {
			_ = h.push.SendToUser(ctx, conn.UserID, "Η σύνδεση με την τράπεζα έληξε",
				"Σύνδεσε ξανά την "+conn.BankName+" για να συνεχίσουν να σημειώνονται αυτόματα οι πληρωμές.",
				map[string]string{"type": "bank_expired"})
			continue
		}
		if err != nil {
			continue
		}
		users++
		paid += res.BillsPaid
		if res.BillsPaid > 0 {
			_ = h.push.SendToUser(ctx, conn.UserID, "Πληρωμές από την τράπεζα ✓",
				fmt.Sprintf("%d λογαριασμοί σημειώθηκαν πληρωμένοι από τις συναλλαγές σου.", res.BillsPaid),
				map[string]string{"type": "bank_paid"})
		}
		if !conn.ExpiryWarned && time.Until(conn.ValidUntil) < 7*24*time.Hour {
			_ = h.push.SendToUser(ctx, conn.UserID, "Η σύνδεση με την τράπεζα λήγει σύντομα",
				fmt.Sprintf("Η πρόσβαση στην %s λήγει στις %s. Σύνδεσέ την ξανά από τις Ρυθμίσεις.", conn.BankName, conn.ValidUntil.Format("02/01")),
				map[string]string{"type": "bank_expiring"})
			_, _ = h.connRef(conn.UserID).Update(ctx, []firestore.Update{{Path: "expiry_warned", Value: true}})
		}
	}
	return users, paid
}

// ── Reading transactions ────────────────────────────────────────────────────

// txAmount returns the amount as a positive number and whether money left
// the account.
func txAmount(t enablebanking.Transaction) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(t.TransactionAmount.Amount), 64)
	if err != nil {
		return 0, false
	}
	debit := t.CreditDebitIndicator == "DBIT" || (t.CreditDebitIndicator == "" && v < 0)
	return math.Abs(v), debit
}

func txDate(t enablebanking.Transaction) time.Time {
	for _, s := range []string{t.TransactionDate, t.BookingDate, t.ValueDate} {
		if d, err := time.Parse("2006-01-02", s); err == nil {
			return d.Add(12 * time.Hour)
		}
	}
	return time.Now()
}

// txText is everything that may name the payee or carry the RF code.
func txText(t enablebanking.Transaction) string {
	parts := append([]string{}, t.RemittanceInfo...)
	if t.Creditor != nil {
		parts = append(parts, t.Creditor.Name)
	}
	parts = append(parts, t.ReferenceNumber, t.Note)
	if t.BankTransactionCode != nil {
		parts = append(parts, t.BankTransactionCode.Description)
	}
	return strings.Join(parts, " ")
}

// txKey identifies a transaction across syncs.
func txKey(userID, account string, t enablebanking.Transaction) string {
	id := t.EntryReference
	if id == "" {
		id = t.TransactionID
	}
	if id == "" {
		id = t.BookingDate + "|" + t.TransactionAmount.Amount + "|" + txText(t)
	}
	sum := sha256.Sum256([]byte(userID + "|" + account + "|" + id))
	return hex.EncodeToString(sum[:16])
}

// matchBill finds the unpaid bill a payment settles: the amount must equal
// what is owed (or the total), and the text must carry the bill's RF code or
// name its provider. Returns -1 when none or more than one fit.
func matchBill(bills []models.Bill, amount float64, text string) int {
	code := normCode(text)
	name := normName(text)
	hit, rfHit := -1, false
	for i, b := range bills {
		owed := b.Amount - b.PaidAmount
		if math.Abs(owed-amount) >= 0.01 && math.Abs(b.Amount-amount) >= 0.01 {
			continue
		}
		byRF := b.PaymentCode != "" && len(normCode(b.PaymentCode)) >= 8 && strings.Contains(code, normCode(b.PaymentCode))
		byName := false
		for _, cand := range []string{normName(b.UserProvider.Provider.Name), normName(b.UserProvider.Nickname)} {
			if len(cand) >= 3 && strings.Contains(name, cand) {
				byName = true
			}
		}
		switch {
		case byRF && !rfHit:
			hit, rfHit = i, true
		case byRF && rfHit:
			return -1 // the same RF on two unpaid bills of the same amount
		case byName && !rfHit:
			if hit >= 0 {
				return -1 // two bills of that provider and amount: let the user pick
			}
			hit = i
		}
	}
	return hit
}

// purchase says whether a debit is a purchase to log, with a name and an
// expense category. Transfers, withdrawals and fees are not purchases.
func purchase(t enablebanking.Transaction) (name, category string, ok bool) {
	text := strings.ToLower(txText(t))
	for _, skip := range []string{"μεταφορ", "transfer", "έμβασμα", "εμβασμ", "iris", "αναληψ", "ανάληψ", "withdrawal", "atm", "προμήθει", "προμηθει", "fee", "δόση", "δοση", "loan", "δάνει", "δανει"} {
		if strings.Contains(text, skip) {
			return "", "", false
		}
	}
	if rfCode.MatchString(strings.ToUpper(text)) {
		return "", "", false // a bill paid with an RF code, just not one in the app
	}
	if t.Creditor != nil {
		name = merchantName(t.Creditor.Name)
	}
	if name == "" && len(t.RemittanceInfo) > 0 {
		name = merchantName(t.RemittanceInfo[0])
	}
	if name == "" {
		return "", "", false
	}
	if len([]rune(name)) > 60 {
		name = string([]rune(name)[:60])
	}
	return name, categoryFor(t.MerchantCategoryCode, text), true
}

var (
	rfCode       = regexp.MustCompile(`RF\d{2}[0-9A-Z]{4,}`)
	trailCountry = regexp.MustCompile(`\s+[A-Z]{2}$`)
	afterStar    = regexp.MustCompile(`\s*\*.*$`)
	spaces       = regexp.MustCompile(`\s+`)
)

// merchantName tidies a card statement line: "SPOTIFY * 12345 SE" → "SPOTIFY",
// "CAFE CENTRAL ATHINA GR" → "CAFE CENTRAL ATHINA".
func merchantName(s string) string {
	s = spaces.ReplaceAllString(strings.TrimSpace(s), " ")
	if n := afterStar.ReplaceAllString(s, ""); len(n) >= 2 {
		s = n
	}
	if n := trailCountry.ReplaceAllString(s, ""); len(n) >= 2 {
		s = n
	}
	return strings.TrimSpace(s)
}

// accountName is the bank's name for an account, or its kind.
func accountName(a enablebanking.Account) string {
	if n := strings.TrimSpace(a.Name); n != "" {
		return n
	}
	switch a.CashAccountType {
	case "CARD":
		return "Κάρτα"
	case "SVGS":
		return "Ταμιευτήριο"
	case "CACC", "TRAN":
		return "Τρεχούμενος"
	}
	return ""
}

// categoryFor maps a card merchant category code (ISO 18245), or words in
// the description when the bank sends no code, to an expense category.
func categoryFor(mcc, text string) string {
	if n, err := strconv.Atoi(mcc); err == nil {
		switch {
		case n == 5411 || n == 5412 || n == 5422 || n == 5441 || n == 5451 || n == 5462 || n == 5499 ||
			(n >= 5811 && n <= 5814):
			return "food"
		case (n >= 4011 && n <= 4131) || n == 4784 || n == 4789 || n == 5541 || n == 5542 || n == 7523 || n == 7512 ||
			(n >= 3000 && n <= 3299) || n == 4511:
			return "transport"
		case n == 5122 || n == 5912 || n == 5975 || n == 5976 || (n >= 8011 && n <= 8099):
			return "health"
		case n == 5815 || n == 5816 || n == 5817 || n == 5818 || n == 7832 || n == 7841 || (n >= 7911 && n <= 7999):
			return "entertainment"
		default:
			return "shopping"
		}
	}
	words := map[string][]string{
		"food":          {"super", "σουπερ", "σούπερ", "market", "μαρκετ", "sklavenitis", "σκλαβενιτ", "lidl", "ab ", "βασιλοπουλ", "masoutis", "μασουτ", "my market", "bakery", "φουρν", "efood", "wolt", "restaurant", "cafe", "καφε"},
		"transport":     {"shell", "bp ", "eko", "avin", "aegean", "ryanair", "oasa", "οασα", "taxi", "uber", "beat", "parking", "attiki odos", "αττική οδός", "fuel", "καύσιμ"},
		"health":        {"φαρμακ", "pharm", "ιατρ", "clinic", "κλινικ", "hospital"},
		"entertainment": {"netflix", "spotify", "cinema", "σινεμα", "steam", "playstation", "disney", "youtube"},
	}
	for cat, list := range words {
		for _, w := range list {
			if strings.Contains(text, w) {
				return cat
			}
		}
	}
	return "other"
}

// ── Helpers ─────────────────────────────────────────────────────────────────

// psuOf describes the user behind a request, for banks that need it when
// the user is online.
func psuOf(c *gin.Context) *enablebanking.PSU {
	return &enablebanking.PSU{IP: c.ClientIP(), UserAgent: c.Request.UserAgent()}
}

func maskIBAN(iban string) string {
	iban = strings.ReplaceAll(iban, " ", "")
	if len(iban) < 8 {
		return iban
	}
	return iban[:2] + "•• ••" + iban[len(iban)-4:]
}

func randomState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
