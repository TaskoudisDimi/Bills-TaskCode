package handlers

// Email forwarding: every user gets an address like bills+<token>@task-code.com.
// A Cloudflare Email Worker posts each message that arrives there to
// POST /api/inbound/email. Bills are added to the matching provider, payment
// confirmations mark the bill paid, and anything uncertain waits for the
// user's review. Email content is never logged.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"math"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"cloud.google.com/go/firestore"
	"github.com/dimitris-taskou/cost-calculator/internal/models"
	"github.com/gin-gonic/gin"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const (
	inboundDailyLimit = 120             // emails read with the AI per user per day (a bulk import counts each)
	maxBulkEmails     = 60              // attached emails read from one bulk import
	bulkPause         = 4 * time.Second // between AI reads in a bulk import, to stay under the free tier's rate
	maxInboundBytes   = 15 << 20        // raw message size accepted
	maxInboundPDF     = 8 << 20
	maxInboundText    = 20000 // characters of body text sent to the AI
)

type InboundHandler struct {
	fs        *firestore.Client
	push      *Pusher
	geminiKey string
	secret    string
	local     string // address local part, e.g. "bills"
	domain    string // e.g. "task-code.com"
}

func NewInboundHandler(fs *firestore.Client, push *Pusher) *InboundHandler {
	h := &InboundHandler{
		fs:        fs,
		push:      push,
		geminiKey: os.Getenv("GEMINI_API_KEY"),
		secret:    os.Getenv("INBOUND_EMAIL_SECRET"),
		local:     strings.TrimSpace(os.Getenv("INBOUND_EMAIL_LOCAL")),
		domain:    strings.TrimSpace(os.Getenv("INBOUND_EMAIL_DOMAIN")),
	}
	if h.local == "" {
		h.local = "bills"
	}
	if h.domain == "" {
		h.domain = "task-code.com"
	}
	return h
}

// InboundAddress is stored in "inboundAddresses", keyed by token.
type InboundAddress struct {
	UserID    string    `json:"user_id" firestore:"user_id"`
	CreatedAt time.Time `json:"created_at" firestore:"created_at"`
	// Latest forwarding confirmation sent by Gmail/Outlook to this address.
	ConfirmCode string     `json:"confirm_code" firestore:"confirm_code"`
	ConfirmLink string     `json:"confirm_link" firestore:"confirm_link"`
	ConfirmAt   *time.Time `json:"confirm_at" firestore:"confirm_at"`
	LastEmailAt *time.Time `json:"last_email_at" firestore:"last_email_at"`
}

// InboxItem is a forwarded email the app could not file on its own.
type InboxItem struct {
	ID           string    `json:"id" firestore:"-"`
	UserID       string    `json:"user_id" firestore:"user_id"`
	Kind         string    `json:"kind" firestore:"kind"`     // bill | payment
	Reason       string    `json:"reason" firestore:"reason"` // why it needs review
	From         string    `json:"from" firestore:"from"`
	Subject      string    `json:"subject" firestore:"subject"`
	ProviderName string    `json:"provider_name" firestore:"provider_name"`
	Amount       *float64  `json:"amount" firestore:"amount"`
	DueDate      string    `json:"due_date" firestore:"due_date"`
	IssuedDate   string    `json:"issued_date" firestore:"issued_date"`
	PaymentCode  string    `json:"payment_code" firestore:"payment_code"`
	Status       string    `json:"status" firestore:"status"` // pending | done | dismissed
	ReceivedAt   time.Time `json:"received_at" firestore:"received_at"`
}

func (h *InboundHandler) address(token string) string {
	return h.local + "+" + token + "@" + h.domain
}

func newInboundToken() (string, error) {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b), nil
}

// GET /api/inbound/address — the user's forwarding address (created on first call).
func (h *InboundHandler) GetAddress(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := c.Request.Context()
	docs, err := h.fs.Collection("inboundAddresses").Where("user_id", "==", userID).Limit(1).Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not load address"})
		return
	}
	if len(docs) > 0 {
		var a InboundAddress
		docs[0].DataTo(&a)
		c.JSON(http.StatusOK, h.addressResponse(docs[0].Ref.ID, a))
		return
	}
	h.createAddress(c, userID)
}

// POST /api/inbound/address/rotate — new address; the old one stops working.
func (h *InboundHandler) RotateAddress(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := c.Request.Context()
	docs, _ := h.fs.Collection("inboundAddresses").Where("user_id", "==", userID).Documents(ctx).GetAll()
	for _, d := range docs {
		_, _ = d.Ref.Delete(ctx)
	}
	h.createAddress(c, userID)
}

func (h *InboundHandler) createAddress(c *gin.Context, userID string) {
	token, err := newInboundToken()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create address"})
		return
	}
	a := InboundAddress{UserID: userID, CreatedAt: time.Now()}
	if _, err := h.fs.Collection("inboundAddresses").Doc(token).Set(c.Request.Context(), a); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create address"})
		return
	}
	c.JSON(http.StatusOK, h.addressResponse(token, a))
}

func (h *InboundHandler) addressResponse(token string, a InboundAddress) gin.H {
	return gin.H{
		"address":       h.address(token),
		"enabled":       h.secret != "" && h.geminiKey != "",
		"confirm_code":  a.ConfirmCode,
		"confirm_link":  a.ConfirmLink,
		"confirm_at":    a.ConfirmAt,
		"last_email_at": a.LastEmailAt,
	}
}

// GET /api/inbound/items — forwarded emails waiting for review.
func (h *InboundHandler) ListItems(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	docs, err := h.fs.Collection("inboxItems").
		Where("user_id", "==", userID).
		Where("status", "==", "pending").
		Documents(c.Request.Context()).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not load items"})
		return
	}
	items := make([]InboxItem, 0, len(docs))
	for _, d := range docs {
		var it InboxItem
		if d.DataTo(&it) == nil {
			it.ID = d.Ref.ID
			items = append(items, it)
		}
	}
	c.JSON(http.StatusOK, items)
}

// POST /api/inbound/items/:id/resolve {status: "done"|"dismissed"}
func (h *InboundHandler) ResolveItem(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	ctx := c.Request.Context()
	var req struct {
		Status string `json:"status"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Status != "done" {
		req.Status = "dismissed"
	}
	ref := h.fs.Collection("inboxItems").Doc(c.Param("id"))
	doc, err := ref.Get(ctx)
	if err != nil || doc.Data()["user_id"] != userID {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	if _, err := ref.Update(ctx, []firestore.Update{{Path: "status", Value: req.Status}}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not update"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// POST /api/inbound/email — called by the Cloudflare Email Worker only
// (X-Inbound-Secret). Body: {to, from, raw: base64 RFC 822 message}.
func (h *InboundHandler) ReceiveEmail(c *gin.Context) {
	if h.secret == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "inbound email not configured"})
		return
	}
	if subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Inbound-Secret")), []byte(h.secret)) != 1 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	var req struct {
		To   string `json:"to"`
		From string `json:"from"`
		Raw  string `json:"raw"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxInboundBytes*4/3+4096)
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	token := inboundToken(req.To, h.local)
	if token == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "unknown address"})
		return
	}
	ctx := c.Request.Context()
	addrRef := h.fs.Collection("inboundAddresses").Doc(token)
	doc, err := addrRef.Get(ctx)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "unknown address"})
		return
	}
	var addr InboundAddress
	doc.DataTo(&addr)
	raw, err := base64.StdEncoding.DecodeString(req.Raw)
	if err != nil || len(raw) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad message"})
		return
	}

	// Reply at once; reading the email with the AI can take a while.
	c.JSON(http.StatusAccepted, gin.H{"ok": true})
	go func() {
		// Long enough for a bulk import of maxBulkEmails at bulkPause each.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		h.process(ctx, addrRef, addr.UserID, req.From, raw)
	}()
}

// inboundToken extracts <token> from "bills+<token>@domain".
func inboundToken(to, local string) string {
	if a, err := mail.ParseAddress(to); err == nil {
		to = a.Address
	}
	to = strings.ToLower(strings.TrimSpace(to))
	at := strings.LastIndex(to, "@")
	if at < 0 {
		return ""
	}
	lp := to[:at]
	prefix := strings.ToLower(local) + "+"
	if !strings.HasPrefix(lp, prefix) {
		return ""
	}
	tok := lp[len(prefix):]
	for _, r := range tok {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return ""
		}
	}
	if len(tok) < 6 || len(tok) > 32 {
		return ""
	}
	return tok
}

func (h *InboundHandler) process(ctx context.Context, addrRef *firestore.DocumentRef, userID, envelopeFrom string, raw []byte) {
	now := time.Now()
	_, _ = addrRef.Update(ctx, []firestore.Update{{Path: "last_email_at", Value: now}})

	email, err := parseEmail(raw)
	if err != nil {
		log.Printf("inbound: unreadable message for %s", userID)
		return
	}
	from := email.From
	if from == "" {
		from = envelopeFrom
	}

	// Gmail / Outlook ask the forwarding address to confirm the rule first.
	if code, link, ok := forwardingConfirmation(from, email.Subject, email.Text); ok {
		_, _ = addrRef.Update(ctx, []firestore.Update{
			{Path: "confirm_code", Value: code},
			{Path: "confirm_link", Value: link},
			{Path: "confirm_at", Value: now},
		})
		body := "Άνοιξε τις Ρυθμίσεις → Δεδομένα → Προώθηση email για να ολοκληρώσεις τη σύνδεση."
		if code != "" {
			body = "Κωδικός επιβεβαίωσης: " + code + ". " + body
		}
		_ = h.push.SendToUser(ctx, userID, "Επιβεβαίωσε την προώθηση email", body, map[string]string{"type": "inbound_confirm"})
		return
	}

	if h.geminiKey == "" {
		return
	}
	if len(email.Attached) > 1 {
		h.processBulk(ctx, userID, email.Attached)
		return
	}
	if len(email.Attached) == 1 {
		// One email forwarded as an attachment: read it as if forwarded inline.
		if inner, err := parseEmail(email.Attached[0]); err == nil {
			email, from = inner, inner.From
		}
	}
	if h.allowToday(ctx, userID, 1) == 0 {
		return
	}
	res, err := h.classify(email, from)
	if err != nil {
		log.Printf("inbound: AI read failed for %s: %v", userID, err)
		return
	}
	switch res.Kind {
	case "bill":
		h.fileBill(ctx, userID, from, email.Subject, res, nil)
	case "payment":
		h.filePayment(ctx, userID, from, email.Subject, res, nil)
	}
}

func (h *InboundHandler) classify(email *parsedEmail, from string) (*InboundResult, error) {
	content := fmt.Sprintf("From: %s\nSubject: %s\nDate: %s\n\n%s", from, email.Subject, email.Date, email.Text)
	return classifyInboundEmail(h.geminiKey, content, email.PDF)
}

// bulkReport counts what a bulk import did, for one push at the end instead
// of one per email.
type bulkReport struct {
	Bills, Payments, Review, Dupes, Other, Failed, Settled, Skipped int
	overdueIDs                                                      map[string]bool // imported overdue, and not settled by a later email
}

func (r *bulkReport) overdue(id string) {
	if r.overdueIDs == nil {
		r.overdueIDs = map[string]bool{}
	}
	r.overdueIDs[id] = true
}

func (r *bulkReport) settle(o balanceOutcome) {
	r.Settled += len(o.Settle)
	for _, b := range o.Settle {
		delete(r.overdueIDs, b.ID)
	}
}

// processBulk reads each attached email on its own, oldest first, so every
// bill's previous balance can settle the bills before it.
func (h *InboundHandler) processBulk(ctx context.Context, userID string, attached [][]byte) {
	type item struct {
		email *parsedEmail
		date  time.Time
	}
	var items []item
	rep := &bulkReport{}
	for _, raw := range attached {
		e, err := parseEmail(raw)
		if err != nil {
			rep.Failed++
			continue
		}
		d, _ := mail.ParseDate(e.Date)
		items = append(items, item{e, d})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].date.Before(items[j].date) })

	allowed := h.allowToday(ctx, userID, len(items))
	rep.Skipped = len(items) - allowed
	for i, it := range items[:allowed] {
		if ctx.Err() != nil {
			rep.Skipped += allowed - i
			break
		}
		if i > 0 {
			time.Sleep(bulkPause)
		}
		res, err := h.classify(it.email, it.email.From)
		if err != nil {
			time.Sleep(20 * time.Second) // likely the rate limit: wait once and retry
			res, err = h.classify(it.email, it.email.From)
		}
		if err != nil {
			log.Printf("inbound: bulk AI read failed for %s: %v", userID, err)
			rep.Failed++
			continue
		}
		switch res.Kind {
		case "bill":
			h.fileBill(ctx, userID, it.email.From, it.email.Subject, res, rep)
		case "payment":
			h.filePayment(ctx, userID, it.email.From, it.email.Subject, res, rep)
		default:
			rep.Other++
		}
	}
	title, body := bulkSummary(rep)
	_ = h.push.SendToUser(ctx, userID, title, body, map[string]string{"type": "inbound_bulk"})
}

func bulkSummary(r *bulkReport) (string, string) {
	title := fmt.Sprintf("Μαζική εισαγωγή: %d λογαριασμοί", r.Bills)
	var parts []string
	add := func(n int, s string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf(s, n))
		}
	}
	add(r.Payments, "%d πληρωμές καταχωρήθηκαν")
	add(r.Settled, "%d σημειώθηκαν πληρωμένοι από το υπόλοιπο")
	add(r.Dupes, "%d υπήρχαν ήδη")
	add(r.Review, "%d θέλουν έγκριση")
	add(r.Other, "%d δεν ήταν λογαριασμοί")
	add(r.Failed, "%d δεν διαβάστηκαν")
	add(r.Skipped, "%d έμειναν για αύριο (ημερήσιο όριο)")
	body := strings.Join(parts, " · ")
	if body == "" {
		body = "Δεν βρέθηκε κανένας λογαριασμός στα συνημμένα."
	}
	if n := len(r.overdueIDs); n > 0 {
		body += fmt.Sprintf(". ⚠ %d παλιοί φαίνονται απλήρωτοι: σημείωσε πληρωμένους όσους έχεις ήδη πληρώσει.", n)
	}
	return title, body
}

// allowToday reserves up to n AI reads from the user's daily allowance and
// returns how many it got.
func (h *InboundHandler) allowToday(ctx context.Context, userID string, n int) int {
	ref := h.fs.Collection("inboundUsage").Doc(userID + "_" + time.Now().UTC().Format("2006-01-02"))
	got := 0
	_ = h.fs.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		used := int64(0)
		doc, err := tx.Get(ref)
		if err == nil {
			used, _ = doc.Data()["count"].(int64)
		}
		got = int(max(0, min(int64(n), inboundDailyLimit-used)))
		if got == 0 {
			return nil
		}
		return tx.Set(ref, map[string]any{"user_id": userID, "count": used + int64(got)})
	})
	return got
}

// ── Filing ──────────────────────────────────────────────────────────────────

// fileBill files a bill email. With a bulk report it counts instead of pushing.
func (h *InboundHandler) fileBill(ctx context.Context, userID, from, subject string, r *InboundResult, rep *bulkReport) {
	up, ok := h.matchProvider(ctx, userID, from, r.ProviderName, r.PaymentCode)
	due, dueErr := time.Parse("2006-01-02", r.DueDate)
	if !ok || r.Amount == nil || *r.Amount <= 0 || dueErr != nil {
		reason := "Δεν βρέθηκε ο πάροχος στους δικούς σου"
		if ok {
			reason = "Λείπει το ποσό ή η ημερομηνία λήξης"
		}
		h.toReview(ctx, userID, "bill", reason, from, subject, r, rep)
		return
	}

	existing := h.providerBills(ctx, userID, up.ID)
	for _, b := range existing {
		sameDay := sameDate(b.DueDate, due)
		near := math.Abs(b.DueDate.Sub(due).Hours()) <= 5*24 && math.Abs(b.Amount-*r.Amount) < 0.01
		if sameDay || near {
			// Already in the app (typed in, scanned, or forwarded twice), but its
			// previous balance still says whether the bill before it was paid.
			o := reconcileBalance(existing, b, r.PreviousBalance)
			notes := h.applyBalance(ctx, o)
			if rep != nil {
				rep.Dupes++
				rep.settle(o)
				return
			}
			if len(notes) > 0 {
				_ = h.push.SendToUser(ctx, userID, billName(b)+": έλεγχος πληρωμής", strings.Join(notes, " "),
					map[string]string{"type": "inbound_balance", "bill_id": b.ID})
			}
			return
		}
	}

	// Carry the habits of the provider's latest bill over to this one.
	var last *models.Bill
	for i := range existing {
		if last == nil || existing[i].DueDate.After(last.DueDate) {
			last = &existing[i]
		}
	}
	code := r.PaymentCode
	if code == "" {
		code = up.PaymentCode
	}
	now := time.Now()
	status := "pending"
	if now.After(due) {
		status = "overdue"
	}
	bill := models.Bill{
		UserID:         userID,
		UserProviderID: up.ID,
		UserProvider:   up,
		Amount:         math.Round(*r.Amount*100) / 100,
		DueDate:        due,
		Status:         status,
		PaymentCode:    code,
		Source:         "email",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if t, err := time.Parse("2006-01-02", r.IssuedDate); err == nil {
		bill.IssuedDate = &t
	}
	if last != nil {
		bill.MemberID = last.MemberID
		bill.PaymentURL = last.PaymentURL
		bill.Recurring = last.Recurring
		bill.AutoPay = last.AutoPay
		bill.PaidByMemberID = last.PaidByMemberID
		bill.SplitMemberIDs = last.SplitMemberIDs
	}
	ref, _, err := h.fs.Collection("bills").Add(ctx, bill)
	if err != nil {
		h.toReview(ctx, userID, "bill", "Δεν ήταν δυνατή η αποθήκευση", from, subject, r, rep)
		return
	}
	bill.ID = ref.ID
	if r.PaymentCode != "" && r.PaymentCode != up.PaymentCode {
		rememberPaymentCode(ctx, h.fs, up.ID, r.PaymentCode)
	}

	o := reconcileBalance(existing, bill, r.PreviousBalance)
	notes := h.applyBalance(ctx, o)
	if rep != nil {
		rep.Bills++
		rep.settle(o)
		if status == "overdue" {
			rep.overdue(bill.ID)
		}
		if due.After(now) {
			go h.push.CheckPriceIncrease(bill) // only the current bill, not the history
		}
		return
	}
	body := fmt.Sprintf("%s: €%.2f, λήξη %s.", billName(bill), bill.Amount, due.Format("02/01"))
	if bill.AutoPay {
		body += " Θα πληρωθεί με πάγια εντολή."
	}
	if len(notes) > 0 {
		body += " " + strings.Join(notes, " ")
	}
	_ = h.push.SendToUser(ctx, userID, "Νέος λογαριασμός από email", body, map[string]string{"type": "inbound_bill", "bill_id": bill.ID})
	go h.push.CheckPriceIncrease(bill)
}

// balanceOutcome is what a new bill's previous balance says about the bills
// of the same provider before it.
type balanceOutcome struct {
	Settle  []models.Bill // unpaid in the app, but the provider shows nothing owed: paid
	Unpaid  *models.Bill  // unpaid in the app, and the balance matches it: still owed
	NotSeen *models.Bill  // paid in the app well before the bill was issued, yet still owed
	Balance float64
	Unknown bool // balance owed that matches no single earlier bill
}

// reconcileBalance compares a bill's previous balance (Προηγούμενο υπόλοιπο)
// with the earlier bills of the same provider. A nil balance (not printed on
// the bill) says nothing. It only reads; applyBalance does the writes.
func reconcileBalance(existing []models.Bill, cur models.Bill, balance *float64) balanceOutcome {
	out := balanceOutcome{}
	if balance == nil {
		return out
	}
	out.Balance = *balance
	// The balance is taken when the bill is issued; without an issue date,
	// assume about two weeks before it is due.
	cutoff := cur.DueDate.AddDate(0, 0, -14)
	if cur.IssuedDate != nil {
		cutoff = *cur.IssuedDate
	}
	var priors []models.Bill
	for _, b := range existing {
		if b.ID == cur.ID || !b.DueDate.Before(cur.DueDate.AddDate(0, 0, -14)) {
			continue // the bill itself, or one from the same period
		}
		if b.IssuedDate != nil && !b.IssuedDate.Before(cutoff) {
			continue
		}
		priors = append(priors, b)
	}
	if len(priors) == 0 {
		out.Unknown = *balance > 0.01
		return out
	}
	if *balance <= 0.01 {
		for _, b := range priors {
			if b.Status != "paid" {
				out.Settle = append(out.Settle, b)
			}
		}
		return out
	}
	last := priors[0]
	for _, b := range priors[1:] {
		if b.DueDate.After(last.DueDate) {
			last = b
		}
	}
	tol := math.Max(1, last.Amount*0.02)
	switch {
	case last.Status != "paid" && math.Abs((last.Amount-last.PaidAmount)-*balance) <= tol:
		out.Unpaid = &last
	case last.Status == "paid" && last.PaidAt != nil && last.PaidAt.Before(cutoff.AddDate(0, 0, -3)) &&
		math.Abs(last.Amount-*balance) <= tol:
		out.NotSeen = &last
	default:
		out.Unknown = true
	}
	return out
}

// applyBalance marks the settled bills paid and returns the lines to add to
// the push. Settled bills do not roll over to a next recurring bill: the bill
// that settled them is that next bill.
func (h *InboundHandler) applyBalance(ctx context.Context, o balanceOutcome) []string {
	var notes []string
	now := time.Now()
	for _, b := range o.Settle {
		if _, err := h.fs.Collection("bills").Doc(b.ID).Update(ctx, []firestore.Update{
			{Path: "status", Value: "paid"},
			{Path: "paid_at", Value: now},
			{Path: "paid_amount", Value: b.Amount},
			{Path: "updated_at", Value: now},
		}); err != nil {
			continue
		}
		notes = append(notes, fmt.Sprintf("✓ Ο λογαριασμός λήξης %s (€%.2f) σημειώθηκε πληρωμένος: ο πάροχος δεν βλέπει οφειλή.",
			b.DueDate.Format("02/01"), b.Amount))
	}
	switch {
	case o.Unpaid != nil:
		notes = append(notes, fmt.Sprintf("⚠ Ο λογαριασμός λήξης %s (€%.2f) είναι ακόμα απλήρωτος στον πάροχο.",
			o.Unpaid.DueDate.Format("02/01"), o.Unpaid.Amount-o.Unpaid.PaidAmount))
	case o.NotSeen != nil:
		notes = append(notes, fmt.Sprintf("⚠ Τον λογαριασμό λήξης %s τον έχεις πληρωμένο, αλλά ο πάροχος γράφει υπόλοιπο €%.2f. Έλεγξε ότι η πληρωμή έφτασε.",
			o.NotSeen.DueDate.Format("02/01"), o.Balance))
	case o.Unknown:
		notes = append(notes, fmt.Sprintf("⚠ Γράφει προηγούμενο υπόλοιπο €%.2f: κάτι παλιότερο έμεινε απλήρωτο.", o.Balance))
	}
	return notes
}

func (h *InboundHandler) filePayment(ctx context.Context, userID, from, subject string, r *InboundResult, rep *bulkReport) {
	up, ok := h.matchProvider(ctx, userID, from, r.ProviderName, r.PaymentCode)
	if !ok || r.Amount == nil || *r.Amount <= 0 {
		h.toReview(ctx, userID, "payment", "Δεν βρέθηκε σε ποιον λογαριασμό αντιστοιχεί", from, subject, r, rep)
		return
	}
	bills := h.providerBills(ctx, userID, up.ID)
	match, already := pickPaidBill(bills, *r.Amount, r.PaymentCode, time.Now())
	if already {
		if rep != nil {
			rep.Dupes++
		}
		return // the provider's email and the bank's receipt both came, or the standing order got there first
	}
	if match == nil {
		h.toReview(ctx, userID, "payment", "Δεν βρέθηκε απλήρωτος λογαριασμός με αυτό το ποσό", from, subject, r, rep)
		return
	}
	now := time.Now()
	if _, err := h.fs.Collection("bills").Doc(match.ID).Update(ctx, []firestore.Update{
		{Path: "status", Value: "paid"},
		{Path: "paid_at", Value: now},
		{Path: "paid_amount", Value: match.Amount},
		{Path: "updated_at", Value: now},
	}); err != nil {
		return
	}
	if rep != nil {
		rep.Payments++
		delete(rep.overdueIDs, match.ID)
		return // history: no next recurring bill, the import brings the real ones
	}
	createNextRecurring(ctx, h.fs, *match, now)
	_ = h.push.SendToUser(ctx, userID, "Η πληρωμή επιβεβαιώθηκε ✓",
		fmt.Sprintf("%s: €%.2f σημειώθηκε πληρωμένος από το email της πληρωμής.", billName(*match), *r.Amount),
		map[string]string{"type": "inbound_payment", "bill_id": match.ID})
}

// pickPaidBill finds the bill a payment receipt is for: an unpaid bill of
// the provider whose amount (or amount still owed) equals the payment,
// preferring the one with the same RF code, then the oldest. already is true
// when no unpaid bill matches but one with that amount was marked paid in the
// last 45 days, so the receipt is a repeat and needs nothing.
func pickPaidBill(bills []models.Bill, amount float64, code string, now time.Time) (match *models.Bill, already bool) {
	rf := normCode(code)
	better := func(b models.Bill) bool {
		if match == nil {
			return true
		}
		bRF, mRF := rf != "" && normCode(b.PaymentCode) == rf, rf != "" && normCode(match.PaymentCode) == rf
		if bRF != mRF {
			return bRF
		}
		return b.DueDate.Before(match.DueDate)
	}
	for _, b := range bills {
		if b.Status == "paid" {
			if math.Abs(b.Amount-amount) < 0.01 && b.PaidAt != nil && now.Sub(*b.PaidAt) <= 45*24*time.Hour {
				already = true
			}
			continue
		}
		if math.Abs((b.Amount-b.PaidAmount)-amount) < 0.01 || math.Abs(b.Amount-amount) < 0.01 {
			if better(b) {
				bb := b
				match = &bb
			}
		}
	}
	if match != nil {
		already = false
	}
	return match, already
}

func (h *InboundHandler) toReview(ctx context.Context, userID, kind, reason, from, subject string, r *InboundResult, rep *bulkReport) {
	it := InboxItem{
		UserID: userID, Kind: kind, Reason: reason, From: from, Subject: truncate(subject, 200),
		ProviderName: r.ProviderName, Amount: r.Amount, DueDate: r.DueDate, IssuedDate: r.IssuedDate,
		PaymentCode: r.PaymentCode, Status: "pending", ReceivedAt: time.Now(),
	}
	if _, _, err := h.fs.Collection("inboxItems").Add(ctx, it); err != nil {
		return
	}
	if rep != nil {
		rep.Review++
		return
	}
	title := "Λογαριασμός από email θέλει έγκριση"
	if kind == "payment" {
		title = "Πληρωμή από email θέλει έγκριση"
	}
	name := r.ProviderName
	if name == "" {
		name = "Άγνωστος πάροχος"
	}
	_ = h.push.SendToUser(ctx, userID, title, name+": "+reason+".", map[string]string{"type": "inbound_review"})
}

func (h *InboundHandler) providerBills(ctx context.Context, userID, upID string) []models.Bill {
	docs, err := h.fs.Collection("bills").
		Where("user_id", "==", userID).
		Where("user_provider_id", "==", upID).
		Documents(ctx).GetAll()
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

// matchProvider finds the user's provider by RF code, then by sender domain
// (against the provider's payment URL), then by name.
func (h *InboundHandler) matchProvider(ctx context.Context, userID, from, name, code string) (models.UserProvider, bool) {
	docs, err := h.fs.Collection("userProviders").Where("user_id", "==", userID).Documents(ctx).GetAll()
	if err != nil {
		return models.UserProvider{}, false
	}
	ups := make([]models.UserProvider, 0, len(docs))
	for _, d := range docs {
		var up models.UserProvider
		if d.DataTo(&up) == nil {
			up.ID = d.Ref.ID
			ups = append(ups, up)
		}
	}
	return matchProviderIn(ups, from, name, code)
}

func matchProviderIn(ups []models.UserProvider, from, name, code string) (models.UserProvider, bool) {
	if c := normCode(code); c != "" {
		for _, up := range ups {
			if normCode(up.PaymentCode) == c {
				return up, true
			}
		}
	}
	if dom := senderDomain(from); dom != "" {
		var hits []models.UserProvider
		for _, up := range ups {
			if pd := urlDomain(up.Provider.PaymentURL); pd != "" && (dom == pd || strings.HasSuffix(dom, "."+pd)) {
				hits = append(hits, up)
			}
		}
		if len(hits) == 1 {
			return hits[0], true
		}
	}
	n := normName(name)
	if len(n) < 3 {
		return models.UserProvider{}, false
	}
	var hits []models.UserProvider
	for _, up := range ups {
		for _, cand := range []string{normName(up.Provider.Name), normName(up.Nickname)} {
			if len(cand) >= 3 && (strings.Contains(n, cand) || strings.Contains(cand, n)) {
				hits = append(hits, up)
				break
			}
		}
	}
	if len(hits) == 1 {
		return hits[0], true
	}
	return models.UserProvider{}, false // none, or ambiguous: ask the user
}

func normCode(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

var stripAccents = transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

// normName lowercases, removes accents and keeps letters and digits only,
// so "Δ.Ε.Η. Α.Ε." and "ΔΕΗ" compare equal.
func normName(s string) string {
	s, _, _ = transform.String(stripAccents, strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	out := b.String()
	for _, suffix := range []string{"αε", "ae", "sa", "ike", "οε"} {
		if len(out) > len(suffix)+2 && strings.HasSuffix(out, suffix) {
			out = strings.TrimSuffix(out, suffix)
		}
	}
	return out
}

func senderDomain(from string) string {
	if a, err := mail.ParseAddress(from); err == nil {
		from = a.Address
	}
	at := strings.LastIndex(from, "@")
	if at < 0 {
		return ""
	}
	return strings.ToLower(strings.Trim(from[at+1:], "> "))
}

// urlDomain returns the registrable part of a URL host ("www.dei.gr" → "dei.gr").
func urlDomain(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	parts := strings.Split(strings.ToLower(u.Hostname()), ".")
	if len(parts) < 2 {
		return ""
	}
	return strings.Join(parts[len(parts)-2:], ".")
}

func sameDate(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// ── Forwarding confirmation ─────────────────────────────────────────────────

var (
	gmailCodeRe = regexp.MustCompile(`(?i)(?:confirmation code|κωδικός επιβεβαίωσης)\s*:?\s*(\d{6,12})`)
	gmailLinkRe = regexp.MustCompile(`https://mail(?:-settings)?\.google\.com/mail/[^\s"<>]+`)
)

func forwardingConfirmation(from, subject, text string) (code, link string, ok bool) {
	f := strings.ToLower(from)
	if !strings.Contains(f, "forwarding-noreply@google.com") {
		return "", "", false
	}
	if m := gmailCodeRe.FindStringSubmatch(subject + "\n" + text); m != nil {
		code = m[1]
	}
	if m := gmailLinkRe.FindString(text); m != "" {
		link = m
	}
	return code, link, true
}

// ── MIME parsing ────────────────────────────────────────────────────────────

type parsedEmail struct {
	From, Subject, Date string
	Text                string
	PDF                 []byte // first PDF attachment, if any
	// Attached holds emails attached whole (Gmail's "Forward as attachment",
	// one per selected email): a bulk import, each read on its own.
	Attached [][]byte
}

var wordDecoder = &mime.WordDecoder{CharsetReader: charsetReader}

func charsetReader(charset string, r io.Reader) (io.Reader, error) {
	enc, err := htmlindex.Get(strings.ToLower(strings.TrimSpace(charset)))
	if err != nil {
		return r, nil // unknown charset: read as is
	}
	return transform.NewReader(r, enc.NewDecoder()), nil
}

func parseEmail(raw []byte) (*parsedEmail, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	dec := func(s string) string {
		if d, err := wordDecoder.DecodeHeader(s); err == nil {
			return d
		}
		return s
	}
	e := &parsedEmail{
		From:    dec(msg.Header.Get("From")),
		Subject: dec(msg.Header.Get("Subject")),
		Date:    msg.Header.Get("Date"),
	}
	var plain, html strings.Builder
	walkPart(textproto(msg.Header), msg.Body, e, &plain, &html, 0)
	text := plain.String()
	if strings.TrimSpace(text) == "" {
		text = htmlToText(html.String())
	}
	e.Text = truncate(strings.TrimSpace(text), maxInboundText)
	return e, nil
}

type partHeader interface{ Get(string) string }

func textproto(h mail.Header) partHeader { return h }

func walkPart(h partHeader, body io.Reader, e *parsedEmail, plain, html *strings.Builder, depth int) {
	if depth > 8 {
		return
	}
	ctype := h.Get("Content-Type")
	if ctype == "" {
		ctype = "text/plain; charset=utf-8"
	}
	mt, params, err := mime.ParseMediaType(ctype)
	if err != nil {
		mt = "text/plain"
	}
	if strings.HasPrefix(mt, "multipart/") {
		mr := multipart.NewReader(body, params["boundary"])
		for {
			p, err := mr.NextRawPart()
			if err != nil {
				return
			}
			walkPart(p.Header, p, e, plain, html, depth+1)
		}
	}
	data, err := io.ReadAll(io.LimitReader(decodeTransfer(h.Get("Content-Transfer-Encoding"), body), maxInboundBytes))
	if err != nil {
		return
	}
	filename := ""
	if _, dp, err := mime.ParseMediaType(h.Get("Content-Disposition")); err == nil {
		filename = dp["filename"]
	}
	if filename == "" {
		filename = params["name"]
	}
	isPDF := mt == "application/pdf" || (mt == "application/octet-stream" && strings.HasSuffix(strings.ToLower(filename), ".pdf"))
	switch {
	case isPDF:
		if e.PDF == nil && len(data) <= maxInboundPDF {
			e.PDF = data
		}
	case mt == "text/plain" || mt == "text/html":
		if cs := params["charset"]; cs != "" && !strings.EqualFold(cs, "utf-8") && !strings.EqualFold(cs, "us-ascii") {
			if r, err := charsetReader(cs, bytes.NewReader(data)); err == nil {
				if d, err := io.ReadAll(r); err == nil {
					data = d
				}
			}
		}
		if mt == "text/plain" {
			plain.Write(data)
			plain.WriteString("\n")
		} else {
			html.Write(data)
		}
	case mt == "message/rfc822" || (mt == "application/octet-stream" && strings.HasSuffix(strings.ToLower(filename), ".eml")):
		// An email forwarded as an attachment: kept whole, read on its own.
		if len(e.Attached) < maxBulkEmails {
			e.Attached = append(e.Attached, data)
		}
	}
}

func decodeTransfer(enc string, r io.Reader) io.Reader {
	switch strings.ToLower(strings.TrimSpace(enc)) {
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, &newlineStripper{r: r})
	case "quoted-printable":
		return quotedprintable.NewReader(r)
	}
	return r
}

// newlineStripper drops CR/LF so base64 bodies with line breaks decode.
type newlineStripper struct{ r io.Reader }

func (n *newlineStripper) Read(p []byte) (int, error) {
	for {
		k, err := n.r.Read(p)
		j := 0
		for _, b := range p[:k] {
			if b != '\r' && b != '\n' && b != ' ' && b != '\t' {
				p[j] = b
				j++
			}
		}
		if j > 0 || err != nil {
			return j, err
		}
	}
}

var (
	htmlDropRe  = regexp.MustCompile(`(?is)<(script|style|head)[^>]*>.*?</(script|style|head)>`)
	htmlBreakRe = regexp.MustCompile(`(?i)<(br|/p|/div|/tr|/li|/h[1-6])[^>]*>`)
	htmlTagRe   = regexp.MustCompile(`(?s)<[^>]+>`)
	spaceRe     = regexp.MustCompile(`[ \t\f\v]+`)
	blankRe     = regexp.MustCompile(`\n\s*\n+`)
)

func htmlToText(s string) string {
	s = htmlDropRe.ReplaceAllString(s, " ")
	s = htmlBreakRe.ReplaceAllString(s, "\n")
	s = htmlTagRe.ReplaceAllString(s, " ")
	for _, r := range [][2]string{{"&nbsp;", " "}, {"&amp;", "&"}, {"&lt;", "<"}, {"&gt;", ">"}, {"&quot;", `"`}, {"&#39;", "'"}, {"&euro;", "€"}} {
		s = strings.ReplaceAll(s, r[0], r[1])
	}
	s = spaceRe.ReplaceAllString(s, " ")
	s = blankRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
