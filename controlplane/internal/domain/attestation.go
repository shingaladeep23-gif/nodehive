package domain

import "fmt"

// Attestation enforcement (AUDIT-1 finding 4; founder ruling 2026-08-26,
// option B — close the allowlist).
//
// The verdict used to be `nft_base && nft_tenants`, three booleans the host
// asserts about ITSELF, with the approved_agents SHA allowlist skipped entirely
// while that table was empty ("bootstrap mode, any sha passes"). A host
// operator could send {true,true} from a patched agent and become eligible for
// `trusted` placements with no tenant firewall at all.
//
// The verdict now FAILS CLOSED: every path returns false unless every check
// passes, including a SHA the host cannot self-satisfy. Callers must pass
// shaApproved=false when the allowlist lookup itself fails — an unavailable
// check is a failed check.
const (
	ReasonAttested       = "attested"
	ReasonNoReport       = "no_attestation_reported"
	ReasonNFTBase        = "base_firewall_ruleset_missing"
	ReasonNFTTenants     = "tenant_firewall_ruleset_missing"
	ReasonSHAMissing     = "agent_sha256_not_reported"
	ReasonBuildNotApprov = "agent_build_not_approved"
)

// AttestationVerdict decides whether a heartbeat's attestation report earns
// trust, and returns the machine-readable reason it did not.
//
// Order matters: firewall findings are reported ahead of build findings,
// because "your tenant isolation is off" is the more urgent thing to tell an
// operator than "I don't recognise this build".
func AttestationVerdict(nftBase, nftTenants bool, agentSHA string, shaApproved bool) (ok bool, reason string) {
	switch {
	case !nftBase:
		return false, ReasonNFTBase
	case !nftTenants:
		return false, ReasonNFTTenants
	case agentSHA == "":
		return false, ReasonSHAMissing
	case !shaApproved:
		return false, ReasonBuildNotApprov
	}
	return true, ReasonAttested
}

// AttestationTampered reports whether a reason indicates the host's isolation
// is actually compromised, as opposed to merely unrecognised.
//
// This distinction is what keeps the fail-closed switch from seizing the
// fleet's money. The alerter's teeth — quarantine, payout hold, reputation
// damage, all cleared only by manual founder SQL — are the right answer to a
// host whose tenant firewall is off. They are the wrong answer to a host
// running a legitimate new build the founder has not approved yet, which is a
// paperwork state that resolves itself the moment the SHA is approved.
// Both still lose `trusted` eligibility; only tampering costs money.
func AttestationTampered(reason string) bool {
	return reason == ReasonNFTBase || reason == ReasonNFTTenants
}

// AttestationMessage renders a reason for humans — an operator email, a log
// line, or the heartbeat response the agent prints. "Attestation failed"
// generates support tickets forever; naming the exact SHA and the exact
// remedy does not.
func AttestationMessage(reason, agentSHA string) string {
	switch reason {
	case ReasonAttested:
		return "attested"
	case ReasonNoReport:
		return "this agent did not report attestation; upgrade it to a build that does"
	case ReasonNFTBase:
		return "the base nftables ruleset is missing on this host — tenant isolation is NOT in effect"
	case ReasonNFTTenants:
		return "the per-tenant nftables ruleset is missing on this host — tenant isolation is NOT in effect"
	case ReasonSHAMissing:
		return "this agent did not report its build hash (agent_sha256), which is required for approval"
	case ReasonBuildNotApprov:
		return fmt.Sprintf("agent build %s is not in the approved list; "+
			"approve it with POST /v1/admin/approved-agents {\"sha256\":%q} "+
			"(see ops/deploy/AGENT-APPROVAL.md)", shortSHA(agentSHA), agentSHA)
	}
	return "attestation failed: " + reason
}

// shortSHA keeps log lines readable while staying unambiguous.
func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12] + "…"
	}
	if s == "" {
		return "(none reported)"
	}
	return s
}
