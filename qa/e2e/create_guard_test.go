package e2e

import (
	"testing"
)

// Mirrors of controlplane/internal/domain constants — qa/e2e may not import
// internal packages, so we assert against the wire/DB string values directly.
const (
	cmdCreateVM  = "CREATE_VM"
	cmdAcked     = "ACKED"
	stateRunning = "RUNNING"
)

// TestCreateResultGuardedByProvisioning is the regression guard for task #8: the
// CREATE success branch of store.ApplyCommandResult must only promote an instance
// that is still PROVISIONING, so a replayed / re-PENDINGed CREATE result cannot
// re-fire instance.running (which would double-bill) after the instance has moved on.
//
// first-result-wins on the command STATUS blocks the ordinary duplicate, and the
// live deliverPending never re-ships a DONE command — so this vector is latent
// today. We reproduce it directly: launch to RUNNING, then reset the CREATE
// command to a non-terminal status (bypassing the status gate) and re-apply the
// result while the instance is already RUNNING. The guard must swallow it — no
// second event, state unchanged. On the pre-fix code this emitted a 2nd
// instance.running and the test fails; on the fixed code it passes (A -> B proof).
func TestCreateResultGuardedByProvisioning(t *testing.T) {
	r := bringUp(t)
	e, ctx := r.e, r.ctx
	r.setOnline()
	inst := r.launch("guard-vm", false)

	if got := countEvents(e, inst, "instance.running"); got != 1 {
		t.Fatalf("setup: expected exactly 1 instance.running, got %d", got)
	}

	// Find the CREATE command for this instance (it is DONE after launch).
	var cmdID string
	if err := e.st.Pool.QueryRow(ctx,
		`SELECT id::text FROM commands WHERE instance_id=$1 AND type=$2`,
		inst, cmdCreateVM).Scan(&cmdID); err != nil {
		t.Fatalf("find CREATE command: %v", err)
	}

	// Reproduce the latent redelivery vector: move the DONE command back to a
	// non-terminal status so ApplyCommandResult re-enters the CREATE branch,
	// while the instance is already RUNNING (no longer PROVISIONING).
	e.sql(`UPDATE commands SET status=$2, finished_at=NULL WHERE id=$1`, cmdID, cmdAcked)

	recorded, err := e.st.ApplyCommandResult(ctx, cmdID, true, "", nil)
	if err != nil {
		t.Fatalf("re-apply CREATE result: %v", err)
	}
	if !recorded {
		t.Fatal("re-applied non-terminal command should record a result")
	}

	// The guard must have prevented a second promotion: no new event, state held.
	if got := countEvents(e, inst, "instance.running"); got != 1 {
		t.Fatalf("double-emit: instance.running=%d after redelivered CREATE result (want 1)", got)
	}
	var state string
	if err := e.st.Pool.QueryRow(ctx, `SELECT state FROM instances WHERE id=$1`, inst).Scan(&state); err != nil {
		t.Fatalf("read instance state: %v", err)
	}
	if state != stateRunning {
		t.Fatalf("instance state changed to %q (want RUNNING)", state)
	}
}
