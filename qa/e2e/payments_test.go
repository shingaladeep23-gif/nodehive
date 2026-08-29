// PAY-1 inbound payments. The money-critical logic (signature verification,
// idempotency, out-of-order events) is proven DB-free in
// controlplane/internal/payments; these cover the wiring — that an unsigned
// webhook cannot move money, and that top-up is gated correctly when the rail
// is not configured, which is its state until the India entity exists.
package e2e

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"
)

// With no Razorpay credentials configured (today, and every environment until
// the entity is registered) top-up must refuse cleanly rather than 500.
func TestTopUpDisabledWithoutCredentials(t *testing.T) {
	e := startEnv(t)
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "buyer@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup")
	}
	e.verifyLastEmail()
	if s := e.do("POST", "/v1/billing/topup", map[string]any{"amount_usd": 50}, nil, ""); s != 503 {
		t.Fatalf("top-up without credentials must be 503, got %d", s)
	}
	// The billing surface says so, so the console can hide the button.
	var bill struct {
		PaymentsEnabled bool             `json:"payments_enabled"`
		Payments        []map[string]any `json:"payments"`
	}
	if s := e.do("GET", "/v1/billing", nil, &bill, ""); s != 200 {
		t.Fatalf("billing: %d", s)
	}
	if bill.PaymentsEnabled {
		t.Fatal("payments_enabled must be false with no credentials")
	}
	if bill.Payments == nil {
		t.Fatal("payments must be an empty array, not null")
	}
}

// The webhook is unauthenticated by necessity, so the signature IS the
// authentication. An unsigned or wrongly-signed callback must not be accepted —
// this is the one endpoint where getting it wrong hands out free credit.
func TestWebhookRejectsBadSignatures(t *testing.T) {
	e := startEnv(t)
	body := []byte(`{"event":"payment.captured","payload":{"payment":{"entity":{"id":"pay_x","order_id":"order_x","amount":5000,"currency":"USD"}}}}`)

	for _, c := range []struct {
		name string
		sig  string
	}{
		{"no signature header", ""},
		{"garbage signature", "deadbeef"},
		// Signed with a plausible-but-wrong secret: the server has none
		// configured, so nothing can ever verify.
		{"signed with some other secret", hmacHex(body, "attacker-guess")},
	} {
		req, _ := http.NewRequest("POST", e.ts.URL+"/webhooks/razorpay", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if c.sig != "" {
			req.Header.Set("X-Razorpay-Signature", c.sig)
		}
		resp, err := e.cli.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Errorf("%s: want 401, got %d", c.name, resp.StatusCode)
		}
	}

	// Nothing was written: no credit, no payment row, no webhook audit row.
	ctx := context.Background()
	var credits, pays, events int
	if err := e.st.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM account_credits),
		(SELECT count(*) FROM payments),
		(SELECT count(*) FROM payment_webhook_events)`).Scan(&credits, &pays, &events); err != nil {
		t.Fatalf("counts: %v", err)
	}
	if credits != 0 || pays != 0 || events != 0 {
		t.Fatalf("rejected webhooks must write nothing; credits=%d payments=%d events=%d", credits, pays, events)
	}
}

func hmacHex(body []byte, secret string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}
