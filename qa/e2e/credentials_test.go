// AUDIT-1 FIX-2 regressions: password change + sign-out-everywhere, the two
// credential remedies that did not exist. Before these, a customer whose
// session cookie was stolen had no recourse at all — sessions slide 30 days on
// every use, so the thief kept access indefinitely and deleting the account was
// the only escape.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"testing"
	"time"
)

// secondSession returns an independent client holding its own login for the
// same account — standing in for "the attacker's browser" (or the user's other
// laptop). The env's own jar keeps the first session, so the two are
// distinguishable and a bulk revoke can be observed from the outside.
func secondSession(t *testing.T, e *env, email, password string) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 40 * time.Second}
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	req, err := http.NewRequest("POST", e.ts.URL+"/v1/auth/login", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("second login: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("second login: %d", resp.StatusCode)
	}
	return c
}

// stillAuthenticated probes GET /v1/me with the given client. /v1/me answers
// 200 {"authenticated":false} for an anonymous caller, so this reads the flag
// rather than the status code.
func stillAuthenticated(t *testing.T, e *env, c *http.Client) bool {
	t.Helper()
	resp, err := c.Get(e.ts.URL + "/v1/me")
	if err != nil {
		t.Fatalf("probe /v1/me: %v", err)
	}
	defer resp.Body.Close()
	var me struct {
		Authenticated bool `json:"authenticated"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&me); err != nil {
		t.Fatalf("decode /v1/me: %v", err)
	}
	return me.Authenticated
}

// POST /v1/account/password: requires the current password, enforces the
// strength floor, is session-only, and evicts every OTHER session.
func TestPasswordChangeEvictsOtherSessions(t *testing.T) {
	e := startEnv(t)
	const email, pw = "owner@e2e.test", "a-very-long-password"

	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": email, "password": pw}, nil, ""); s != 201 {
		t.Fatal("signup")
	}
	e.verifyLastEmail()

	// The "thief" logs in with the same credentials and holds a live session.
	thief := secondSession(t, e, email, pw)
	if !stillAuthenticated(t, e, thief) {
		t.Fatal("second session should start authenticated")
	}

	// Wrong current password is refused (a hijacked session must not be able to
	// lock the real owner out).
	if s := e.do("POST", "/v1/account/password",
		map[string]string{"current_password": "not-the-password", "new_password": "another-long-password"}, nil, ""); s != 401 {
		t.Fatalf("wrong current password must be 401, got %d", s)
	}
	// The strength floor still applies to the new password.
	if s := e.do("POST", "/v1/account/password",
		map[string]string{"current_password": pw, "new_password": "short"}, nil, ""); s != 422 {
		t.Fatalf("weak new password must be 422, got %d", s)
	}

	var out struct {
		OtherSessionsRevoked int `json:"other_sessions_revoked"`
	}
	if s := e.do("POST", "/v1/account/password",
		map[string]string{"current_password": pw, "new_password": "a-brand-new-long-password"}, &out, ""); s != 200 {
		t.Fatalf("password change: %d", s)
	}
	if out.OtherSessionsRevoked < 1 {
		t.Fatalf("expected the thief's session to be revoked, got %d", out.OtherSessionsRevoked)
	}

	// The whole point: the thief is out, server-side.
	if stillAuthenticated(t, e, thief) {
		t.Fatal("stolen session survived the password change")
	}
	// The caller keeps their own session.
	if !stillAuthenticated(t, e, e.cli) {
		t.Fatal("the session that changed the password was signed out")
	}
	// The new password works and the old one does not.
	if s := e.do("POST", "/v1/auth/login", map[string]string{"email": email, "password": pw}, nil, ""); s != 401 {
		t.Fatalf("old password must be rejected, got %d", s)
	}
	if s := e.do("POST", "/v1/auth/login", map[string]string{"email": email, "password": "a-brand-new-long-password"}, nil, ""); s != 200 {
		t.Fatalf("new password must work, got %d", s)
	}
}

// DELETE /v1/account/sessions: the "someone is in my account" button. No
// password required, kills every other session, keeps the caller's.
func TestSignOutEverywhere(t *testing.T) {
	e := startEnv(t)
	const email, pw = "owner@e2e.test", "a-very-long-password"

	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": email, "password": pw}, nil, ""); s != 201 {
		t.Fatal("signup")
	}
	e.verifyLastEmail()
	thief := secondSession(t, e, email, pw)

	var out struct {
		SessionsRevoked    int `json:"sessions_revoked"`
		APIKeysStillActive int `json:"api_keys_still_active"`
	}
	if s := e.do("DELETE", "/v1/account/sessions", nil, &out, ""); s != 200 {
		t.Fatalf("sign out everywhere: %d", s)
	}
	if out.SessionsRevoked < 1 {
		t.Fatalf("expected at least the thief's session revoked, got %d", out.SessionsRevoked)
	}
	if stillAuthenticated(t, e, thief) {
		t.Fatal("other session survived sign-out-everywhere")
	}
	if !stillAuthenticated(t, e, e.cli) {
		t.Fatal("caller signed themselves out")
	}
}

// Both credential endpoints are session-only, per the rule established in
// FIX-1: a leaked API key must not be able to change the password or sign the
// real owner out.
func TestCredentialEndpointsRejectAPIKeys(t *testing.T) {
	e := startEnv(t)
	const email, pw = "owner@e2e.test", "a-very-long-password"

	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": email, "password": pw}, nil, ""); s != 201 {
		t.Fatal("signup")
	}
	e.verifyLastEmail()
	var key struct {
		Token string `json:"token"`
	}
	if s := e.do("POST", "/v1/api-keys", map[string]string{"name": "cli"}, &key, ""); s != 201 {
		t.Fatal("create api key")
	}

	// doBearerOnly, not do: signup above already left a session cookie in
	// e.cli's jar, and resolvePrincipal authenticates the cookie before ever
	// reading the Authorization header (server.go:233) — a jarred call would
	// pass as the session, not the key, and prove nothing about API keys
	// (FIX-6).
	if s := e.doBearerOnly("POST", "/v1/account/password",
		map[string]string{"current_password": pw, "new_password": "a-brand-new-long-password"}, nil, key.Token); s != 403 {
		t.Fatalf("password change via API key must be 403, got %d", s)
	}
	if s := e.doBearerOnly("DELETE", "/v1/account/sessions", nil, nil, key.Token); s != 403 {
		t.Fatalf("sign-out-everywhere via API key must be 403, got %d", s)
	}
}

// AUDIT-1 finding 10: gateway tokens were write-once with no revoke path, so a
// compromised gateway VPS kept reading the fleet's WG topology and every
// renter's SSH port forever. Now at parity with host token revoke.
func TestGatewayTokenRevoke(t *testing.T) {
	e := startEnv(t)
	ctx := context.Background()

	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "boss@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup")
	}
	e.verifyLastEmail()
	e.sql(`UPDATE accounts SET is_admin=true, role='admin' WHERE email='boss@e2e.test'`)
	if s := e.do("POST", "/v1/auth/login", map[string]string{"email": "boss@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 200 {
		t.Fatal("login")
	}

	var gw struct {
		GatewayID       string `json:"gateway_id"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	if s := e.do("POST", "/v1/admin/gateways", map[string]string{"name": "gw-1", "region": "ap-south-1"}, &gw, ""); s != 201 {
		t.Fatalf("create gateway: %d", s)
	}
	var reg struct {
		GWToken string `json:"gw_token"`
	}
	if s := e.do("POST", "/gateway/register",
		map[string]string{"enrollment_token": gw.EnrollmentToken, "wg_pubkey": "test-pubkey"}, &reg, ""); s != 200 {
		t.Fatalf("gateway register: %d", s)
	}
	// The token works.
	if s := e.do("GET", "/gateway/peers", nil, nil, reg.GWToken); s != 200 {
		t.Fatalf("gateway peers before revoke: %d", s)
	}
	// Revoke it.
	if s := e.do("POST", "/v1/admin/gateways/"+gw.GatewayID+"/revoke-token", nil, nil, ""); s != 200 {
		t.Fatalf("revoke: %d", s)
	}
	// It no longer does.
	if s := e.do("GET", "/gateway/peers", nil, nil, reg.GWToken); s != 401 {
		t.Fatalf("revoked gateway token must 401, got %d", s)
	}
	// Revoking twice is a 404, not a silent success.
	if s := e.do("POST", "/v1/admin/gateways/"+gw.GatewayID+"/revoke-token", nil, nil, ""); s != 404 {
		t.Fatalf("second revoke must be 404, got %d", s)
	}
	var hash *string
	if err := e.st.Pool.QueryRow(ctx, `SELECT gw_token_hash FROM gateways WHERE id=$1`, gw.GatewayID).Scan(&hash); err != nil {
		t.Fatalf("gateway lookup: %v", err)
	}
	if hash != nil {
		t.Fatal("gw_token_hash should be NULL after revoke")
	}
}
