package payments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client talks to Razorpay's Orders API.
// https://razorpay.com/docs/api/orders/create/ — POST https://api.razorpay.com/v1/orders,
// Basic auth with (key id, key secret), amount in the smallest currency sub-unit.
type Client struct {
	KeyID     string
	KeySecret string
	// WebhookSecret is a DIFFERENT secret from KeySecret (see the two signature
	// schemes at the top of payments.go). Kept here so config stays in one place.
	WebhookSecret string
	// Currency is the DEFAULT charge currency for surfaces that have no account
	// context. Per-payment currency comes from the account (PAY-2), not here,
	// and no conversion happens anywhere.
	Currency string
	// BaseURL is overridable so tests can point at an httptest server. Empty
	// means Razorpay production.
	BaseURL string
	HTTP    *http.Client
}

const defaultBaseURL = "https://api.razorpay.com"

// ErrNotConfigured is returned when no Razorpay credentials are present. The
// India entity is not registered yet, so this is the expected state in every
// environment today — top-up returns a clean 503 rather than a confusing 500.
var ErrNotConfigured = errors.New("payments_not_configured")

// Configured reports whether real credentials are present.
func (c *Client) Configured() bool {
	return c != nil && c.KeyID != "" && c.KeySecret != ""
}

func (c *Client) baseURL() string {
	if c.BaseURL != "" {
		return c.BaseURL
	}
	return defaultBaseURL
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// Order is the subset of Razorpay's order object we depend on.
type Order struct {
	ID       string `json:"id"`
	Entity   string `json:"entity"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Status   string `json:"status"`
	Receipt  string `json:"receipt"`
}

// CreateOrder mints a Razorpay order.
//
// amountMinor is already in the smallest unit of `currency`, computed by the
// caller from the ACCOUNT'S billing currency (PAY-2). Nothing here converts
// between currencies: a customer is priced, charged, and credited in one
// currency end to end, so there is no exchange rate to get wrong.
//
// receipt is our own payment row id — Razorpay requires it to be unique and max
// 40 characters, and it is what lets us tie a webhook back to our record even
// if a response is lost in flight.
func (c *Client) CreateOrder(ctx context.Context, amountMinor int64, currency, receipt string, notes map[string]string) (*Order, error) {
	if !c.Configured() {
		return nil, ErrNotConfigured
	}
	if amountMinor <= 0 {
		return nil, fmt.Errorf("razorpay create order: non-positive amount %d", amountMinor)
	}
	minor := amountMinor
	if len(receipt) > 40 {
		receipt = receipt[:40]
	}
	body, _ := json.Marshal(map[string]any{
		"amount":   minor,
		"currency": currency,
		"receipt":  receipt,
		"notes":    notes,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/v1/orders", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(c.KeyID, c.KeySecret)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Surface Razorpay's own error text; a payment failure the operator
		// cannot read is a payment failure they cannot fix.
		return nil, fmt.Errorf("razorpay create order: HTTP %d: %s", resp.StatusCode, truncate(string(raw), 400))
	}
	var o Order
	if err := json.Unmarshal(raw, &o); err != nil {
		return nil, fmt.Errorf("razorpay create order: bad response: %w", err)
	}
	if o.ID == "" {
		return nil, errors.New("razorpay create order: response had no order id")
	}
	return &o, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// ---- webhook payload ----

// WebhookEnvelope is the subset of Razorpay's webhook body we read. The raw
// bytes are signature-checked BEFORE this is unmarshalled.
type WebhookEnvelope struct {
	Event   string `json:"event"`
	Payload struct {
		Payment struct {
			Entity struct {
				ID       string `json:"id"`
				OrderID  string `json:"order_id"`
				Amount   int64  `json:"amount"`
				Currency string `json:"currency"`
				Status   string `json:"status"`
				// ErrorDescription is present on payment.failed.
				ErrorDescription string `json:"error_description"`
			} `json:"entity"`
		} `json:"payment"`
		Refund struct {
			Entity struct {
				ID        string `json:"id"`
				PaymentID string `json:"payment_id"`
				Amount    int64  `json:"amount"`
			} `json:"entity"`
		} `json:"refund"`
	} `json:"payload"`
}

// PaymentRef pulls the (order id, payment id) a webhook refers to, across the
// payment and refund shapes. A refund event carries only the payment id, so the
// caller resolves the order from its own record.
func (w *WebhookEnvelope) PaymentRef() (orderID, paymentID string) {
	if w.Payload.Payment.Entity.ID != "" {
		return w.Payload.Payment.Entity.OrderID, w.Payload.Payment.Entity.ID
	}
	return "", w.Payload.Refund.Entity.PaymentID
}
