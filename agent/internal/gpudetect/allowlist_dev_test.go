//go:build dev_allowlist

package gpudetect

import "testing"

// Runs only under `-tags dev_allowlist` — the same tag that compiles the allowlist
// itself (allowlist_dev.go). It proves the exception is scoped to exactly one
// physical machine, not a whole GPU model. The production build excludes both this
// file and the allowlist; TestDevHostAllowlistAbsentInProd (allowlist_prod_test.go)
// covers the default build.
func TestDevHostAllowlistScopedToOneMachine(t *testing.T) {
	gtx1050 := Adapter{Vendor: VendorNVIDIA, Model: "NVIDIA GeForce GTX 1050", Brand: "GeForce"}
	igpu := Adapter{Vendor: VendorAMD, Model: "AMD Radeon(TM) Vega 8 Graphics", Integrated: true}
	host := func(machineID string) HostInfo {
		return HostInfo{MachineID: machineID, HyperVCapable: true, HyperVEnabled: true,
			VirtFirmwareEnabled: true, IOMMUKnown: true, IOMMUActive: true,
			Adapters: []Adapter{gtx1050, igpu}}
	}
	const allowed = "A3D46F46-2414-574A-B24C-A676790F0DFA" // the founder's FX705DD

	// The one allowlisted machine: its GeForce is treated as ready → READY.
	if r := Evaluate(host(allowed)); r.Verdict != Ready || hasBlocker(r, "geforce_unlock") {
		t.Fatalf("allowlisted machine must be READY without geforce_unlock, got %s (%v)", r.Verdict, r.Blockers)
	}
	// Match is case/space-insensitive on the UUID.
	if r := Evaluate(host("  a3d46f46-2414-574a-b24c-a676790f0dfa  ")); r.Verdict != Ready {
		t.Fatalf("allowlist match must be case/space-insensitive, got %s", r.Verdict)
	}
	// A DIFFERENT machine with the SAME GTX 1050 is unaffected — still the one-step
	// geforce_unlock. This is the whole point: one laptop, not all 1050s.
	if r := Evaluate(host("11111111-2222-3333-4444-555555555555")); r.Verdict != NeedsSetup || !hasBlocker(r, "geforce_unlock") {
		t.Fatalf("a non-allowlisted 1050 must still get geforce_unlock, got %s (%v)", r.Verdict, r.Blockers)
	}
	// No machine id (e.g. non-Windows collection) is not allowlisted either.
	if r := Evaluate(host("")); r.Verdict != NeedsSetup || !hasBlocker(r, "geforce_unlock") {
		t.Fatalf("empty machine id must not be allowlisted, got %s (%v)", r.Verdict, r.Blockers)
	}
}
