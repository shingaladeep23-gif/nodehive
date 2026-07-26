//go:build !dev_allowlist

package gpudetect

import "testing"

// The fence guard: in the default (production) build the dev testing allowlist is
// NOT compiled in, so even the founder's own dev-laptop UUID gets no special
// treatment — its fresh consumer GeForce still lands on the one-step geforce_unlock,
// exactly like any other machine. This is what stops the backdoor from shipping in a
// release binary. The allowlist's positive behavior is covered by
// TestDevHostAllowlistScopedToOneMachine under `-tags dev_allowlist`.
func TestDevHostAllowlistAbsentInProd(t *testing.T) {
	gtx1050 := Adapter{Vendor: VendorNVIDIA, Model: "NVIDIA GeForce GTX 1050", Brand: "GeForce"}
	igpu := Adapter{Vendor: VendorAMD, Model: "AMD Radeon(TM) Vega 8 Graphics", Integrated: true}
	host := HostInfo{MachineID: "A3D46F46-2414-574A-B24C-A676790F0DFA", // the founder's FX705DD
		HyperVCapable: true, HyperVEnabled: true, VirtFirmwareEnabled: true,
		IOMMUKnown: true, IOMMUActive: true, Adapters: []Adapter{gtx1050, igpu}}

	if r := Evaluate(host); r.Verdict != NeedsSetup || !hasBlocker(r, "geforce_unlock") {
		t.Fatalf("prod build must NOT special-case the dev laptop UUID (allowlist fenced out); "+
			"want NEEDS_SETUP/geforce_unlock, got %s (%v)", r.Verdict, r.Blockers)
	}
}
