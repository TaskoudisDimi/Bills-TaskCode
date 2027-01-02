// Package enablebanking is a small client for the Enable Banking API
// (account information only): list banks, let a user authorize access at
// their bank, and read the accounts' transactions.
// Docs: https://enablebanking.com/docs/api/reference/
package enablebanking

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const baseURL = "https://api.enablebanking.com"

// Client talks to Enable Banking as one registered application.
type Client struct {
	appID string
	key   *rsa.PrivateKey
	http  *http.Client

	mu     sync.Mutex
	jwt    string
	jwtExp time.Time
}

// New builds a client from the application ID and its private key in PEM
// (PKCS#1 or PKCS#8). It returns nil when either is missing, so callers can
// treat the integration as not configured.
func New(appID string, keyPEM []byte) (*Client, error) {
	if appID == "" || len(keyPEM) == 0 {
		return nil, nil
	}
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		return nil, errors.New("enablebanking: private key is not PEM")
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = k
	} else if k8, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rk, ok := k8.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("enablebanking: private key is not RSA")
		}
		key = rk
	} else {
		return nil, fmt.Errorf("enablebanking: cannot parse private key: %w", err)
	}
	return &Client{appID: appID, key: key, http: &http.Client{Timeout: 30 * time.Second}}, nil
}

// FromEnv reads ENABLE_BANKING_APP_ID and the key, from the file named by
// ENABLE_BANKING_KEY_FILE or inline in ENABLE_BANKING_PRIVATE_KEY (with \n
// for line breaks, as env files keep one line per variable).
func FromEnv() (*Client, error) {
	appID := strings.TrimSpace(os.Getenv("ENABLE_BANKING_APP_ID"))
	var keyPEM []byte
	if path := os.Getenv("ENABLE_BANKING_KEY_FILE"); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("enablebanking: read key file: %w", err)
		}
		keyPEM = b
	} else if inline := os.Getenv("ENABLE_BANKING_PRIVATE_KEY"); inline != "" {
		keyPEM = []byte(strings.ReplaceAll(inline, `\n`, "\n"))
	}
	return New(appID, keyPEM)
}

// token returns a JWT signed with the application key, reused until close to
// expiry. Enable Banking accepts at most 24 hours; an hour is plenty.
func (c *Client) token() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.jwt != "" && now.Before(c.jwtExp.Add(-5*time.Minute)) {
		return c.jwt, nil
	}
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	exp := now.Add(time.Hour)
	signing := enc(map[string]string{"typ": "JWT", "alg": "RS256", "kid": c.appID}) + "." +
		enc(map[string]any{"iss": "enablebanking.com", "aud": "api.enablebanking.com", "iat": now.Unix(), "exp": exp.Unix()})
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	c.jwt, c.jwtExp = signing+"."+base64.RawURLEncoding.EncodeToString(sig), exp
	return c.jwt, nil
}

// PSU describes the user when they are online. Enable Banking passes it to
// the bank; banks limit background fetches, not the ones a user starts.
type PSU struct {
	IP, UserAgent string
}

// APIError is a non-2xx answer from Enable Banking.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("enablebanking: HTTP %d: %s", e.Status, e.Body)
}

func (c *Client) do(ctx context.Context, method, path string, body, out any, psu *PSU) error {
	tok, err := c.token()
	if err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// Either all required PSU headers or none: send both only when both are known.
	if psu != nil && psu.IP != "" && psu.UserAgent != "" {
		req.Header.Set("Psu-Ip-Address", psu.IP)
		req.Header.Set("Psu-User-Agent", psu.UserAgent)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &APIError{Status: resp.StatusCode, Body: truncate(string(data), 500)}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// ASPSP is a bank that can be connected.
type ASPSP struct {
	Name                   string   `json:"name"`
	Country                string   `json:"country"`
	Logo                   string   `json:"logo"`
	PSUTypes               []string `json:"psu_types"`
	MaximumConsentValidity int64    `json:"maximum_consent_validity"` // seconds
	Beta                   bool     `json:"beta"`
	BIC                    string   `json:"bic"`
}

// ASPSPs lists the banks of a country that offer account information.
func (c *Client) ASPSPs(ctx context.Context, country string) ([]ASPSP, error) {
	var out struct {
		ASPSPs []ASPSP `json:"aspsps"`
	}
	q := url.Values{"country": {country}, "service": {"AIS"}}
	if err := c.do(ctx, http.MethodGet, "/aspsps?"+q.Encode(), nil, &out, nil); err != nil {
		return nil, err
	}
	return out.ASPSPs, nil
}

// StartAuth returns the URL to send the user to, where their bank asks them
// to approve access until validUntil. The bank returns them to redirectURL
// with ?code=…&state=… (or ?error=…).
func (c *Client) StartAuth(ctx context.Context, aspspName, country, redirectURL, state string, validUntil time.Time) (string, error) {
	body := map[string]any{
		"access":       map[string]any{"valid_until": validUntil.UTC().Format("2006-01-02T15:04:05.000000-07:00")},
		"aspsp":        map[string]string{"name": aspspName, "country": country},
		"state":        state,
		"redirect_url": redirectURL,
		"psu_type":     "personal",
		"language":     "el",
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := c.do(ctx, http.MethodPost, "/auth", body, &out, nil); err != nil {
		return "", err
	}
	return out.URL, nil
}

// Account is one account the user shared.
type Account struct {
	UID      string `json:"uid"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Product  string `json:"product"`
	// CashAccountType is the ISO 20022 kind: CACC current, CARD card, SVGS savings.
	CashAccountType string `json:"cash_account_type"`
	AccountID       struct {
		IBAN string `json:"iban"`
	} `json:"account_id"`
}

// Session is the access a user granted.
type Session struct {
	SessionID string    `json:"session_id"`
	Accounts  []Account `json:"accounts"`
	Access    struct {
		ValidUntil time.Time `json:"valid_until"`
	} `json:"access"`
	ASPSP struct {
		Name    string `json:"name"`
		Country string `json:"country"`
	} `json:"aspsp"`
}

// CreateSession exchanges the code from the redirect for a session.
func (c *Client) CreateSession(ctx context.Context, code string) (*Session, error) {
	var s Session
	if err := c.do(ctx, http.MethodPost, "/sessions", map[string]string{"code": code}, &s, nil); err != nil {
		return nil, err
	}
	return &s, nil
}

// SessionStatus is AUTHORIZED while access works; anything else
// (EXPIRED, REVOKED, CLOSED, …) means the user has to connect again.
func (c *Client) SessionStatus(ctx context.Context, sessionID string) (string, error) {
	var out struct {
		Status string `json:"status"`
	}
	if err := c.do(ctx, http.MethodGet, "/sessions/"+url.PathEscape(sessionID), nil, &out, nil); err != nil {
		return "", err
	}
	return out.Status, nil
}

// DeleteSession ends the access; the bank consent is closed if possible.
func (c *Client) DeleteSession(ctx context.Context, sessionID string) error {
	return c.do(ctx, http.MethodDelete, "/sessions/"+url.PathEscape(sessionID), nil, nil, nil)
}

// Amount is a money amount; Enable Banking sends it as a decimal string.
type Amount struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

// Party is a creditor or debtor.
type Party struct {
	Name string `json:"name"`
}

// Transaction is one booked or pending transaction.
type Transaction struct {
	EntryReference       string   `json:"entry_reference"`
	TransactionID        string   `json:"transaction_id"`
	TransactionAmount    Amount   `json:"transaction_amount"`
	CreditDebitIndicator string   `json:"credit_debit_indicator"` // CRDT | DBIT
	Status               string   `json:"status"`                 // BOOK, PDNG, …
	BookingDate          string   `json:"booking_date"`
	ValueDate            string   `json:"value_date"`
	TransactionDate      string   `json:"transaction_date"`
	Creditor             *Party   `json:"creditor"`
	Debtor               *Party   `json:"debtor"`
	RemittanceInfo       []string `json:"remittance_information"`
	MerchantCategoryCode string   `json:"merchant_category_code"`
	ReferenceNumber      string   `json:"reference_number"`
	Note                 string   `json:"note"`
	BankTransactionCode  *struct {
		Description string `json:"description"`
	} `json:"bank_transaction_code"`
}

// Transactions reads an account's transactions from dateFrom (YYYY-MM-DD),
// following continuation keys, at most maxPages pages.
func (c *Client) Transactions(ctx context.Context, accountUID, dateFrom string, psu *PSU) ([]Transaction, error) {
	const maxPages = 20
	var all []Transaction
	key := ""
	for page := 0; page < maxPages; page++ {
		q := url.Values{"date_from": {dateFrom}}
		if key != "" {
			q.Set("continuation_key", key)
		}
		var out struct {
			Transactions    []Transaction `json:"transactions"`
			ContinuationKey string        `json:"continuation_key"`
		}
		if err := c.do(ctx, http.MethodGet, "/accounts/"+url.PathEscape(accountUID)+"/transactions?"+q.Encode(), nil, &out, psu); err != nil {
			return all, err
		}
		all = append(all, out.Transactions...)
		if out.ContinuationKey == "" || out.ContinuationKey == key {
			break
		}
		key = out.ContinuationKey
	}
	return all, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
