// AUDIT-1 finding 4, founder ruling option B: the approved_agents allowlist
// fails closed. Companion to the DB-free proofs in
// controlplane/internal/domain/attestation_test.go — the verdict logic is
// proven there; this covers the wiring (strict SQL, reason persisted, and the
// admin approval path actually clearing a refusal).
package e2e

import (
	"context"
	"testing"
)

const testSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// attestHost reuses enroll_test.go's adminWithHost (verified admin + one
// ENROLLING host, no agent started) and completes /agent/register itself, so the
// test holds the agent token the mock agent would otherwise keep to itself.
func attestHost(t *testing.T) (e *env, hostID, agentToken string) {
	t.Helper()
	e, hostID, enrollToken := adminWithHost(t)
	var reg struct {
		AgentToken string `json:"agent_token"`
	}
	if s := e.do("POST", "/agent/register", map[string]any{
		"enrollment_token": enrollToken, "wg_pubkey": "pk", "agent_version": "v-test",
	}, &reg, ""); s != 200 {
		t.Fatalf("register: %d", s)
	}
	return e, hostID, reg.AgentToken
}

// postAttestation sends one heartbeat carrying an attestation report.
func postAttestation(t *testing.T, e *env, token, sha string, nftBase, nftTenants bool) {
	t.Helper()
	body := map[string]any{
		"agent_version": "v-test", "wg_handshake_age_s": 1,
		"disk_free_gb": 500.0, "disk_total_gb": 1000.0,
		"attestation": map[string]any{
			"agent_sha256": sha, "nft_base": nftBase, "nft_tenants": nftTenants,
		},
	}
	if s := e.do("POST", "/agent/heartbeat", body, nil, token); s != 200 {
		t.Fatalf("heartbeat: %d", s)
	}
}

func attestationOf(t *testing.T, e *env, hostID string) (*bool, *string) {
	t.Helper()
	var ok *bool
	var reason *string
	if err := e.st.Pool.QueryRow(context.Background(),
		`SELECT attested_ok, attestation_reason FROM hosts WHERE id=$1`, hostID).Scan(&ok, &reason); err != nil {
		t.Fatalf("attestation lookup: %v", err)
	}
	return ok, reason
}

// The whole bootstrap path: an unapproved build is refused, is discoverable by
// hash, and clears the moment an admin approves it.
func TestAttestationFailsClosedAndApprovalClearsIt(t *testing.T) {
	e, hostID, token := attestHost(t)

	// The allowlist is empty on a fresh schema. A host reporting a perfect
	// self-assessment must STILL be refused — that is the entire fix.
	postAttestation(t, e, token, testSHA, true, true)
	ok, reason := attestationOf(t, e, hostID)
	if ok == nil || *ok {
		t.Fatalf("unapproved build must NOT be attested, got ok=%v", ok)
	}
	if reason == nil || *reason != "agent_build_not_approved" {
		t.Fatalf("reason must name the unapproved build, got %v", reason)
	}

	// It must be discoverable by hash, or there is no way in at all.
	var list struct {
		Pending []struct {
			SHA256           string `json:"sha256"`
			CurrentlyRefused bool   `json:"currently_refused"`
		} `json:"pending_approval"`
	}
	if s := e.do("GET", "/v1/admin/approved-agents", nil, &list, ""); s != 200 {
		t.Fatalf("list approved agents: %d", s)
	}
	found := false
	for _, p := range list.Pending {
		if p.SHA256 == testSHA && p.CurrentlyRefused {
			found = true
		}
	}
	if !found {
		t.Fatalf("refused build must appear in pending_approval with its hash: %+v", list.Pending)
	}

	// Approve it; the very next heartbeat clears.
	if s := e.do("POST", "/v1/admin/approved-agents",
		map[string]string{"sha256": testSHA, "agent_version": "v-test", "note": "e2e"}, nil, ""); s != 201 {
		t.Fatalf("approve: %d", s)
	}
	postAttestation(t, e, token, testSHA, true, true)
	if ok, reason = attestationOf(t, e, hostID); ok == nil || !*ok {
		t.Fatalf("approved build must attest, got ok=%v reason=%v", ok, reason)
	}

	// Revoking a bad release puts it straight back to refused.
	if s := e.do("DELETE", "/v1/admin/approved-agents/"+testSHA, nil, nil, ""); s != 200 {
		t.Fatalf("revoke: %d", s)
	}
	postAttestation(t, e, token, testSHA, true, true)
	if ok, _ = attestationOf(t, e, hostID); ok == nil || *ok {
		t.Fatalf("revoked build must stop attesting, got ok=%v", ok)
	}
}

// A typo'd approval that appears to work is worse than one that errors.
func TestApproveAgentRejectsMalformedSHA(t *testing.T) {
	e, _, _ := attestHost(t)
	for _, bad := range []string{"", "nothex", "ABC123", "0123456789abcdef"} {
		if s := e.do("POST", "/v1/admin/approved-agents", map[string]string{"sha256": bad}, nil, ""); s != 422 {
			t.Errorf("sha256=%q must be 422, got %d", bad, s)
		}
	}
}

// A host with its tenant firewall off is a different animal from one running an
// unapproved build — only the former is tampering, and only tampering earns the
// quarantine + payout hold.
func TestFirewallOffIsReportedAsTampering(t *testing.T) {
	e, hostID, token := attestHost(t)
	if s := e.do("POST", "/v1/admin/approved-agents",
		map[string]string{"sha256": testSHA, "agent_version": "v-test"}, nil, ""); s != 201 {
		t.Fatalf("approve: %d", s)
	}
	postAttestation(t, e, token, testSHA, true, false)
	ok, reason := attestationOf(t, e, hostID)
	if ok == nil || *ok {
		t.Fatalf("missing tenant firewall must fail attestation, got %v", ok)
	}
	if reason == nil || *reason != "tenant_firewall_ruleset_missing" {
		t.Fatalf("reason must name the firewall, not the build: %v", reason)
	}
}
