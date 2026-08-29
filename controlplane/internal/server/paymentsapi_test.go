package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"testing"

	"nodehive/controlplane/internal/mailer"
	"nodehive/controlplane/internal/money"
	"nodehive/controlplane/internal/payments"
	"nodehive/controlplane/internal/store"
)

// noopNudger satisfies the Nudger seam for a webhook-only test that never
// touches the scheduler.
type noopNudger struct{}

func (noopNudger) Nudge(string, string) {}
func (noopNudger) DataVolumeGB() int    { return 0 }

func signedWebhook(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// AUDIT-5 / FIX-7: a captured payment must credit account_credits with the
// amount Razorpay ACTUALLY CHARGED — derived from amount_minor — never the
// client's raw pre-charge float. A client choosing a fractional top-up (e.g.
// 19.994) can otherwise steer the credited amount up to half a cent away from
// what they were actually charged (19.99), in whichever direction favors
// them, and there is no per-account limit stopping it from being scripted.
func TestWebhookCreditsChargedAmountNotRawFloat(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping payments DB test")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Pool.Close() })
	if _, err := st.Pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, "../../../migrations"); err != nil {
		t.Fatal(err)
	}

	const acct = "00000000-0000-7000-8000-0000000000f1"
	if _, err := st.Pool.Exec(ctx,
		`INSERT INTO accounts (id, email, password_hash, billing_currency) VALUES ($1,'topup@e2e.test','x','USD')`, acct); err != nil {
		t.Fatal(err)
	}

	// The client's raw pre-charge float. Razorpay only ever sees minor units,
	// so what actually gets charged is money.ToMinorUnits(rawClientAmount) —
	// which rounds the fractional cent away to 19.99. The two deliberately
	// differ so the test can tell which one got credited.
	const rawClientAmount = 19.994
	minor, err := money.ToMinorUnits(rawClientAmount, "USD")
	if err != nil {
		t.Fatalf("ToMinorUnits: %v", err)
	}
	wantCredited, err := money.FromMinorUnits(minor, "USD")
	if err != nil {
		t.Fatalf("FromMinorUnits: %v", err)
	}
	if wantCredited == rawClientAmount {
		t.Fatalf("test doesn't exercise the bug: raw %.4f already equals charged %.4f, pick a different amount", rawClientAmount, wantCredited)
	}

	const orderID, paymentID = "order_fix7_1", "pay_fix7_1"
	if _, err := st.Pool.Exec(ctx, `INSERT INTO payments (id, account_id, order_id, amount_usd, amount_minor, currency, status)
		VALUES (gen_random_uuid(),$1,$2,$3,$4,'USD','CREATED')`, acct, orderID, rawClientAmount, minor); err != nil {
		t.Fatal(err)
	}

	const webhookSecret = "fix7-test-secret"
	srv := New(Config{Payments: payments.Client{WebhookSecret: webhookSecret, Currency: "USD"}}, st, &mailer.Capture{}, noopNudger{})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	body := []byte(fmt.Sprintf(`{"event":"payment.captured","payload":{"payment":{"entity":{"id":%q,"order_id":%q,"amount":%d,"currency":"USD"}}}}`,
		paymentID, orderID, minor))
	req, err := http.NewRequest("POST", ts.URL+"/webhooks/razorpay", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Razorpay-Signature", signedWebhook(webhookSecret, body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 {
		t.Fatalf("webhook: %d, body=%v", resp.StatusCode, out)
	}
	if out["outcome"] != "payment captured; crediting once" {
		t.Fatalf("unexpected outcome: %v", out["outcome"])
	}

	var credited float64
	if err := st.Pool.QueryRow(ctx, `SELECT amount_usd::float8 FROM account_credits WHERE account_id=$1`, acct).Scan(&credited); err != nil {
		t.Fatalf("credit row: %v", err)
	}
	if credited < wantCredited-0.0001 || credited > wantCredited+0.0001 {
		t.Fatalf("credited %.4f, want the CHARGED amount %.4f (derived from amount_minor=%d) — not the raw client float %.4f",
			credited, wantCredited, minor, rawClientAmount)
	}
}

// signupSession signs a fresh account up against ts and returns an
// http.Client whose jar holds that account's session cookie — signup grants
// one directly (authapi.go:85), so no separate login step is needed.
func signupSession(t *testing.T, ts *httptest.Server, email string) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	cli := &http.Client{Jar: jar}
	body, _ := json.Marshal(map[string]string{"email": email, "password": "a-very-long-password"})
	req, err := http.NewRequest("POST", ts.URL+"/v1/auth/signup", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := cli.Do(req)
	if err != nil {
		t.Fatalf("signup %s: %v", email, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("signup %s: %d", email, resp.StatusCode)
	}
	return cli
}

func topUp(t *testing.T, cli *http.Client, ts *httptest.Server) int {
	t.Helper()
	body, _ := json.Marshal(map[string]float64{"amount_usd": 50})
	req, err := http.NewRequest("POST", ts.URL+"/v1/billing/topup", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

// AUDIT-5 FIX-8: the top-up rate limit must be keyed on the ACCOUNT, not the
// caller's IP. Every request in this test comes from the same test process —
// the same underlying source IP — so this is exactly the shared-egress-IP
// shape (a household, an office, a mobile carrier NAT) the card warned about.
// If the limiter were accidentally IP-keyed (e.g. by copying server.go's
// existing per-IP Middleware pattern), account B would be refused here too;
// that is the bug this test exists to catch.
func TestTopUpRateLimitIsPerAccountNotPerIP(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping payments DB test")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Pool.Close() })
	if _, err := st.Pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, "../../../migrations"); err != nil {
		t.Fatal(err)
	}

	// Payments intentionally unconfigured (matches every real environment
	// today) — the rate limit is checked BEFORE that, so unlimited requests
	// still surface as 503, not 429, once under the cap.
	srv := New(Config{}, st, &mailer.Capture{}, noopNudger{})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	cliA := signupSession(t, ts, "topuprate-a@e2e.test")
	cliB := signupSession(t, ts, "topuprate-b@e2e.test")

	// Drive account A one request past its per-minute budget.
	var lastA int
	for i := 0; i < topupRateLimitPerMin+1; i++ {
		lastA = topUp(t, cliA, ts)
	}
	if lastA != http.StatusTooManyRequests {
		t.Fatalf("account A should be rate-limited after %d requests, got %d", topupRateLimitPerMin+1, lastA)
	}

	// Account B, same process (same source IP as A), must be unaffected — it
	// is still under ITS OWN budget, so whatever it gets is NOT the rate
	// limiter. (It will actually be 403 email-unverified, since that check
	// runs after the rate limit and this test never verifies either account's
	// email — that ordering is incidental to this test; the only thing that
	// matters here is that it is not 429.)
	sB := topUp(t, cliB, ts)
	if sB == http.StatusTooManyRequests {
		t.Fatal("account B was rate-limited by account A's usage — the limiter is keyed on IP, not account")
	}
}
