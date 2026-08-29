package payments

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func sign(msg, key string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

// Webhook signature: HMAC-SHA256 over the RAW body, keyed by the webhook secret
// (https://razorpay.com/docs/webhooks/validate-test/). An unauthenticated
// callback must never be able to move money.
func TestVerifyWebhookSignature(t *testing.T) {
	const secret = "wh_secret"
	body := []byte(`{"event":"payment.captured","payload":{"payment":{"entity":{"id":"pay_1"}}}}`)
	good := sign(string(body), secret)

	if !VerifyWebhookSignature(body, good, secret) {
		t.Fatal("valid signature rejected")
	}
	if !VerifyWebhookSignature(body, strings.ToUpper(good), secret) {
		t.Fatal("uppercase hex should still verify")
	}
	if !VerifyWebhookSignature(body, "  "+good+" ", secret) {
		t.Fatal("surrounding whitespace should be tolerated")
	}

	// Every way this must fail.
	for _, c := range []struct {
		name, sig, secret string
		body              []byte
	}{
		{"wrong secret", good, "other_secret", body},
		{"tampered body", good, secret, []byte(`{"event":"payment.captured","payload":{"payment":{"entity":{"id":"pay_EVIL"}}}}`)},
		{"empty signature", "", secret, body},
		{"garbage signature", "not-hex", secret, body},
		{"unconfigured secret", good, "", body},
		{"empty body signed elsewhere", good, secret, []byte{}},
	} {
		if VerifyWebhookSignature(c.body, c.sig, c.secret) {
			t.Errorf("%s: must NOT verify", c.name)
		}
	}

	// A body that merely re-serialises the same JSON differently must fail —
	// this is why the raw bytes have to be kept.
	reserialised := []byte(`{"event": "payment.captured", "payload": {"payment": {"entity": {"id": "pay_1"}}}}`)
	if VerifyWebhookSignature(reserialised, good, secret) {
		t.Fatal("re-serialised body must not verify; the raw bytes are the message")
	}
}

// Checkout signature: HMAC-SHA256("order|payment") keyed by the API key secret —
// a DIFFERENT scheme and a DIFFERENT key from the webhook. Mixing them up is
// the bug this test exists to prevent.
func TestVerifyPaymentSignature(t *testing.T) {
	const keySecret = "key_secret"
	const order, payment = "order_ABC", "pay_XYZ"
	good := sign(order+"|"+payment, keySecret)

	if !VerifyPaymentSignature(order, payment, good, keySecret) {
		t.Fatal("valid payment signature rejected")
	}
	for _, c := range []struct{ name, order, payment, sig, key string }{
		{"swapped order/payment", payment, order, good, keySecret},
		{"different order", "order_OTHER", payment, good, keySecret},
		{"different payment", order, "pay_OTHER", good, keySecret},
		{"wrong key", order, payment, good, "webhook_secret"},
		{"empty signature", order, payment, "", keySecret},
		{"empty order", "", payment, good, keySecret},
		{"empty payment", order, "", good, keySecret},
		{"unconfigured key", order, payment, good, ""},
	} {
		if VerifyPaymentSignature(c.order, c.payment, c.sig, c.key) {
			t.Errorf("%s: must NOT verify", c.name)
		}
	}

	// The two schemes must not be interchangeable: a webhook-style signature
	// over the same data must not satisfy the checkout check.
	if VerifyPaymentSignature(order, payment, sign(order+"|"+payment, "wh_secret"), keySecret) {
		t.Fatal("webhook-keyed signature must not satisfy the checkout scheme")
	}
}

// The money-safety core. Razorpay retries webhooks and delivers them out of
// order, so these rules decide whether real money is duplicated or lost.
func TestDecideIsIdempotentAndOrderSafe(t *testing.T) {
	cases := []struct {
		name       string
		current    string
		event      string
		wantStatus string
		wantSign   int
		wantIgnore bool
	}{
		// The happy path credits exactly once...
		{"capture on a new order credits", StatusCreated, EventPaymentCaptured, StatusPaid, +1, false},
		// ...and a redelivery must not credit again. This is the duplicate-money bug.
		{"redelivered capture does not double-credit", StatusPaid, EventPaymentCaptured, "", 0, true},

		// Out-of-order: a late failure must never reverse money that landed.
		{"late failure cannot undo a capture", StatusPaid, EventPaymentFailed, "", 0, true},
		// ...and a late capture after a failure MUST still credit: the money arrived.
		{"late capture after failure still credits", StatusFailed, EventPaymentCaptured, StatusPaid, +1, false},

		{"failure on a new order", StatusCreated, EventPaymentFailed, StatusFailed, 0, false},
		{"duplicate failure", StatusFailed, EventPaymentFailed, "", 0, true},

		{"refund debits once", StatusPaid, EventRefundProcessed, StatusRefunded, -1, false},
		{"duplicate refund does not double-debit", StatusRefunded, EventRefundProcessed, "", 0, true},
		{"refund.created behaves like refund.processed", StatusPaid, EventRefundCreated, StatusRefunded, -1, false},
		{"refund without a payment is not invented", StatusCreated, EventRefundProcessed, "", 0, true},
		{"capture after refund is ignored", StatusRefunded, EventPaymentCaptured, "", 0, true},
		{"failure after refund is ignored", StatusRefunded, EventPaymentFailed, "", 0, true},

		{"unknown event does nothing", StatusCreated, "payment.authorized", "", 0, true},
		{"empty event does nothing", StatusPaid, "", "", 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Decide(c.current, c.event)
			if got.NextStatus != c.wantStatus || got.CreditSign != c.wantSign || got.Ignored != c.wantIgnore {
				t.Fatalf("Decide(%q,%q) = %+v; want status=%q sign=%d ignored=%v",
					c.current, c.event, got, c.wantStatus, c.wantSign, c.wantIgnore)
			}
			if got.Why == "" {
				t.Error("every decision must carry a reason for the audit trail")
			}
		})
	}
}

// Whatever order and however many times events arrive, a single payment can be
// credited at most once and debited at most once. Replays the full event set in
// many orders and checks the ledger never moves twice in the same direction.
func TestDecideNeverMovesMoneyTwice(t *testing.T) {
	events := []string{EventPaymentCaptured, EventPaymentFailed, EventRefundProcessed}
	// Every ordering of the three events, each delivered twice (retries).
	orders := [][]string{
		{events[0], events[1], events[2]},
		{events[1], events[0], events[2]},
		{events[2], events[1], events[0]},
		{events[0], events[2], events[1]},
		{events[1], events[2], events[0]},
		{events[2], events[0], events[1]},
	}
	for _, ord := range orders {
		doubled := make([]string, 0, len(ord)*2)
		for _, e := range ord {
			doubled = append(doubled, e, e) // immediate retry of each
		}
		state := StatusCreated
		credits, debits := 0, 0
		for _, e := range doubled {
			tr := Decide(state, e)
			switch tr.CreditSign {
			case +1:
				credits++
			case -1:
				debits++
			}
			if tr.NextStatus != "" {
				state = tr.NextStatus
			}
		}
		if credits > 1 {
			t.Fatalf("order %v credited %d times — duplicate money", ord, credits)
		}
		if debits > 1 {
			t.Fatalf("order %v debited %d times — duplicate refund", ord, debits)
		}
		if debits > credits {
			t.Fatalf("order %v refunded money that was never credited (credits=%d debits=%d)", ord, credits, debits)
		}
	}
}
