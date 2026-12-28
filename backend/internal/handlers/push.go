package handlers

import (
	"context"
	"fmt"
	"log"
	"math"
	"time"

	"cloud.google.com/go/firestore"
	firebasesdk "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"github.com/dimitris-taskou/cost-calculator/internal/models"
)

// priceAlertThreshold is the minimum relative increase vs the provider's
// previous bill that triggers a push notification (0.10 = +10%).
const priceAlertThreshold = 0.10

// Pusher sends FCM web-push notifications to a user's registered device.
type Pusher struct {
	fs  *firestore.Client
	app *firebasesdk.App
}

func NewPusher(fs *firestore.Client, app *firebasesdk.App) *Pusher {
	return &Pusher{fs: fs, app: app}
}

// loadSettings returns the user's settings with defaults applied.
func loadSettings(ctx context.Context, fs *firestore.Client, userID string) UserSettings {
	s := UserSettings{NotifDays: 3, Currency: "EUR"}
	if doc, err := fs.Collection("userSettings").Doc(userID).Get(ctx); err == nil {
		_ = doc.DataTo(&s)
	}
	if s.NotifDays <= 0 {
		s.NotifDays = 3
	}
	return s
}

// SendToUser delivers one notification to the user's FCM token, if any.
func (p *Pusher) SendToUser(ctx context.Context, userID, title, body string, data map[string]string) error {
	if p == nil || p.app == nil {
		return fmt.Errorf("push not configured")
	}
	doc, err := p.fs.Collection("fcmTokens").Doc(userID).Get(ctx)
	if err != nil {
		return err
	}
	token, _ := doc.Data()["token"].(string)
	if token == "" {
		return fmt.Errorf("no token")
	}
	client, err := p.app.Messaging(ctx)
	if err != nil {
		return err
	}
	_, err = client.Send(ctx, &messaging.Message{
		Token:        token,
		Notification: &messaging.Notification{Title: title, Body: body},
		Data:         data,
		Webpush: &messaging.WebpushConfig{
			Notification: &messaging.WebpushNotification{Icon: "/favicon.png"},
			FCMOptions:   &messaging.WebpushFCMOptions{Link: "https://bills.task-code.com/"},
		},
	})
	return err
}

func billName(b models.Bill) string {
	if b.UserProvider.Nickname != "" {
		return b.UserProvider.Nickname
	}
	if b.UserProvider.Provider.Name != "" {
		return b.UserProvider.Provider.Name
	}
	return "Λογαριασμός"
}

// CheckPriceIncrease compares a newly created bill with the same provider's
// previous bill and pushes an alert when it is ≥ priceAlertThreshold higher.
// Runs in its own goroutine, so it uses a fresh context.
func (p *Pusher) CheckPriceIncrease(bill models.Bill) {
	if p == nil || bill.UserProviderID == "" || bill.Amount <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if s := loadSettings(ctx, p.fs, bill.UserID); s.PriceAlerts != nil && !*s.PriceAlerts {
		return
	}

	docs, err := p.fs.Collection("bills").
		Where("user_id", "==", bill.UserID).
		Where("user_provider_id", "==", bill.UserProviderID).
		Documents(ctx).GetAll()
	if err != nil {
		return
	}
	var prev *models.Bill
	for _, d := range docs {
		if d.Ref.ID == bill.ID {
			continue
		}
		var b models.Bill
		if d.DataTo(&b) != nil || !b.DueDate.Before(bill.DueDate) || b.Amount <= 0 {
			continue
		}
		if prev == nil || b.DueDate.After(prev.DueDate) {
			bb := b
			prev = &bb
		}
	}
	if prev == nil {
		return
	}
	change := (bill.Amount - prev.Amount) / prev.Amount
	if change < priceAlertThreshold {
		return
	}

	body := fmt.Sprintf("%s: €%.2f, +%d%% από τον προηγούμενο (€%.2f)",
		billName(bill), bill.Amount, int(math.Round(change*100)), prev.Amount)
	if err := p.SendToUser(ctx, bill.UserID, "Αύξηση τιμής ▲", body, map[string]string{
		"bill_id": bill.ID,
		"type":    "price_increase",
	}); err != nil {
		log.Printf("price alert for %s not sent: %v", bill.UserID, err)
	}
}
