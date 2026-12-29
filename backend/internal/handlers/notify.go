package handlers

import (
	"context"
	"fmt"
	"log"
	"net/http"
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
		sent, failed, emailSent := h.RunReminders(ctx)
		log.Printf("daily job: standing orders=%d, reminders push sent=%d failed=%d email=%d", autoPaid, sent, failed, emailSent)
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
