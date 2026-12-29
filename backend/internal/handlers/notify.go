package handlers

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	firebasesdk "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"github.com/dimitris-taskou/cost-calculator/internal/email"
	"github.com/dimitris-taskou/cost-calculator/internal/models"
	"github.com/gin-gonic/gin"
)

type NotifyHandler struct {
	fs              *firestore.Client
	app             *firebasesdk.App
	schedulerSecret string
	emailClient     *email.Client
}

func NewNotifyHandler(fs *firestore.Client, app *firebasesdk.App, schedulerSecret string, emailClient *email.Client) *NotifyHandler {
	return &NotifyHandler{fs: fs, app: app, schedulerSecret: schedulerSecret, emailClient: emailClient}
}

// POST /api/notify/register — save FCM token for current user
func (h *NotifyHandler) RegisterToken(c *gin.Context) {
	userID := c.MustGet("user_id").(string)
	var req struct {
		Token string `json:"token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := context.Background()
	_, err := h.fs.Collection("fcmTokens").Doc(userID).Set(ctx, map[string]interface{}{
		"token":      req.Token,
		"user_id":    userID,
		"updated_at": time.Now(),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not save token"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// POST /api/notify/send-reminders — manual trigger (X-Scheduler-Secret header)
func (h *NotifyHandler) SendReminders(c *gin.Context) {
	got := c.GetHeader("X-Scheduler-Secret")
	if h.schedulerSecret == "" || got != h.schedulerSecret {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	if h.app == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "firebase app not available"})
		return
	}
	sent, failed, emailSent := h.RunReminders(c.Request.Context())
	c.JSON(http.StatusOK, gin.H{"sent": sent, "errors": failed, "email_sent": emailSent})
}

// StartDailyReminders runs RunReminders once per day after 09:00 Athens time.
// The last run date is stored in Firestore, so restarts don't send twice.
func (h *NotifyHandler) StartDailyReminders(ctx context.Context) {
	if h.app == nil {
		return
	}
	loc, err := time.LoadLocation("Europe/Athens")
	if err != nil {
		loc = time.FixedZone("EET", 2*3600)
	}
	ref := h.fs.Collection("system").Doc("reminders")
	tick := func() {
		now := time.Now().In(loc)
		if now.Hour() < 9 {
			return
		}
		today := now.Format("2006-01-02")
		claimed := false
		err := h.fs.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
			doc, err := tx.Get(ref)
			if err == nil {
				if last, _ := doc.Data()["last_run"].(string); last == today {
					return nil
				}
			}
			claimed = true
			return tx.Set(ref, map[string]interface{}{"last_run": today, "ran_at": time.Now()})
		})
		if err != nil || !claimed {
			return
		}
		autoPaid := h.RunStandingOrders(ctx)
		headsUp := h.RunStandingOrderHeadsUp(ctx)
		sent, failed, emailSent := h.RunReminders(ctx)
		log.Printf("daily job: standing orders=%d, heads-up=%d, reminders push sent=%d failed=%d email=%d", autoPaid, headsUp, sent, failed, emailSent)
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

// RunReminders pushes a notification for every unpaid bill that is overdue or
// due within the user's chosen window (settings.notif_days), for users who
// have notifications enabled.
func (h *NotifyHandler) RunReminders(ctx context.Context) (sent, failed, emailSent int) {
	msgClient, err := h.app.Messaging(ctx)
	if err != nil {
		log.Printf("reminders: messaging unavailable: %v", err)
		return
	}
	tokenDocs, err := h.fs.Collection("fcmTokens").Documents(ctx).GetAll()
	if err != nil {
		log.Printf("reminders: list tokens: %v", err)
		return
	}

	now := time.Now()
	emailByUser := map[string][]email.BillItem{}

	for _, tokenDoc := range tokenDocs {
		var td struct {
			Token  string `firestore:"token"`
			UserID string `firestore:"user_id"`
		}
		if err := tokenDoc.DataTo(&td); err != nil || td.Token == "" || td.UserID == "" {
			continue
		}
		settings := loadSettings(ctx, h.fs, td.UserID)
		if !settings.NotifEnabled {
			continue
		}
		windowEnd := now.Add(time.Duration(settings.NotifDays) * 24 * time.Hour)

		billDocs, err := h.fs.Collection("bills").Where("user_id", "==", td.UserID).Documents(ctx).GetAll()
		if err != nil {
			continue
		}

		var lines []string
		total := 0.0
		for _, billDoc := range billDocs {
			var bill models.Bill
			if err := billDoc.DataTo(&bill); err != nil || bill.Status == "paid" {
				continue
			}
			// Standing orders pay themselves; RunStandingOrders handles them
			if bill.AutoPay && bill.DueDate.After(now.Add(-7*24*time.Hour)) {
				continue
			}
			if bill.DueDate.After(windowEnd) {
				continue
			}
			owed := bill.Amount - bill.PaidAmount
			if owed <= 0 {
				continue
			}
			name := billName(bill)
			if bill.DueDate.Before(now) {
				// Only nag about bills that went overdue in the last 30 days
				if now.Sub(bill.DueDate) > 30*24*time.Hour {
					continue
				}
				lines = append(lines, fmt.Sprintf("%s ληξιπρόθεσμος (€%.2f)", name, owed))
			} else {
				days := int(bill.DueDate.Sub(now).Hours()/24) + 1
				when := fmt.Sprintf("σε %d ημέρες", days)
				if days <= 1 {
					when = "αύριο"
				}
				lines = append(lines, fmt.Sprintf("%s λήγει %s (€%.2f)", name, when, owed))
			}
			total += owed
			emailByUser[td.UserID] = append(emailByUser[td.UserID], email.BillItem{
				Name: name, Amount: owed, DueDate: bill.DueDate.Format("02/01/2006"),
			})
		}
		if len(lines) == 0 {
			continue
		}

		// One grouped notification per user instead of one per bill
		title := "Υπενθύμιση πληρωμής"
		body := lines[0]
		if len(lines) > 1 {
			title = fmt.Sprintf("%d λογαριασμοί προς πληρωμή · €%.2f", len(lines), total)
			body = strings.Join(lines, "\n")
		}
		msg := &messaging.Message{
			Token:        td.Token,
			Notification: &messaging.Notification{Title: title, Body: body},
			Data:         map[string]string{"type": "bill_reminder"},
			Webpush: &messaging.WebpushConfig{
				Notification: &messaging.WebpushNotification{Icon: "/favicon.png"},
				FCMOptions:   &messaging.WebpushFCMOptions{Link: "https://bills.task-code.com/"},
			},
		}
		if _, err := msgClient.Send(ctx, msg); err != nil {
			failed++
		} else {
			sent++
		}
	}

	// Email reminders via Resend (only when configured)
	if h.emailClient != nil && len(emailByUser) > 0 {
		if authClient, err := h.app.Auth(ctx); err == nil {
			for uid, items := range emailByUser {
				userRecord, err := authClient.GetUser(ctx, uid)
				if err != nil || userRecord.Email == "" {
					continue
				}
				if err := h.emailClient.Send(userRecord.Email, "Υπενθύμιση πληρωμής λογαριασμών", email.ReminderHTML(items)); err == nil {
					emailSent++
				}
			}
		}
	}
	return
}

// RunStandingOrders marks bills that are paid by standing order (auto_pay)
// as paid once their due date arrives, creates the next recurring bill and
// notifies the user (who can undo it in the app if the debit failed).
func (h *NotifyHandler) RunStandingOrders(ctx context.Context) int {
	loc, err := time.LoadLocation("Europe/Athens")
	if err != nil {
		loc = time.FixedZone("EET", 2*3600)
	}
	now := time.Now()
	y, m, d := now.In(loc).Date()
	endOfToday := time.Date(y, m, d, 23, 59, 59, 0, loc)

	docs, err := h.fs.Collection("bills").Where("auto_pay", "==", true).Documents(ctx).GetAll()
	if err != nil {
		log.Printf("standing orders: query: %v", err)
		return 0
	}

	type paidItem struct {
		name   string
		amount float64
	}
	byUser := map[string][]paidItem{}
	count := 0
	for _, doc := range docs {
		var b models.Bill
		if doc.DataTo(&b) != nil || b.Status == "paid" || b.DueDate.After(endOfToday) {
			continue
		}
		// Only settle bills that came due recently; very old unpaid ones
		// need the user's attention rather than a silent "paid".
		if now.Sub(b.DueDate) > 7*24*time.Hour {
			continue
		}
		if _, err := doc.Ref.Update(ctx, []firestore.Update{
			{Path: "status", Value: "paid"},
			{Path: "paid_at", Value: b.DueDate},
			{Path: "paid_amount", Value: b.Amount},
			{Path: "auto_paid", Value: true},
			{Path: "updated_at", Value: now},
		}); err != nil {
			continue
		}
		count++
		createNextRecurring(ctx, h.fs, b, now)
		byUser[b.UserID] = append(byUser[b.UserID], paidItem{billName(b), b.Amount})
	}

	if h.app != nil {
		pusher := NewPusher(h.fs, h.app)
		for uid, items := range byUser {
			title := "Πληρώθηκε αυτόματα με πάγια εντολή"
			body := fmt.Sprintf("%s: €%.2f", items[0].name, items[0].amount)
			if len(items) > 1 {
				total := 0.0
				names := make([]string, 0, len(items))
				for _, it := range items {
					total += it.amount
					names = append(names, it.name)
				}
				title = fmt.Sprintf("%d λογαριασμοί πληρώθηκαν αυτόματα · €%.2f", len(items), total)
				body = strings.Join(names, ", ")
			}
			body += ". Αν δεν χρεώθηκες, πάτα «Αναίρεση» στην εφαρμογή."
			if err := pusher.SendToUser(ctx, uid, title, body, map[string]string{"type": "standing_order"}); err != nil {
				log.Printf("standing order push for %s not sent: %v", uid, err)
			}
		}
	}
	return count
}

// usualRise is how much above the provider's average a standing-order bill
// must be before the heads-up warns about it.
const usualRise = 0.20

type headsUpItem struct {
	billID  string
	name    string
	amount  float64
	average float64 // average of earlier bills of the provider; 0 = unknown
}

// RunStandingOrderHeadsUp pushes, the day before, which standing orders will
// be charged tomorrow, so the user can top up the account, and warns when a
// bill is well above the provider's usual amount. Returns the users notified.
func (h *NotifyHandler) RunStandingOrderHeadsUp(ctx context.Context) int {
	if h.app == nil {
		return 0
	}
	loc, err := time.LoadLocation("Europe/Athens")
	if err != nil {
		loc = time.FixedZone("EET", 2*3600)
	}
	ty, tm, td := time.Now().In(loc).AddDate(0, 0, 1).Date()

	docs, err := h.fs.Collection("bills").Where("auto_pay", "==", true).Documents(ctx).GetAll()
	if err != nil {
		log.Printf("standing order heads-up: query: %v", err)
		return 0
	}

	byUser := map[string][]headsUpItem{}
	for _, doc := range docs {
		var b models.Bill
		if doc.DataTo(&b) != nil || b.Status == "paid" {
			continue
		}
		if y, m, d := b.DueDate.In(loc).Date(); y != ty || m != tm || d != td {
			continue
		}
		owed := b.Amount - b.PaidAmount
		if owed <= 0 {
			continue
		}
		byUser[b.UserID] = append(byUser[b.UserID], headsUpItem{
			billID:  doc.Ref.ID,
			name:    billName(b),
			amount:  owed,
			average: h.providerAverage(ctx, b, doc.Ref.ID),
		})
	}

	pusher := NewPusher(h.fs, h.app)
	notified := 0
	for uid, items := range byUser {
		if s := loadSettings(ctx, h.fs, uid); s.StandingOrderAlerts != nil && !*s.StandingOrderAlerts {
			continue
		}
		title, body := buildHeadsUp(items)
		data := map[string]string{"type": "standing_order_heads_up"}
		if len(items) == 1 {
			data["bill_id"] = items[0].billID
		}
		if err := pusher.SendToUser(ctx, uid, title, body, data); err != nil {
			log.Printf("standing order heads-up for %s not sent: %v", uid, err)
			continue
		}
		notified++
	}
	return notified
}

// providerAverage is the average of up to the 6 latest earlier bills of the
// same provider, or 0 when there are none.
func (h *NotifyHandler) providerAverage(ctx context.Context, b models.Bill, billID string) float64 {
	if b.UserProviderID == "" {
		return 0
	}
	docs, err := h.fs.Collection("bills").
		Where("user_id", "==", b.UserID).
		Where("user_provider_id", "==", b.UserProviderID).
		Documents(ctx).GetAll()
	if err != nil {
		return 0
	}
	var prev []models.Bill
	for _, d := range docs {
		var o models.Bill
		if d.Ref.ID == billID || d.DataTo(&o) != nil || o.Amount <= 0 || !o.DueDate.Before(b.DueDate) {
			continue
		}
		prev = append(prev, o)
	}
	sort.Slice(prev, func(i, j int) bool { return prev[i].DueDate.After(prev[j].DueDate) })
	if len(prev) > 6 {
		prev = prev[:6]
	}
	if len(prev) == 0 {
		return 0
	}
	sum := 0.0
	for _, o := range prev {
		sum += o.Amount
	}
	return sum / float64(len(prev))
}

func buildHeadsUp(items []headsUpItem) (title, body string) {
	total := 0.0
	for _, it := range items {
		total += it.amount
	}
	if len(items) == 1 {
		title = "Αύριο χρεώνεται πάγια εντολή"
		body = fmt.Sprintf("%s: €%.2f. Έλεγξε ότι υπάρχει υπόλοιπο στον λογαριασμό χρέωσης.", items[0].name, items[0].amount)
	} else {
		title = fmt.Sprintf("Αύριο χρεώνονται %d πάγιες · €%.2f", len(items), total)
		parts := make([]string, 0, len(items))
		for _, it := range items {
			parts = append(parts, fmt.Sprintf("%s €%.2f", it.name, it.amount))
		}
		body = strings.Join(parts, ", ") + ". Έλεγξε ότι υπάρχει υπόλοιπο."
	}
	for _, it := range items {
		if it.average > 0 && it.amount >= it.average*(1+usualRise) {
			body += fmt.Sprintf(" ⚠ %s: %d%% πάνω από το συνηθισμένο (μ.ο. €%.2f).",
				it.name, int(math.Round((it.amount/it.average-1)*100)), it.average)
		}
	}
	return title, body
}
