//go:build windows

package winpreflight

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// SEC-WIN-1: the isolation audit result must actually affect the returned
// preflight_errors — not just be accepted as a parameter and ignored. gpudetect
// runs for real here (this file only builds/runs on Windows, same as the rest
// of this package); we don't assert on its output, only on the isolation gate.

func TestCheckSurfacesIsolationFailure(t *testing.T) {
	wantErr := errors.New("guest isolation rule(s) missing or removed: NodeHive-H5-Block-LAN-0")
	errs := Check(context.Background(), t.TempDir(), func(context.Context) error { return wantErr })
	found := false
	for _, e := range errs {
		if strings.Contains(e, "winpreflight: guest_isolation_missing:") && strings.Contains(e, "NodeHive-H5-Block-LAN-0") {
			found = true
		}
	}
	if !found {
		t.Fatalf("isolation failure must surface as a preflight error, got: %v", errs)
	}
}

func TestCheckSkipsIsolationGateWhenNil(t *testing.T) {
	// Pre-enrollment call site (agent_windows.go) has no netExec yet — nil
	// must not panic and must not fabricate an isolation error.
	errs := Check(context.Background(), t.TempDir(), nil)
	for _, e := range errs {
		if strings.Contains(e, "guest_isolation_missing") {
			t.Fatalf("nil auditIsolation must not produce an isolation error: %v", errs)
		}
	}
}

func TestCheckAlwaysCarriesVirtBackendMissing(t *testing.T) {
	// WIN-OPEN-1: the tunnel's LOCAL mechanism is now proven (WGWIN-4/5),
	// and unverified isolation is a founder-accepted, disclosed waiver —
	// neither is this blocker's reason to fire anymore. It must still
	// fire: no Windows VM lifecycle has ever been completed live, and no
	// real gateway has ever peered a real Windows host — this call
	// (isolation passing) does nothing to change either. Softening it here
	// would be exactly the false "healthy" claim the whole preflight
	// surface exists to prevent.
	errs := Check(context.Background(), t.TempDir(), func(context.Context) error { return nil })
	found := false
	for _, e := range errs {
		if e == VirtBackendMissing {
			found = true
		}
	}
	if !found {
		t.Fatalf("VirtBackendMissing must always be present until a real VM lifecycle is proven live, got: %v", errs)
	}
}

// WIN-OPEN-1: the founder's ruling was about isolation specifically. It
// must not be misread as also covering the VM-lifecycle gap — a healthy
// isolation check plus an installed WireGuard tunnel still describes a host
// that has never actually served a VM.
func TestCheckVirtBackendMissingSurvivesEvenWhenEverythingElseIsHealthy(t *testing.T) {
	errs := Check(context.Background(), t.TempDir(), func(context.Context) error { return nil })
	for _, e := range errs {
		if strings.Contains(e, "guest_isolation_missing") {
			t.Fatalf("this test asserts on the healthy-isolation case; isolation must not have failed here, got: %v", errs)
		}
	}
	found := false
	for _, e := range errs {
		if e == VirtBackendMissing {
			found = true
		}
	}
	if !found {
		t.Fatalf("a passing isolation check must not be mistaken for a proven VM lifecycle — VirtBackendMissing missing from: %v", errs)
	}
}

// WIN-OPEN-1: lock in the exact distinctions the correction to this card
// turned on, so a future edit can't quietly blur them back together.
func TestVirtBackendMissingTextReflectsWinOpen1Conditions(t *testing.T) {
	lower := strings.ToLower(VirtBackendMissing)

	// Condition 5 (isolation) must not appear as a reason anymore — it's a
	// recorded founder waiver, tracked in the doc comment and on the
	// landing page, not something this blocker enforces.
	if strings.Contains(lower, "isolation") {
		t.Errorf("VirtBackendMissing must not blame isolation — that's a founder-waived condition now (WIN-OPEN-1), not this blocker's job, got: %s", VirtBackendMissing)
	}

	// Condition 2 must NOT be claimed as fully retired — only its local-
	// mechanism half is. The gateway-peering half (a real gateway has
	// programmed a peer for a real Windows host) is still unproven, and
	// dropping all mention of it would repeat the exact overclaim god
	// caught before this landed.
	if !strings.Contains(lower, "gateway") {
		t.Errorf("VirtBackendMissing must still name the unproven gateway-peering half of condition 2, got: %s", VirtBackendMissing)
	}

	// Conditions 1/3/4 (VM lifecycle) must still be named specifically.
	if !strings.Contains(lower, "hyper-v") && !strings.Contains(lower, "vm lifecycle") {
		t.Errorf("VirtBackendMissing must still name the VM-lifecycle conditions, got: %s", VirtBackendMissing)
	}
}
