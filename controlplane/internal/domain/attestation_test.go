package domain

import (
	"strings"
	"testing"
)

// AUDIT-1 finding 4 (founder ruling 2026-08-26, option B). The old verdict was
// `nft_base && nft_tenants` with the SHA allowlist skipped entirely while
// approved_agents was empty. These assert the allowlist is now a real gate.
func TestAttestationVerdictFailsClosed(t *testing.T) {
	cases := []struct {
		name                string
		nftBase, nftTenants bool
		sha                 string
		shaApproved         bool
		wantOK              bool
		wantReason          string
	}{
		{"everything passes", true, true, "abc", true, true, ReasonAttested},

		// THE BUG: a host asserting {true,true} used to be trusted outright
		// whenever the allowlist was empty, which was its shipping state.
		{"self-asserted booleans no longer suffice", true, true, "abc", false, false, ReasonBuildNotApprov},

		{"unknown build rejected", true, true, "deadbeef", false, false, ReasonBuildNotApprov},
		{"no sha reported", true, true, "", false, false, ReasonSHAMissing},
		{"no sha reported even if 'approved'", true, true, "", true, false, ReasonSHAMissing},

		// Firewall findings outrank build findings: the more urgent message wins.
		{"base firewall missing", false, true, "abc", true, false, ReasonNFTBase},
		{"tenant firewall missing", true, false, "abc", true, false, ReasonNFTTenants},
		{"both missing reports base first", false, false, "abc", true, false, ReasonNFTBase},
		{"firewall off outranks unapproved build", false, true, "abc", false, false, ReasonNFTBase},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ok, reason := AttestationVerdict(c.nftBase, c.nftTenants, c.sha, c.shaApproved)
			if ok != c.wantOK || reason != c.wantReason {
				t.Fatalf("got (%v,%q), want (%v,%q)", ok, reason, c.wantOK, c.wantReason)
			}
		})
	}
}

// Exhaustive proof of the fail-closed property: across every combination of
// inputs, the ONLY one that earns trust is all-checks-pass. No other path may
// return true.
func TestAttestationOnlyOneWayToPass(t *testing.T) {
	bools := []bool{true, false}
	shas := []string{"", "somesha"}
	passes := 0
	for _, b := range bools {
		for _, tn := range bools {
			for _, sha := range shas {
				for _, appr := range bools {
					ok, reason := AttestationVerdict(b, tn, sha, appr)
					if !ok {
						if reason == ReasonAttested {
							t.Fatalf("failed verdict reported the success reason (b=%v t=%v sha=%q appr=%v)", b, tn, sha, appr)
						}
						continue
					}
					passes++
					if !b || !tn || sha == "" || !appr {
						t.Fatalf("verdict passed on an incomplete check set: base=%v tenants=%v sha=%q approved=%v", b, tn, sha, appr)
					}
				}
			}
		}
	}
	if passes != 1 {
		t.Fatalf("exactly one input combination should pass, got %d", passes)
	}
}

// The teeth split: quarantine + payout hold + reputation damage (clearable only
// by manual founder SQL) must fire for tampering, and must NOT fire merely
// because a build is not approved yet. Without this, flipping the allowlist to
// fail-closed would seize the payouts of every honest host in the fleet.
func TestOnlyTamperingEarnsTheTeeth(t *testing.T) {
	for _, r := range []string{ReasonNFTBase, ReasonNFTTenants} {
		if !AttestationTampered(r) {
			t.Fatalf("%s must count as tampering — the host's isolation is off", r)
		}
	}
	for _, r := range []string{ReasonBuildNotApprov, ReasonSHAMissing, ReasonAttested, ReasonNoReport, "something_new"} {
		if AttestationTampered(r) {
			t.Fatalf("%s must NOT trigger quarantine/payout hold", r)
		}
	}
}

// "Attestation failed" generates support tickets forever. Every refusal must
// name what is wrong, and an unapproved build must carry the exact hash and the
// exact remedy.
func TestAttestationMessagesAreActionable(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	msg := AttestationMessage(ReasonBuildNotApprov, sha)
	for _, want := range []string{"0123456789ab", "/v1/admin/approved-agents", sha} {
		if !strings.Contains(msg, want) {
			t.Fatalf("unapproved-build message must contain %q, got: %s", want, msg)
		}
	}
	// Firewall failures must state the consequence, not just the condition.
	for _, r := range []string{ReasonNFTBase, ReasonNFTTenants} {
		if !strings.Contains(AttestationMessage(r, sha), "isolation is NOT in effect") {
			t.Fatalf("%s message must state the consequence: %s", r, AttestationMessage(r, sha))
		}
	}
	// No FAILURE reason may fall through to a bare restatement of its own code.
	// (ReasonAttested is excluded: "attested" is a success, and the code reading
	// back as the message is correct there.)
	for _, r := range []string{ReasonNoReport, ReasonSHAMissing, ReasonNFTBase, ReasonNFTTenants, ReasonBuildNotApprov} {
		if m := AttestationMessage(r, sha); m == "" || m == r {
			t.Fatalf("failure reason %q has no human message", r)
		}
	}
	// An unrecognised reason still produces something, never an empty string.
	if AttestationMessage("brand_new_reason_code", sha) == "" {
		t.Fatal("unknown reason must still render a message")
	}
}
