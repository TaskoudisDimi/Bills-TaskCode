package models

import "time"

// Provider is stored in the global "providers" collection (seeded, read-only for users)
type Provider struct {
	ID          string `json:"id" firestore:"-"`
	Name        string `json:"name" firestore:"name"`
	Category    string `json:"category" firestore:"category"`
	PaymentURL  string `json:"payment_url" firestore:"payment_url"`
	Color       string `json:"color" firestore:"color"`
	Description string `json:"description" firestore:"description"`
}

// UserProvider is stored in the "userProviders" collection
type UserProvider struct {
	ID         string   `json:"id" firestore:"-"`
	UserID     string   `json:"user_id" firestore:"user_id"`
	ProviderID string   `json:"provider_id" firestore:"provider_id"`
	Provider   Provider `json:"provider" firestore:"provider"`
	Nickname   string   `json:"nickname" firestore:"nickname"`
	AccountNum string   `json:"account_num" firestore:"account_num"`
	// PaymentCode is the provider's RF code, remembered from the last bill that
	// had one. New bills of this provider start with it.
	PaymentCode string `json:"payment_code" firestore:"payment_code"`
}

// Member is stored in the "members" collection — a named person within one account
type Member struct {
	ID        string    `json:"id" firestore:"-"`
	UserID    string    `json:"user_id" firestore:"user_id"`
	Name      string    `json:"name" firestore:"name"`
	Color     string    `json:"color" firestore:"color"` // hex color for avatar
	CreatedAt time.Time `json:"created_at" firestore:"created_at"`
	UpdatedAt time.Time `json:"updated_at" firestore:"updated_at"`
}

// Bill is stored in the "bills" collection
type Bill struct {
	ID             string       `json:"id" firestore:"-"`
	UserID         string       `json:"user_id" firestore:"user_id"`
	MemberID       string       `json:"member_id" firestore:"member_id"`
	UserProviderID string       `json:"user_provider_id" firestore:"user_provider_id"`
	UserProvider   UserProvider `json:"user_provider" firestore:"user_provider"`
	Amount         float64      `json:"amount" firestore:"amount"`
	PaidAmount     float64      `json:"paid_amount" firestore:"paid_amount"`
	DueDate        time.Time    `json:"due_date" firestore:"due_date"`
	IssuedDate     *time.Time   `json:"issued_date" firestore:"issued_date"`
	Status         string       `json:"status" firestore:"status"`
	PaidAt         *time.Time   `json:"paid_at" firestore:"paid_at"`
	Notes          string       `json:"notes" firestore:"notes"`
	PaymentCode    string       `json:"payment_code" firestore:"payment_code"`
	PaymentURL     string       `json:"payment_url" firestore:"payment_url"`
	PaymentCardID  string       `json:"payment_card_id" firestore:"payment_card_id"`
	AutoPay        bool         `json:"auto_pay" firestore:"auto_pay"`   // paid by standing order (πάγια εντολή)
	AutoPaid       bool         `json:"auto_paid" firestore:"auto_paid"` // marked paid by the standing-order job
	// Source is how the bill got in: "" (typed or scanned) or "email" (forwarded).
	Source        string `json:"source,omitempty" firestore:"source,omitempty"`
	Recurring     bool   `json:"recurring" firestore:"recurring"`
	AttachmentURL string `json:"attachment_url" firestore:"attachment_url"`
	// Splitting between household members (Splitwise-style). Empty SplitMemberIDs = not split.
	PaidByMemberID string    `json:"paid_by_member_id" firestore:"paid_by_member_id"`
	SplitMemberIDs []string  `json:"split_member_ids" firestore:"split_member_ids"`
	CreatedAt      time.Time `json:"created_at" firestore:"created_at"`
	UpdatedAt      time.Time `json:"updated_at" firestore:"updated_at"`
	// Set at response time only (not stored in Firestore)
	SharedFrom       string `json:"shared_from,omitempty" firestore:"-"`
	SharedPermission string `json:"shared_permission,omitempty" firestore:"-"`
}

// SharedAccess is stored in the "sharedAccess" collection
type SharedAccess struct {
	ID              string    `json:"id" firestore:"-"`
	OwnerUID        string    `json:"owner_uid" firestore:"owner_uid"`
	SharedWithUID   string    `json:"shared_with_uid" firestore:"shared_with_uid"`
	OwnerDisplay    string    `json:"owner_display" firestore:"owner_display"`
	Permission      string    `json:"permission" firestore:"permission"` // "read" | "write"
	Status          string    `json:"status" firestore:"status"`         // "pending" | "active"
	InviteCode      string    `json:"invite_code" firestore:"invite_code"`
	InviteExpiresAt time.Time `json:"invite_expires_at" firestore:"invite_expires_at"`
	// ProviderFilter holds user_provider_ids to share; empty slice means share all bills
	ProviderFilter []string   `json:"provider_filter" firestore:"provider_filter"`
	CreatedAt      time.Time  `json:"created_at" firestore:"created_at"`
	AcceptedAt     *time.Time `json:"accepted_at" firestore:"accepted_at"`
}

// Expense is stored in the "expenses" collection
type Expense struct {
	ID          string     `json:"id" firestore:"-"`
	UserID      string     `json:"user_id" firestore:"user_id"`
	MemberID    string     `json:"member_id" firestore:"member_id"`
	Month       string     `json:"month" firestore:"month"` // YYYY-MM
	Name        string     `json:"name" firestore:"name"`
	Amount      float64    `json:"amount" firestore:"amount"`
	Category    string     `json:"category" firestore:"category"`
	Status      string     `json:"status" firestore:"status"`
	Store       string     `json:"store" firestore:"store"`
	Notes       string     `json:"notes" firestore:"notes"`
	PlannedDate *time.Time `json:"planned_date" firestore:"planned_date"`
	BoughtAt    *time.Time `json:"bought_at" firestore:"bought_at"`
	CreatedAt   time.Time  `json:"created_at" firestore:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at" firestore:"updated_at"`
}

// UserProviderTemplate is stored in "userProviderTemplates" — user-created reusable provider shortcuts
type UserProviderTemplate struct {
	ID         string `json:"id" firestore:"-"`
	UserID     string `json:"user_id" firestore:"user_id"`
	Name       string `json:"name" firestore:"name"`
	Category   string `json:"category" firestore:"category"`
	Color      string `json:"color" firestore:"color"`
	PaymentURL string `json:"payment_url" firestore:"payment_url"`
}

// Card stores payment card metadata (no actual card numbers — PCI DSS)
type Card struct {
	ID               string    `json:"id" firestore:"-"`
	UserID           string    `json:"user_id" firestore:"user_id"`
	Nickname         string    `json:"nickname" firestore:"nickname"`
	LastFour         string    `json:"last_four" firestore:"last_four"`
	ExpiryMM         int       `json:"expiry_mm" firestore:"expiry_mm"`
	ExpiryYY         int       `json:"expiry_yy" firestore:"expiry_yy"`
	CardType         string    `json:"card_type" firestore:"card_type"` // visa, mastercard, amex, other
	IsDefault        bool      `json:"is_default" firestore:"is_default"`
	Color            string    `json:"color" firestore:"color"`
	HasSecureDetails bool      `json:"has_secure_details" firestore:"has_secure_details"`
	CreatedAt        time.Time `json:"created_at" firestore:"created_at"`
	UpdatedAt        time.Time `json:"updated_at" firestore:"updated_at"`
}

// BankConnection is a user's Enable Banking session, stored in
// "bankConnections" under the user's ID (one bank per user).
type BankConnection struct {
	UserID       string        `json:"user_id" firestore:"user_id"`
	SessionID    string        `json:"-" firestore:"session_id"`
	BankName     string        `json:"bank_name" firestore:"bank_name"`
	BankCountry  string        `json:"bank_country" firestore:"bank_country"`
	Accounts     []BankAccount `json:"accounts" firestore:"accounts"`
	ValidUntil   time.Time     `json:"valid_until" firestore:"valid_until"`
	Status       string        `json:"status" firestore:"status"` // AUTHORIZED, EXPIRED, REVOKED, …
	LastSyncedAt *time.Time    `json:"last_synced_at" firestore:"last_synced_at"`
	ExpiryWarned bool          `json:"-" firestore:"expiry_warned"`
	CreatedAt    time.Time     `json:"created_at" firestore:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at" firestore:"updated_at"`
}

// BankAccount is one account shared through a BankConnection.
type BankAccount struct {
	UID  string `json:"-" firestore:"uid"`
	Name string `json:"name" firestore:"name"`
	IBAN string `json:"iban" firestore:"iban"` // masked: GR•• ••1234
}

// Income is stored in the "income" collection
type Income struct {
	ID          string    `json:"id" firestore:"-"`
	UserID      string    `json:"user_id" firestore:"user_id"`
	MemberID    string    `json:"member_id" firestore:"member_id"`
	Description string    `json:"description" firestore:"description"`
	Amount      float64   `json:"amount" firestore:"amount"`
	Month       string    `json:"month" firestore:"month"` // YYYY-MM
	CreatedAt   time.Time `json:"created_at" firestore:"created_at"`
	UpdatedAt   time.Time `json:"updated_at" firestore:"updated_at"`
}

// Settlement records a repayment between two members, stored in "settlements"
type Settlement struct {
	ID           string    `json:"id" firestore:"-"`
	UserID       string    `json:"user_id" firestore:"user_id"`
	Month        string    `json:"month" firestore:"month"` // YYYY-MM
	FromMemberID string    `json:"from_member_id" firestore:"from_member_id"`
	ToMemberID   string    `json:"to_member_id" firestore:"to_member_id"`
	Amount       float64   `json:"amount" firestore:"amount"`
	CreatedAt    time.Time `json:"created_at" firestore:"created_at"`
}
