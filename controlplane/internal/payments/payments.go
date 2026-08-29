// Package payments implements the inbound money path (PAY-1): Razorpay order
// creation, signature verification, and the idempotent state machine that turns
// a payment event into exactly one account credit.
//
// Everything in this file is deliberately pure and DB-free so it can be tested
// without a database — signature verification and the out-of-order event rules
// are the parts where a mistake silently loses or duplicates real money, so
// they are the parts that must be provable.
//
// NOTHING here moves money on its own: credits are written by the caller into
// account_credits, the same single ledger the founder's manual ops/sql/credit.sql
// writes to. There is no parallel money path.
package payments

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Razorpay's two DISTINCT signature schemes. Confusing them is a security bug,
// so they are separate functions with separate key parameters:
//
//  1. Webhook  — HMAC-SHA256(raw request body, WEBHOOK secret), header X-Razorpay-Signature.
//  2. Checkout — HMAC-SHA256("<order_id>|<payment_id>", API KEY secret), returned to the browser.
//
// Sources: https://razorpay.com/docs/webhooks/validate-test/ and
// https://razorpay.com/docs/payments/payment-gateway/web-integration/standard/integration-steps/
const (
	SignatureHeader = "X-Razorpay-Signature"
	// EventIDHeader is used opportunistically for webhook dedup logging. We do
	// NOT depend on it: idempotency is enforced on the payment id in the
	// database, which holds whether or not this header is present.
	EventIDHeader = "X-Razorpay-Event-Id"
)

// VerifyWebhookSignature reports whether body carries a valid Razorpay webhook
// signature for the given webhook secret.
//
// body MUST be the raw bytes exactly as received — Razorpay's documentation is
// explicit that the request body must not be parsed or re-serialised before
// signing, since any re-encoding changes the bytes and invalidates the HMAC.
func VerifyWebhookSignature(body []byte, gotSignature, webhookSecret string) bool {
	if webhookSecret == "" || gotSignature == "" {
		return false // unconfigured or unsigned: never trust it
	}
	mac := hmac.New(sha256.New, []byte(webhookSecret))
	mac.Write(body)
	want := hex.EncodeToString(mac.Sum(nil))
	// Constant time, and case-insensitive on the hex the caller sent.
	return hmac.Equal([]byte(strings.ToLower(strings.TrimSpace(gotSignature))), []byte(want))
}

// VerifyPaymentSignature checks the signature Checkout hands back to the
// browser: HMAC-SHA256(order_id|payment_id) keyed by the API key secret.
//
// orderID must be the order id the SERVER stored, never the razorpay_order_id
// echoed by the client — Razorpay's docs call this out specifically, and using
// the client's value would let a caller present a matched (order, payment,
// signature) triple belonging to somebody else's order.
func VerifyPaymentSignature(orderID, paymentID, gotSignature, keySecret string) bool {
	if keySecret == "" || gotSignature == "" || orderID == "" || paymentID == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(keySecret))
	mac.Write([]byte(orderID + "|" + paymentID))
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(strings.ToLower(strings.TrimSpace(gotSignature))), []byte(want))
}

// ---- payment lifecycle ----

// Payment states. A payment is CREATED when we mint the order, and reaches
// exactly one terminal-ish state from there.
const (
	StatusCreated  = "CREATED"
	StatusPaid     = "PAID"
	StatusFailed   = "FAILED"
	StatusRefunded = "REFUNDED"
)

// Razorpay event types we act on. Anything else is recorded and ignored.
const (
	EventPaymentCaptured = "payment.captured"
	EventPaymentFailed   = "payment.failed"
	EventRefundProcessed = "refund.processed"
	EventRefundCreated   = "refund.created"
)

// Transition is the decision for one incoming webhook event.
type Transition struct {
	// NextStatus is the status to store, or "" to leave the row untouched.
	NextStatus string
	// Credit is the ledger movement to append, in USD: positive credits the
	// customer, negative debits (a refund), zero writes nothing.
	CreditSign int
	// Ignored is true when the event is a duplicate or a stale straggler that
	// must not change anything. This is the normal, expected case — payment
	// webhooks retry, so we see the same event repeatedly.
	Ignored bool
	// Why explains the decision, for the audit trail.
	Why string
}

// Decide is the idempotency and ordering rule for payment webhooks, expressed
// as a pure function of (what we believe, what just arrived).
//
// The hard requirements it encodes:
//   - A redelivered payment.captured must NOT credit twice. Razorpay retries;
//     duplicates are guaranteed, not hypothetical.
//   - A payment.failed arriving AFTER a capture must NOT undo a real payment.
//     Webhooks arrive out of order; money that actually landed stays landed.
//   - A payment.captured arriving after a failure MUST still credit. The
//     customer's money reached us; a stale failure notice does not change that.
//   - A refund debits exactly once and cannot be applied to money never taken.
func Decide(current, event string) Transition {
	switch event {
	case EventPaymentCaptured:
		switch current {
		case StatusPaid:
			return Transition{Ignored: true, Why: "already credited; duplicate delivery"}
		case StatusRefunded:
			return Transition{Ignored: true, Why: "already refunded; late capture ignored"}
		default:
			// CREATED, or FAILED then captured late (out-of-order delivery).
			return Transition{NextStatus: StatusPaid, CreditSign: +1,
				Why: "payment captured; crediting once"}
		}

	case EventPaymentFailed:
		switch current {
		case StatusPaid, StatusRefunded:
			// The decisive case: never let a late failure reverse real money.
			return Transition{Ignored: true, Why: "payment already succeeded; stale failure ignored"}
		case StatusFailed:
			return Transition{Ignored: true, Why: "already failed; duplicate delivery"}
		default:
			return Transition{NextStatus: StatusFailed, Why: "payment failed"}
		}

	case EventRefundProcessed, EventRefundCreated:
		switch current {
		case StatusPaid:
			return Transition{NextStatus: StatusRefunded, CreditSign: -1,
				Why: "refund processed; debiting once"}
		case StatusRefunded:
			return Transition{Ignored: true, Why: "already refunded; duplicate delivery"}
		default:
			// Refund for something we never recorded as paid: do not invent a
			// debit, but do not silently drop it either — the caller records it.
			return Transition{Ignored: true, Why: "refund for a payment not marked paid; needs review"}
		}
	}
	return Transition{Ignored: true, Why: "event type not actioned: " + event}
}

// ---- amounts ----

// Amount conversion moved to controlplane/internal/money with PAY-2. It no
// longer takes an exchange rate: the account is charged in its own billing
// currency, so there is nothing to convert. See money.ToMinorUnits.
