package payments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// CreateOrder against a stand-in Razorpay: asserts the wire contract we depend
// on (POST /v1/orders, Basic auth, minor-unit integer amount) without ever
// touching the real API or any real money.
func TestCreateOrderRequestShape(t *testing.T) {
	var gotPath, gotUser, gotPass string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUser, gotPass, _ = r.BasicAuth()
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"order_TEST1","entity":"order","amount":2500,"currency":"USD","status":"created"}`))
	}))
	defer srv.Close()

	c := &Client{KeyID: "rzp_test_key", KeySecret: "secret", BaseURL: srv.URL}
	order, err := c.CreateOrder(context.Background(), 2500, "USD", "pay-row-id", map[string]string{"account_id": "acct1"})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if order.ID != "order_TEST1" {
		t.Fatalf("order id: %q", order.ID)
	}
	if gotPath != "/v1/orders" {
		t.Errorf("path = %q, want /v1/orders", gotPath)
	}
	if gotUser != "rzp_test_key" || gotPass != "secret" {
		t.Errorf("basic auth = %q/%q", gotUser, gotPass)
	}
	// Amount must be an INTEGER in minor units — sending 25.0 rupees/dollars
	// instead of 2500 would undercharge by 100x.
	if amt, ok := gotBody["amount"].(float64); !ok || amt != 2500 {
		t.Errorf("amount = %v, want 2500 minor units", gotBody["amount"])
	}
	if gotBody["currency"] != "USD" {
		t.Errorf("currency = %v", gotBody["currency"])
	}
	if gotBody["receipt"] != "pay-row-id" {
		t.Errorf("receipt = %v, want our own payment row id", gotBody["receipt"])
	}
}

// No credentials (today's state, and every state until the India entity
// exists): refuse cleanly rather than calling out with empty auth.
func TestCreateOrderRequiresConfiguration(t *testing.T) {
	c := &Client{}
	if c.Configured() {
		t.Fatal("empty client must not report configured")
	}
	if _, err := c.CreateOrder(context.Background(), 2500, "USD", "r", nil); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("want ErrNotConfigured, got %v", err)
	}
}

// A provider error must surface its text: a payment failure the operator cannot
// read is a payment failure they cannot fix.
func TestCreateOrderSurfacesProviderError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"description":"amount exceeds maximum"}}`))
	}))
	defer srv.Close()
	c := &Client{KeyID: "k", KeySecret: "s", BaseURL: srv.URL}
	_, err := c.CreateOrder(context.Background(), 2500, "USD", "r", nil)
	if err == nil || !strings.Contains(err.Error(), "amount exceeds maximum") {
		t.Fatalf("provider error must be surfaced, got %v", err)
	}
}

// A 200 with no order id must be an error, not a silently empty order that we
// would then store and never be able to reconcile.
func TestCreateOrderRejectsResponseWithoutID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"entity":"order"}`))
	}))
	defer srv.Close()
	c := &Client{KeyID: "k", KeySecret: "s", BaseURL: srv.URL}
	if _, err := c.CreateOrder(context.Background(), 2500, "USD", "r", nil); err == nil {
		t.Fatal("missing order id must be an error")
	}
}

func TestPaymentRefAcrossEventShapes(t *testing.T) {
	var payEvt WebhookEnvelope
	if err := json.Unmarshal([]byte(`{"event":"payment.captured","payload":{"payment":{"entity":
		{"id":"pay_1","order_id":"order_1","amount":2500,"currency":"USD","status":"captured"}}}}`), &payEvt); err != nil {
		t.Fatal(err)
	}
	if o, p := payEvt.PaymentRef(); o != "order_1" || p != "pay_1" {
		t.Fatalf("payment event ref = (%q,%q)", o, p)
	}
	// A refund event carries only the payment id; the order is resolved from
	// our own record, which is why this must not fabricate one.
	var refEvt WebhookEnvelope
	if err := json.Unmarshal([]byte(`{"event":"refund.processed","payload":{"refund":{"entity":
		{"id":"rfnd_1","payment_id":"pay_1","amount":2500}}}}`), &refEvt); err != nil {
		t.Fatal(err)
	}
	if o, p := refEvt.PaymentRef(); o != "" || p != "pay_1" {
		t.Fatalf("refund event ref = (%q,%q), want (\"\",\"pay_1\")", o, p)
	}
}
