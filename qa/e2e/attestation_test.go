package e2e

import (
	"os"
	"testing"
	"time"
)

// Track S #5/#6 wire-hop + placement e2e: mockhived's measured-config report
// lands in hosts.attested_ok (verified true, then false via the attest-fail
// control verb), and a `trusted` create places on the attested host and runs.
// The alerter's quarantine teeth are unit-tested against PG (alerter_test.go);
// the scheduler constraints are DB-tested (resume_test.go) — this row proves
// the agent-to-columns hop and the customer-facing trusted path.
func TestAttestationSurfacesAndTrustedPlacement(t *testing.T) {
	r := bringUp(t)
	e, ctx := r.e, r.ctx
	r.setOnline()

	// First heartbeats carried a healthy attestation -> attested_ok=true.
	waitAttested := func(want bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			var ok *bool
			_ = e.st.Pool.QueryRow(ctx, `SELECT attested_ok FROM hosts WHERE id=$1`, r.hostID).Scan(&ok)
			if ok != nil && *ok == want {
				return
			}
			time.Sleep(150 * time.Millisecond)
		}
		t.Fatalf("hosts.attested_ok never became %v", want)
	}
	waitAttested(true)
	var sha string
	_ = e.st.Pool.QueryRow(ctx, `SELECT agent_sha256 FROM hosts WHERE id=$1`, r.hostID).Scan(&sha)
	if sha != "mockhived-stable-sha256" {
		t.Fatalf("agent_sha256 (R-37) must be fed by attestation, got %q", sha)
	}

	// Trusted create places on the attested host and reaches RUNNING.
	var inst struct {
		ID      string `json:"id"`
		Trusted bool   `json:"trusted"`
	}
	if s := e.do("POST", "/v1/instances", map[string]any{
		"ssh_key_id": r.keyID, "instance_type": "rtx4090.1x", "name": "trusted-vm", "trusted": true,
	}, &inst, ""); s != 201 {
		t.Fatalf("trusted create: %d", s)
	}
	if !inst.Trusted {
		t.Fatal("create response must echo trusted=true")
	}
	e.waitInstanceState(inst.ID, "RUNNING", 25*time.Second)

	// attest-fail: the damaged-isolation report must surface as attested_ok=false.
	if err := os.WriteFile(r.controlFile, []byte("attest-fail\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitAttested(false)

	// An unapproved sha (once the allowlist is non-empty) also fails the verdict.
	if err := os.WriteFile(r.controlFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitAttested(true) // healthy again in bootstrap mode
	e.sql(`INSERT INTO approved_agents (sha256, agent_version) VALUES ('some-other-sha','v9')`)
	waitAttested(false)
	e.sql(`INSERT INTO approved_agents (sha256, agent_version) VALUES ('mockhived-stable-sha256','dev')`)
	waitAttested(true)
}
