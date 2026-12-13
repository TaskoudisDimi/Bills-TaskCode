package handlers

import (
	"context"
	"net/http"
	"time"

	"cloud.google.com/go/firestore"
	"firebase.google.com/go/v4/auth"
	"github.com/gin-gonic/gin"
)

type AdminHandler struct {
	fs         *firestore.Client
	authClient *auth.Client
}

func NewAdminHandler(fs *firestore.Client, authClient *auth.Client) *AdminHandler {
	return &AdminHandler{fs: fs, authClient: authClient}
}

type AdminStats struct {
	TotalUsers     int     `json:"total_users"`
	TotalBills     int     `json:"total_bills"`
	TotalPaid      int     `json:"total_paid"`
	TotalUnpaid    int     `json:"total_unpaid"`
	TotalRevenue   float64 `json:"total_revenue"`
	AgentJobsToday int     `json:"agent_jobs_today"`
	AgentJobsTotal int     `json:"agent_jobs_total"`
}

func (h *AdminHandler) GetStats(c *gin.Context) {
	ctx := context.Background()

	// Count distinct users via bills (Firestore has no user count API)
	billDocs, err := h.fs.Collection("bills").Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	users := make(map[string]bool)
	var paid, unpaid int
	var revenue float64

	for _, d := range billDocs {
		uid, _ := d.Data()["user_id"].(string)
		if uid != "" {
			users[uid] = true
		}
		status, _ := d.Data()["status"].(string)
		amount, _ := d.Data()["amount"].(float64)
		if status == "paid" {
			paid++
			revenue += amount
		} else {
			unpaid++
		}
	}

	// Agent jobs
	agentDocs, err := h.fs.Collection("agentJobs").Documents(ctx).GetAll()
	if err != nil {
		agentDocs = nil
	}

	today := time.Now().Truncate(24 * time.Hour)
	var agentToday int
	for _, d := range agentDocs {
		if ts, ok := d.Data()["created_at"].(time.Time); ok && ts.After(today) {
			agentToday++
		}
	}

	c.JSON(http.StatusOK, AdminStats{
		TotalUsers:     len(users),
		TotalBills:     len(billDocs),
		TotalPaid:      paid,
		TotalUnpaid:    unpaid,
		TotalRevenue:   revenue,
		AgentJobsToday: agentToday,
		AgentJobsTotal: len(agentDocs),
	})
}

type UserSummary struct {
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	Bills     int       `json:"bills"`
	Paid      int       `json:"paid"`
	Unpaid    int       `json:"unpaid"`
	LastBill  time.Time `json:"last_bill"`
	AgentJobs int       `json:"agent_jobs"`
}

func (h *AdminHandler) ListUsers(c *gin.Context) {
	ctx := context.Background()

	billDocs, err := h.fs.Collection("bills").Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	summaries := make(map[string]*UserSummary)
	for _, d := range billDocs {
		uid, _ := d.Data()["user_id"].(string)
		if uid == "" {
			continue
		}
		if summaries[uid] == nil {
			summaries[uid] = &UserSummary{UserID: uid}
		}
		s := summaries[uid]
		s.Bills++
		status, _ := d.Data()["status"].(string)
		if status == "paid" {
			s.Paid++
		} else {
			s.Unpaid++
		}
		if due, ok := d.Data()["due_date"].(time.Time); ok && due.After(s.LastBill) {
			s.LastBill = due
		}
	}

	agentDocs, _ := h.fs.Collection("agentJobs").Documents(ctx).GetAll()
	for _, d := range agentDocs {
		uid, _ := d.Data()["user_id"].(string)
		if uid != "" && summaries[uid] != nil {
			summaries[uid].AgentJobs++
		}
	}

	// Fetch emails from Firebase Auth
	if h.authClient != nil {
		for uid, s := range summaries {
			if u, err := h.authClient.GetUser(ctx, uid); err == nil {
				s.Email = u.Email
			}
		}
	}

	result := make([]*UserSummary, 0, len(summaries))
	for _, s := range summaries {
		result = append(result, s)
	}
	c.JSON(http.StatusOK, result)
}

type AgentEventLog struct {
	Type    string    `json:"type"`
	Message string    `json:"message"`
	Ref     string    `json:"ref,omitempty"`
	TS      time.Time `json:"ts"`
}

type AgentJobSummary struct {
	ID           string         `json:"id"`
	UserID       string         `json:"user_id"`
	BillID       string         `json:"bill_id"`
	ProviderName string         `json:"provider_name"`
	Amount       float64        `json:"amount"`
	Status       string         `json:"status"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	Events       []AgentEventLog `json:"events"`
}

func (h *AdminHandler) ListAgentJobs(c *gin.Context) {
	ctx := context.Background()

	docs, err := h.fs.Collection("agentJobs").OrderBy("created_at", firestore.Desc).Limit(100).Documents(ctx).GetAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	jobs := make([]AgentJobSummary, 0, len(docs))
	for _, d := range docs {
		data := d.Data()
		uid, _ := data["user_id"].(string)
		billID, _ := data["bill_id"].(string)
		status, _ := data["status"].(string)
		provider, _ := data["provider_name"].(string)
		amount, _ := data["amount"].(float64)
		createdAt, _ := data["created_at"].(time.Time)
		updatedAt, _ := data["updated_at"].(time.Time)

		var events []AgentEventLog
		if evs, ok := data["events"].([]any); ok {
			for _, e := range evs {
				if m, ok := e.(map[string]any); ok {
					ev := AgentEventLog{
						Type:    adminStrVal(m["type"]),
						Message: adminStrVal(m["message"]),
						Ref:     adminStrVal(m["ref"]),
					}
					if ts, ok := m["ts"].(time.Time); ok {
						ev.TS = ts
					}
					events = append(events, ev)
				}
			}
		}

		jobs = append(jobs, AgentJobSummary{
			ID:           d.Ref.ID,
			UserID:       uid,
			BillID:       billID,
			ProviderName: provider,
			Amount:       amount,
			Status:       status,
			CreatedAt:    createdAt,
			UpdatedAt:    updatedAt,
			Events:       events,
		})
	}
	c.JSON(http.StatusOK, jobs)
}

func adminStrVal(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
