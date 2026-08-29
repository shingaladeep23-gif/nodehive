// Inbound payments (PAY-1, Razorpay). Customers buy credit; the credit lands in
// account_credits, the same single ledger the founder's manual ops/sql/credit.sql
// writes to. Payouts are NOT touched here — that is a separate rail with a
// provider the founder has not chosen.
package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/money"
	"nodehive/controlplane/internal/payments"
	"nodehive/controlplane/internal/store"
)

// topupRateLimitPerMin bounds top-up ATTEMPTS per ACCOUNT per minute (AUDIT-5
// FIX-8). Deliberately account-keyed, not IP-keyed: the existing httpx.go
// limiters (the /v1/auth/ one and the enrollment-edge ones at server.go:186-191)
// are per-IP, which is right for pre-authenticated endpoints where there is no
// account to key on yet — but topup sits behind requireCustomer, so an account
// id is available, and shared-NAT households/offices/mobile-carrier NAT are
// extremely common in India (this project's primary market). A per-IP cap here
// would refuse legitimate paying customers sharing an egress IP while an
// attacker just rotates IPs — a customer-facing failure that buys no security.
//
// Sized generously on purpose: post-FIX-7 (credit is derived from what
// Razorpay actually charged, not a steerable client float) this is abuse-surface
// hygiene, not a money leak, so a false 429 on a real payment attempt is far
// costlier to the business than tolerating a few extra legitimate retries.
const topupRateLimitPerMin = 10

// POST /v1/billing/topup {"amount_usd": 50} — mint a Razorpay order.
//
// Returns what a checkout needs (order id, amount in minor units, currency, the
// PUBLIC key id) and nothing secret. The credit is NOT granted here: it is
// granted when the signed webhook confirms capture. A client that lies about
// having paid gets nothing, because the client is never the authority.
func (s *Server) handleCreateTopUp(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	// Per-account, ahead of every other check: an account hammering this
	// endpoint is throttled regardless of why its earlier attempts failed.
	if !s.topupLimits.Allow(p.AccountID, time.Now()) {
		httpx.WriteErr(w, http.StatusTooManyRequests, httpx.CodeRateLimited, "too many top-up attempts; try again shortly")
		return
	}
	if !p.EmailVerified {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeEmailUnverified, "verify your email address first")
		return
	}
	if !s.pay.Configured() {
		// Expected in every environment today: the India entity is not
		// registered, so no Razorpay account exists. Say so plainly.
		httpx.WriteErr(w, http.StatusServiceUnavailable, httpx.CodePaymentsUnavailable,
			"card payments are not enabled yet; contact hello@nodehive.io to add credit")
		return
	}
	var req struct {
		// Amount is denominated in the ACCOUNT'S billing currency. amount_usd is
		// still accepted from older clients and means the same field; the name
		// is historical (PAY-2 made currency per-account).
		Amount    float64 `json:"amount"`
		AmountUSD float64 `json:"amount_usd"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "amount required")
		return
	}
	amount := req.Amount
	if amount == 0 {
		amount = req.AmountUSD
	}

	ctx := r.Context()
	// PAY-2: charge in the account's own currency. There is no conversion here
	// at all — the customer is priced, charged, and credited in one currency,
	// which is the whole point of the founder's ruling and removes FX drift as
	// a concept rather than managing it.
	var currency string
	if err := s.st.Pool.QueryRow(ctx, `SELECT billing_currency FROM accounts WHERE id=$1`, p.AccountID).Scan(&currency); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	minor, err := money.ToMinorUnits(amount, currency)
	if err != nil {
		if errors.Is(err, money.ErrAmountRange) {
			httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, err.Error())
			return
		}
		log.Printf("topup: %s: %v", p.AccountID, err)
		httpx.WriteErr(w, http.StatusServiceUnavailable, httpx.CodePaymentsUnavailable,
			"card payments are misconfigured; contact hello@nodehive.io")
		return
	}

	id := auth.NewUUIDv7()
	order, err := s.pay.CreateOrder(ctx, minor, currency, id, map[string]string{
		"account_id": p.AccountID, "payment_id": id,
	})
	if err != nil {
		log.Printf("topup: create order for account %s: %v", p.AccountID, err)
		httpx.WriteErr(w, http.StatusBadGateway, httpx.CodePaymentsUnavailable,
			"could not start the payment; nothing has been charged")
		return
	}
	if _, err := s.st.Pool.Exec(ctx, `INSERT INTO payments
		(id, account_id, order_id, amount_usd, amount_minor, currency, status)
		VALUES ($1,$2,$3,$4,$5,$6,'CREATED')`,
		id, p.AccountID, order.ID, amount, minor, currency); err != nil {
		// The order exists at Razorpay but we failed to record it. Log loudly
		// with the order id: if the customer pays anyway, the webhook will
		// arrive for an order we have no row for, and this line is how it gets
		// reconciled.
		log.Printf("topup: ORPHANED ORDER %s for account %s (row insert failed): %v", order.ID, p.AccountID, err)
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	_ = store.InsertEvent(ctx, s.st.Pool, "customer", p.AccountID, "payment", id, "payment.initiated",
		map[string]any{"amount": amount, "currency": currency, "order_id": order.ID})

	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"payment_id": id, "order_id": order.ID,
		"amount": amount, "amount_minor": minor, "currency": currency,
		"key_id": s.pay.KeyID, // publishable, safe to hand the browser
	})
}

// POST /webhooks/razorpay — the only place a credit is granted.
//
// Unauthenticated by necessity (Razorpay calls it), so the signature IS the
// authentication: the raw body is HMAC-verified before it is parsed at all. An
// unsigned or mis-signed callback is refused without touching the database.
func (s *Server) handleRazorpayWebhook(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "unreadable body")
		return
	}
	// Verify against the RAW bytes, before any parsing — re-serialising the
	// JSON would change the message and break the HMAC.
	if !payments.VerifyWebhookSignature(raw, r.Header.Get(payments.SignatureHeader), s.pay.WebhookSecret) {
		log.Printf("razorpay webhook: SIGNATURE REJECTED from %s", httpx.ClientIP(r))
		httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "invalid signature")
		return
	}
	var env payments.WebhookEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid JSON body")
		return
	}
	orderID, paymentID := env.PaymentRef()
	if paymentID == "" {
		// Nothing actionable, but it was correctly signed — record and ack, so
		// Razorpay stops retrying something we will never act on.
		s.recordWebhook(r, raw, env.Event, orderID, "", "no payment reference")
		httpx.WriteJSON(w, http.StatusOK, map[string]bool{"received": true})
		return
	}

	outcome := s.applyPaymentEvent(r, env, orderID, paymentID)
	s.recordWebhook(r, raw, env.Event, orderID, paymentID, outcome)

	// Always 200 once the signature is valid: a non-2xx makes Razorpay retry,
	// and retrying a decision we already made deliberately (a duplicate, a
	// stale failure) is pure noise. Real problems surface in
	// payments_needing_attention, not by hammering the endpoint.
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"received": true, "outcome": outcome})
}

// applyPaymentEvent runs the idempotent transition in one transaction and
// returns a human-readable outcome for the audit row.
func (s *Server) applyPaymentEvent(r *http.Request, env payments.WebhookEnvelope, orderID, paymentID string) string {
	ctx := r.Context()
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		return "internal error: " + err.Error()
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Lock the payment row. Resolve by our own order id where we have one, else
	// by the payment id (refund events carry only the latter).
	var (
		id, accountID, status, currency string
		amountMinor                     int64
		creditID                        *string
		storedPaymentID                 *string
	)
	q := `SELECT id::text, account_id::text, status, amount_minor, currency, credit_id::text, payment_id
	      FROM payments WHERE order_id=$1 FOR UPDATE`
	arg := orderID
	if orderID == "" {
		q = `SELECT id::text, account_id::text, status, amount_minor, currency, credit_id::text, payment_id
		     FROM payments WHERE payment_id=$1 FOR UPDATE`
		arg = paymentID
	}
	err = tx.QueryRow(ctx, q, arg).Scan(&id, &accountID, &status, &amountMinor, &currency, &creditID, &storedPaymentID)
	if errors.Is(err, pgx.ErrNoRows) {
		// A signed event for an order we have no record of — the orphaned-order
		// case from handleCreateTopUp. Never invent an account to credit.
		log.Printf("razorpay webhook: UNKNOWN ORDER order=%s payment=%s event=%s — needs manual reconciliation",
			orderID, paymentID, env.Event)
		return "unknown order; not credited"
	}
	if err != nil {
		return "internal error: " + err.Error()
	}

	// A different payment id already bound to this order means two payments hit
	// one order. Refuse rather than overwrite; the UNIQUE constraint would
	// reject it anyway, and a silent overwrite loses a real payment.
	if storedPaymentID != nil && *storedPaymentID != paymentID {
		log.Printf("razorpay webhook: order %s already bound to payment %s, refusing %s",
			orderID, *storedPaymentID, paymentID)
		return "order already bound to a different payment; needs review"
	}

	tr := payments.Decide(status, env.Event)
	if tr.Ignored {
		return tr.Why
	}

	if tr.CreditSign != 0 {
		// The credit row IS the money. Same table, same shape as the manual
		// founder SQL — one ledger, not two.
		//
		// Derived from amount_minor, NOT the stored amount_usd: amount_usd is
		// the client's raw pre-charge float, and amount_minor is what Razorpay
		// actually processed. Crediting the raw float let a client pick a
		// fractional top-up (e.g. 19.994) that rounds to a different charge
		// (19.99) than what gets credited, steering up to half a cent per
		// transaction in whichever direction favors them (AUDIT-5).
		amount, err := money.FromMinorUnits(amountMinor, currency)
		if err != nil {
			return "internal error deriving credit amount: " + err.Error()
		}
		delta := amount * float64(tr.CreditSign)
		reason := "razorpay top-up " + paymentID
		if tr.CreditSign < 0 {
			reason = "razorpay refund " + paymentID
		}
		newCreditID := auth.NewUUIDv7()
		if _, err := tx.Exec(ctx, `INSERT INTO account_credits (id, account_id, amount_usd, reason, currency)
			VALUES ($1,$2,$3,$4,$5)`, newCreditID, accountID, delta, reason, currency); err != nil {
			return "internal error writing credit: " + err.Error()
		}
		if _, err := tx.Exec(ctx, `UPDATE payments SET status=$2, payment_id=$3, credit_id=$4,
			failure_reason=NULL, updated_at=now() WHERE id=$1`,
			id, tr.NextStatus, paymentID, newCreditID); err != nil {
			return "internal error updating payment: " + err.Error()
		}
		evt := "payment.succeeded"
		if tr.CreditSign < 0 {
			evt = "payment.refunded"
		}
		if err := store.InsertEvent(ctx, tx, "system", accountID, "payment", id, evt,
			map[string]any{"amount": delta, "currency": currency, "razorpay_payment_id": paymentID}); err != nil {
			return "internal error writing event: " + err.Error()
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE payments SET status=$2, payment_id=$3,
			failure_reason=NULLIF($4,''), updated_at=now() WHERE id=$1`,
			id, tr.NextStatus, paymentID, env.Payload.Payment.Entity.ErrorDescription); err != nil {
			return "internal error updating payment: " + err.Error()
		}
		_ = store.InsertEvent(ctx, tx, "system", accountID, "payment", id, "payment.failed",
			map[string]any{"razorpay_payment_id": paymentID, "reason": env.Payload.Payment.Entity.ErrorDescription})
	}
	if err := tx.Commit(ctx); err != nil {
		return "internal error committing: " + err.Error()
	}
	return tr.Why
}

// recordWebhook stores every signature-valid delivery. Best-effort and outside
// the money transaction: an audit-row failure must never roll back a credit.
func (s *Server) recordWebhook(r *http.Request, raw []byte, event, orderID, paymentID, outcome string) {
	key := r.Header.Get(payments.EventIDHeader)
	if key == "" {
		// No provider event id: hash the body so an exact redelivery still
		// collides on the UNIQUE constraint.
		sum := sha256.Sum256(raw)
		key = "sha256:" + hex.EncodeToString(sum[:])
	}
	_, _ = s.st.Pool.Exec(r.Context(), `INSERT INTO payment_webhook_events
		(id, event_key, event_type, order_id, payment_id, outcome)
		VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),$6) ON CONFLICT (event_key) DO NOTHING`,
		auth.NewUUIDv7(), key, event, orderID, paymentID, outcome)
}

// paymentRows is the customer-facing payment history, folded into GET /v1/billing
// so the money view stays one surface rather than two.
func (s *Server) paymentRows(r *http.Request, accountID string) []map[string]any {
	rows, err := s.st.Pool.Query(r.Context(), `SELECT id::text, amount_usd::float8, currency, status,
		failure_reason, created_at FROM payments WHERE account_id=$1 ORDER BY created_at DESC LIMIT 26`, accountID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, currency, status string
		var amount float64
		var failure *string
		var created time.Time
		if err := rows.Scan(&id, &amount, &currency, &status, &failure, &created); err != nil {
			return out
		}
		out = append(out, map[string]any{
			"id": id, "amount_usd": amount, "currency": currency,
			"status": status, "failure_reason": failure, "created_at": created,
		})
	}
	return out
}
