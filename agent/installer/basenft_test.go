package installer

import (
	"strings"
	"testing"
)

// inputChainRules returns the rule lines of the `chain input` block of base.nft,
// in order, trimmed, excluding the chain header and braces.
func inputChainRules(t *testing.T) []string {
	t.Helper()
	lines := strings.Split(BaseNFT, "\n")
	var rules []string
	in := false
	for _, raw := range lines {
		l := strings.TrimSpace(raw)
		if strings.HasPrefix(l, "chain input") {
			in = true
			continue
		}
		if in {
			if l == "}" {
				break
			}
			// Strip inline comments — they contain words like "drop" that would
			// otherwise false-match (e.g. "# R-21 host wg0 drop").
			if h := strings.IndexByte(l, '#'); h >= 0 {
				l = strings.TrimSpace(l[:h])
			}
			if l == "" || strings.HasPrefix(l, "type filter") {
				continue
			}
			rules = append(rules, l)
		}
	}
	if len(rules) == 0 {
		t.Fatal("base.nft: could not parse the input chain")
	}
	return rules
}

func firstIdx(rules []string, all ...string) int {
	for i, r := range rules {
		ok := true
		for _, sub := range all {
			if !strings.Contains(r, sub) {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}

// TestBaseNFTInputAllowsEstablishedReplies is THE regression guard for the
// base.nft probe conflict. The agent's readiness probe is host-initiated to the
// guest's reserved IP on virbr0; the guest's reply ingresses on virbr0 INPUT.
// Without an established/related accept BEFORE the H4 catch-all drop, that reply
// is dropped and CREATE fails at ssh-ready on every real host (TE-1).
//
// This test FAILS on the pre-fix base.nft (no virbr0 established accept) and
// PASSES on the fixed file — it is the executable proof of A (fails) -> B (succeeds).
func TestBaseNFTInputAllowsEstablishedReplies(t *testing.T) {
	rules := inputChainRules(t)

	estab := firstIdx(rules, `iifname "virbr0"`, "ct state", "established", "accept")
	drop := firstIdx(rules, `iifname "virbr0"`, "drop")

	if drop < 0 {
		t.Fatal("H4 invariant lost: the unconditional virbr0 drop is gone")
	}
	if estab < 0 {
		t.Fatalf("BUG: base.nft input chain has NO established/related accept for virbr0 " +
			"before the H4 drop — host->guest probe replies are dropped (CREATE fails at ssh-ready). " +
			"Add: iifname \"virbr0\" ct state established,related accept")
	}
	if estab >= drop {
		t.Fatalf("established/related accept (rule %d) must precede the virbr0 drop (rule %d)", estab, drop)
	}
}

// TestBaseNFTPreservesH4 confirms the fix does NOT weaken H4: guest-initiated
// NEW traffic to the host is still dropped (only DHCP/DNS and replies to
// host-initiated flows are allowed). We assert the H4 drop remains and that the
// only virbr0 ACCEPTs are DHCP(67), DNS(53), and established/related — never a
// blanket NEW accept.
func TestBaseNFTPreservesH4(t *testing.T) {
	rules := inputChainRules(t)
	dropIdx := firstIdx(rules, `iifname "virbr0"`, "drop")
	if dropIdx < 0 {
		t.Fatal("H4 drop missing")
	}
	// DHCP + DNS accepts still present and before the drop.
	if i := firstIdx(rules, `iifname "virbr0"`, "67", "accept"); i < 0 || i >= dropIdx {
		t.Fatal("H4: DHCP(67) accept must remain before the drop")
	}
	if i := firstIdx(rules, `iifname "virbr0"`, "53", "accept"); i < 0 || i >= dropIdx {
		t.Fatal("H4: DNS(53) accept must remain before the drop")
	}
	// No virbr0 accept may match NEW/blanket traffic: every virbr0 accept before
	// the drop must be DHCP, DNS, or ct-state established/related.
	for i := 0; i < dropIdx; i++ {
		r := rules[i]
		if !strings.Contains(r, `iifname "virbr0"`) || !strings.Contains(r, "accept") {
			continue
		}
		isDHCP := strings.Contains(r, "67")
		isDNS := strings.Contains(r, "53")
		isEstab := strings.Contains(r, "established")
		if !(isDHCP || isDNS || isEstab) {
			t.Fatalf("H4 weakened: virbr0 accept that is not DHCP/DNS/established: %q", r)
		}
	}
}

// TestBaseNFTWG0Unchanged guards the pre-existing wg0 protection (R-21): the
// wg0 established accept must still precede the wg0 drop.
func TestBaseNFTWG0Unchanged(t *testing.T) {
	rules := inputChainRules(t)
	estab := firstIdx(rules, `iifname "wg0"`, "established", "accept")
	drop := firstIdx(rules, `iifname "wg0"`, "drop")
	if estab < 0 || drop < 0 || estab >= drop {
		t.Fatalf("wg0 established-before-drop invariant broken (estab=%d drop=%d)", estab, drop)
	}
}
