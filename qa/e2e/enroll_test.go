package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// sha256hex mirrors auth.HashToken (sha256 -> hex); the e2e package cannot import
// the control plane's internal/auth, and only the hash form matters here.
func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// adminWithHost brings up a verified admin account + one ENROLLING host with a
// live enrollment token, WITHOUT starting an agent (so the token is not yet
// burned and register calls are under test control).
func adminWithHost(t *testing.T) (e *env, hostID, enrollToken string) {
	t.Helper()
	e = startEnv(t)
	var acc struct {
		ID string `json:"id"`
	}
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "enroll@e2e.test", "password": "a-very-long-password"}, &acc, ""); s != 201 {
		t.Fatalf("signup: %d", s)
	}
	link := e.mail.LastLink()
	if link == "" {
		t.Fatal("no verification mail")
	}
	e.do("GET", link[strings.Index(link, "/v1/"):], nil, nil, "")
	e.sql(`UPDATE accounts SET is_admin=true WHERE id=$1`, acc.ID)
	var hr struct {
		HostID          string `json:"host_id"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	if s := e.do("POST", "/v1/admin/hosts", map[string]any{
		"name": "host-1", "instance_type": "rtx4090.1x", "port_block_start": 20000, "disk_budget_gb": 2000,
	}, &hr, ""); s != 201 {
		t.Fatalf("create host: %d", s)
	}
	return e, hr.HostID, hr.EnrollmentToken
}

func register(e *env, token, wgPubkey string, out any) int {
	return e.do("POST", "/agent/register",
		map[string]any{"enrollment_token": token, "wg_pubkey": wgPubkey, "agent_version": "ws4-test"}, out, "")
}

// WS-4: a 72h-expired enrollment token is rejected at register (TTL enforced,
// not just stored). Exercises the time.Now().After(expires) branch.
func TestEnrollExpiredToken401(t *testing.T) {
	e, hostID, tok := adminWithHost(t)
	e.sql(`UPDATE hosts SET enrollment_token_expires_at = now() - interval '1 hour' WHERE id=$1`, hostID)
	if s := register(e, tok, "wgkey", nil); s != 401 {
		t.Fatalf("expired enrollment token must 401, got %d", s)
	}
}

// WS-4: register succeeds once -> DRAINING, single-use burn, R-21 wg_pubkey echo,
// and the response contract (agent_token prefix + heartbeat interval).
func TestEnrollRegisterSuccessContract(t *testing.T) {
	e, hostID, tok := adminWithHost(t)
	var resp struct {
		AgentToken      string `json:"agent_token"`
		HeartbeatInterS int    `json:"heartbeat_interval_s"`
	}
	if s := register(e, tok, "wgkey-ABC123", &resp); s != 200 {
		t.Fatalf("register: %d", s)
	}
	if !strings.HasPrefix(resp.AgentToken, "nh_host_") {
		t.Fatalf("agent_token prefix: %q", resp.AgentToken)
	}
	if resp.HeartbeatInterS != 15 {
		t.Fatalf("heartbeat_interval_s: %d", resp.HeartbeatInterS)
	}
	// R-21: the host.registered event echoes the agent's wg_pubkey for founder compare.
	var payload string
	_ = e.st.Pool.QueryRow(context.Background(), `SELECT payload::text FROM events WHERE event_type='host.registered' AND entity_id=$1`, hostID).Scan(&payload)
	if !strings.Contains(payload, "wgkey-ABC123") {
		t.Fatalf("host.registered must echo wg_pubkey (R-21): %s", payload)
	}
	// Single-use burn: the same token now resolves to no live ENROLLING row -> 401.
	if s := register(e, tok, "wgkey", nil); s != 401 {
		t.Fatalf("burned token must 401 on reuse, got %d", s)
	}
}

// WS-4: a token presented against an already-registered host -> 409 (the
// defensive re-enroll guard; re-enroll is manual per the runbook).
func TestEnrollAlreadyRegistered409(t *testing.T) {
	e, hostID, tok := adminWithHost(t)
	if s := register(e, tok, "wgkey", nil); s != 200 {
		t.Fatalf("first register: %d", s)
	}
	// Re-arm a fresh enrollment token on the already-registered host (agent_token
	// still set). Presenting it must hit the already_registered guard.
	newTok := "nh_enroll_REENROLL_GUARD_TEST_TOKEN_0000" // underscores keep the CI secret grep quiet
	e.sql(`UPDATE hosts SET enrollment_token_hash=$2, enrollment_token_expires_at=now()+interval '72 hours' WHERE id=$1`,
		hostID, sha256hex(newTok))
	if s := register(e, newTok, "wgkey", nil); s != 409 {
		t.Fatalf("re-presented token on a registered host must 409, got %d", s)
	}
}

// WS-4: the unauthenticated /agent/register edge is rate-limited (enroll-spray).
func TestEnrollRegisterRateLimited(t *testing.T) {
	e, _, _ := adminWithHost(t)
	got429 := false
	for i := 0; i < 25; i++ {
		if register(e, "nh_enroll_bogus", "wgkey", nil) == 429 {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("/agent/register never returned 429 under spray")
	}
}
