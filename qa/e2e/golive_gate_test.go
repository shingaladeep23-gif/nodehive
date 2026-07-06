package e2e

import (
	"strings"
	"testing"
	"time"
)

// TestGoLiveGate is the non-GPU Go-Live Gate (WS-6, R-31): it proves the launch
// chain end-to-end on the zero-hardware stack —
//
//	host enrolls (DRAINING) -> VM launches (admin-pinned, R-13) -> SSH works
//	(ssh_command + fingerprints) -> billing accurate (single instance.running /
//	instance.destroyed) -> survives a host power-cycle without evicting the VM.
//
// GPU-specific rows (J09 in-guest isolation, GPU-reset x3, 24h burn-in) are
// B3/TE-2-gated and intentionally out of scope. Live TCP SSH is also out of
// scope on this stack; "SSH works" is proven structurally (DNAT contract +
// fingerprints), matching integration-testing.md tiers.
func TestGoLiveGate(t *testing.T) {
	r := bringUp(t)
	e, ctx := r.e, r.ctx

	// --- Enroll: the host registered to DRAINING with a fresh, reachable heartbeat.
	if h := r.host(); h.Status != "DRAINING" || h.LastHeartbeat == nil || !h.Reachable {
		t.Fatalf("enroll gate: want DRAINING+heartbeat+reachable, got %+v", h)
	}

	// --- J01: admin-pinned create lands on a DRAINING host -> RUNNING (R-13).
	inst := r.launch("gate-vm", true)
	if h := r.host(); h.Status != "DRAINING" {
		t.Fatalf("J01: admin pin must place without flipping host status, got %s", h.Status)
	}

	// --- J01 SSH contract + J08 fingerprints + image stamp + reachability.
	var d struct {
		SSHCommand   *string  `json:"ssh_command"`
		Fingerprints []string `json:"host_key_fingerprints"`
		ImageVersion *string  `json:"image_version"`
		Reachable    bool     `json:"host_reachable"`
	}
	e.do("GET", "/v1/instances/"+inst, nil, &d, "")
	if d.SSHCommand == nil || *d.SSHCommand != "ssh ubuntu@gw.nodehive.io -p 20000" {
		t.Fatalf("J01 ssh_command: %v", d.SSHCommand)
	}
	if len(d.Fingerprints) == 0 || !strings.HasPrefix(d.Fingerprints[0], "SHA256:") {
		t.Fatalf("J08 fingerprints: %v", d.Fingerprints)
	}
	if d.ImageVersion == nil || *d.ImageVersion != "nodehive-ubuntu2404-nv550-v1.qcow2" {
		t.Fatalf("image_version not stamped from CURRENT: %v", d.ImageVersion)
	}
	if !d.Reachable {
		t.Fatal("host_reachable must be true at RUNNING")
	}

	// --- Billing START: exactly one instance.running.
	if got := countEvents(e, inst, "instance.running"); got != 1 {
		t.Fatalf("billing: want 1 instance.running, got %d", got)
	}

	// --- J05: reboot keeps the instance RUNNING.
	if s := e.do("POST", "/v1/instances/"+inst+"/reboot", nil, nil, ""); s != 202 {
		t.Fatalf("J05 reboot: %d", s)
	}
	e.waitInstanceState(inst, "RUNNING", 15*time.Second)

	// Bring the host fully ONLINE (end-of-onboarding) so the sweeper can exercise
	// the OFFLINE flip for J10.
	r.setOnline()

	// --- J10: host power-cycle must NOT evict the VM. Stop the agent, age the
	// heartbeat -> sweeper flips OFFLINE; the instance stays RUNNING + unreachable.
	r.cancelAgent()
	e.sql(`UPDATE hosts SET last_heartbeat_at = now() - interval '61 seconds' WHERE id=$1`, r.hostID)
	r.waitHostStatus("OFFLINE", 10*time.Second)
	var pc struct {
		State     string `json:"state"`
		Reachable bool   `json:"host_reachable"`
	}
	e.do("GET", "/v1/instances/"+inst, nil, &pc, "")
	if pc.State != "RUNNING" {
		t.Fatalf("J10: instance must survive host OFFLINE (no eviction), got %s", pc.State)
	}
	if pc.Reachable {
		t.Fatal("J10: host_reachable must be false while OFFLINE")
	}
	// Agent returns -> host ONLINE + reachable again.
	r.restartAgent()
	r.waitHostStatus("ONLINE", 10*time.Second)
	e.do("GET", "/v1/instances/"+inst, nil, &pc, "")
	if !pc.Reachable {
		t.Fatal("J10: host_reachable must recover after the agent returns")
	}
	// No double-billing across the cycle.
	if got := countEvents(e, inst, "instance.running"); got != 1 {
		t.Fatalf("billing: instance.running must stay 1 across the power-cycle, got %d", got)
	}

	// --- Teardown: DELETE -> DESTROYED, GPU freed, billing STOP recorded.
	if s := e.do("DELETE", "/v1/instances/"+inst, nil, nil, ""); s != 202 {
		t.Fatalf("delete: %d", s)
	}
	e.waitInstanceState(inst, "DESTROYED", 20*time.Second)
	if got := countEvents(e, inst, "instance.destroyed"); got < 1 {
		t.Fatal("billing STOP: missing instance.destroyed")
	}
	var gpu string
	_ = e.st.Pool.QueryRow(ctx, `SELECT status FROM gpus WHERE host_id=$1`, r.hostID).Scan(&gpu)
	if gpu != "AVAILABLE" {
		t.Fatalf("GPU must be AVAILABLE after destroy, got %s", gpu)
	}
}
