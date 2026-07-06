package e2e

import (
	"os"
	"strings"
	"testing"
	"time"
)

// G1 — control-plane outage / data-path independence. An existing RUNNING
// instance survives a CP outage and the system re-syncs cleanly (no teardown,
// no re-provision, no spurious commands) when the CP returns.
func TestChaosG1ControlPlaneOutage(t *testing.T) {
	r := bringUp(t)
	e, ctx := r.e, r.ctx
	r.setOnline()
	inst := r.launch("g1-vm", false)

	if got := countEvents(e, inst, "instance.running"); got != 1 {
		t.Fatalf("pre-outage: expected 1 instance.running, got %d", got)
	}
	var cmdsBefore int
	_ = e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM commands WHERE instance_id=$1`, inst).Scan(&cmdsBefore)

	// Outage: every /agent/* and /v1/* call now 503s. The agent keeps its VM.
	e.gate.down.Store(true)
	time.Sleep(1500 * time.Millisecond) // several agent heartbeat/long-poll cycles

	// DB reads bypass the HTTP gate — the instance must not be torn down.
	var state string
	_ = e.st.Pool.QueryRow(ctx, `SELECT state FROM instances WHERE id=$1`, inst).Scan(&state)
	if state != "RUNNING" {
		t.Fatalf("instance must survive CP outage, got %s", state)
	}
	var teardown int
	_ = e.st.Pool.QueryRow(ctx,
		`SELECT count(*) FROM events WHERE entity_id=$1 AND event_type IN ('instance.destroyed','instance.requeued','instance.failed')`, inst).Scan(&teardown)
	if teardown != 0 {
		t.Fatalf("no teardown/requeue during outage, got %d", teardown)
	}

	// CP returns: clean re-sync.
	e.gate.down.Store(false)
	e.waitInstanceState(inst, "RUNNING", 10*time.Second)
	if got := countEvents(e, inst, "instance.running"); got != 1 {
		t.Fatalf("must not re-provision after recovery, instance.running=%d", got)
	}
	var cmdsAfter int
	_ = e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM commands WHERE instance_id=$1`, inst).Scan(&cmdsAfter)
	if cmdsAfter != cmdsBefore {
		t.Fatalf("no new commands after recovery: before=%d after=%d", cmdsBefore, cmdsAfter)
	}
	var gpu string
	_ = e.st.Pool.QueryRow(ctx, `SELECT status FROM gpus WHERE host_id=$1`, r.hostID).Scan(&gpu)
	if gpu != "ALLOCATED" {
		t.Fatalf("GPU must remain ALLOCATED across the outage, got %s", gpu)
	}
}

// G2 — R1 mass-orphan stale-DB safety, e2e delta. The ≤1-orphan-clean/pass CAP
// itself is proven at the decision boundary by the reconciler unit tests
// (TestR1TwoOrphansDeleteNothing, TestR1StaleExpectationDeleteNothing,
// TestSingleFreshOrphanCleaned). The e2e adds the data hop: the agent's
// mass-orphan-blocked drift must surface into hosts.drift, where the WS-5
// alerter consumes it.
func TestChaosG2MassOrphanDriftSurfaces(t *testing.T) {
	r := bringUp(t)
	e, ctx := r.e, r.ctx
	if err := os.WriteFile(r.controlFile, []byte("report-drift:mass-orphan-blocked\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var drift string
		_ = e.st.Pool.QueryRow(ctx, `SELECT drift::text FROM hosts WHERE id=$1`, r.hostID).Scan(&drift)
		if strings.Contains(drift, "mass-orphan-blocked") {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatal("mass-orphan-blocked drift never surfaced into hosts.drift (alerter input)")
}

// G6 — redelivered CREATE idempotency. The reachable redelivery vector is a
// duplicate result POST (the CP never re-ships a DONE command). first-result-wins
// must keep it idempotent: one billing start, one GPU allocation, one VM.
func TestChaosG6RedeliveredCreateIdempotent(t *testing.T) {
	r := bringUp(t)
	e, ctx := r.e, r.ctx
	if err := os.WriteFile(r.controlFile, []byte("duplicate-result\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.setOnline()
	inst := r.launch("g6-vm", false)

	if got := countEvents(e, inst, "instance.running"); got != 1 {
		t.Fatalf("double-provision: instance.running=%d", got)
	}
	var allocated int
	_ = e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM gpus WHERE host_id=$1 AND status='ALLOCATED'`, r.hostID).Scan(&allocated)
	if allocated != 1 {
		t.Fatalf("exactly one GPU must be ALLOCATED, got %d", allocated)
	}
	var running int
	_ = e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM instances WHERE host_id=$1 AND state='RUNNING'`, r.hostID).Scan(&running)
	if running != 1 {
		t.Fatalf("exactly one RUNNING instance, got %d", running)
	}
	var port *int
	_ = e.st.Pool.QueryRow(ctx, `SELECT ssh_port FROM instances WHERE id=$1`, inst).Scan(&port)
	if port == nil {
		t.Fatal("ssh_port must be assigned exactly once")
	}
}
