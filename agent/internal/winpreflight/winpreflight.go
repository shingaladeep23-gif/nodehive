// Package winpreflight is the Windows preflight.Checker analogue (M4A-1): it
// turns the gpudetect readiness verdict + local host checks into the
// preflight_errors[] strings that ride every heartbeat. Any entry blocks the
// Host Go-Live Gate (HA-Q1), exactly like Linux preflight — so an M4A-1 node
// is structurally DRAINING-only: the virt_backend_missing entry is emitted
// unconditionally until a real Windows VM lifecycle is proven live on
// capable, elevated hardware (M4A-0) — hvshim itself has shipped in code
// (WGWIN-2) and is not what's missing; proof that it works is (see
// VirtBackendMissing's own doc for the condition-by-condition account,
// updated by WIN-OPEN-1).
//
// The mapping is pure and unit-tested cross-platform; the live collection
// (gpudetect.Collect) is Windows-only.
package winpreflight

import (
	"fmt"
	"os"
	"path/filepath"

	"nodehive/agent/internal/gpudetect"
)

// VirtBackendMissing is the standing M4A-0/M4A-2 blocker for the questions
// WIN-OPEN-1's founder ruling does NOT answer: has a Windows host ever
// actually served a VM end to end, and has a real NodeHive gateway ever
// programmed a peer for one. Kelly's wgwin-brief.md §3.2 named five
// conditions that all had to hold before this could be lifted. As of
// WIN-OPEN-1 (2026-08-27) this blocker is re-scoped condition by condition —
// not a blanket "not yet" anymore — and two conditions change status, but
// NEITHER is a clean, full retirement:
//
//  1. hvshim.Exec create/start/stop/destroy against real Hyper-V — NEVER
//     OBSERVED. KEPT. No machine this project has run on has both Hyper-V
//     capability and an elevated session at once long enough to attempt
//     this; the current dev box is Windows Home, which cannot enable
//     Hyper-V at the SKU level regardless of privilege.
//  2. wgwin reports a real pubkey at register AND a real handshake age on
//     heartbeats — i.e. THE GATEWAY HAS ACTUALLY PROGRAMMED A PEER FOR THIS
//     HOST. SPLIT, not retired: the LOCAL MECHANISM half — keypair
//     generation, config rendering, real service install, real handshake
//     query — is genuinely retired by observation: WGWIN-4
//     (ops/live/wgwin-live-2026-08-27-wgwin4.md) installed two real
//     loopback WireGuard-for-Windows tunnels (nhw4a/nhw4b, both created on
//     this one machine) and observed a genuine two-way handshake between
//     them; WGWIN-5's LatestHandshake/parseLatestHandshakes parsed the
//     real output correctly with zero code changes needed, and the
//     once-uncertain "does this need a hand-rolled named-pipe UAPI client"
//     question is resolved (it does not). But the GATEWAY-PEERING half —
//     the actual clause the condition names — is NOT retired and STAYS:
//     no real NodeHive gateway has ever programmed a peer for a real
//     Windows host, because no real gateway was involved in the loopback
//     test. Claiming the whole condition on the strength of a self-made
//     peer would be exactly the overclaim this blocker exists to prevent.
//  3. winnet.Exec portproxy bound to the real WG IP carrying a real
//     end-to-end TCP connection — NEVER OBSERVED. KEPT. Needs a live
//     SSH-ready guest to terminate the connection into, i.e. condition 1.
//  4. WaitSSHReady succeeding against a real guest — NEVER OBSERVED. KEPT.
//     Same dependency on condition 1 as condition 3.
//  5. Guest isolation enforced — Kelly's brief called this "the one that
//     must not be waived". The founder has now WAIVED IT ANYWAY, knowingly,
//     with disclosure (WIN-OPEN-1, 2026-08-27; the landing page states the
//     gap plainly). That is his call to make and it is legitimate — but
//     record it as what it is: A DATED, EXPLICIT FOUNDER WAIVER OF AN
//     UNVERIFIED CONTROL, NOT A MET CONDITION. Nothing about this waiver
//     means an engineer concluded the isolation rules work; it means the
//     business accepted the risk that they might not have been watched
//     working, with the risk disclosed to whoever downloads the host app.
//     A future reader — an auditor, a customer, or a future pass on this
//     file — must be able to tell an accepted risk from a satisfied
//     condition; conflating the two here would erase that distinction at
//     its most load-bearing point. This waiver does NOT touch the
//     separate, live, per-host guest_isolation_missing check in Check()
//     below (backed by auditIsolation / winnet.Exec.AuditBase): FAILING
//     isolation (the rules are verifiably ABSENT on this machine right
//     now) stays a hard blocker, unconditionally, because that is live
//     exposure, not the risk the founder accepted. That check is untouched
//     by this change and must stay untouched — unverified is waived;
//     absent is not, and no ruling like this one waives it either.
//
// Net effect: conditions 1, 3, 4, and condition 2's gateway-peering half
// are what remain, and together they are the entire reason this still
// fires. 1/3/4 are one inseparable cluster (none is independently
// observable without the other two — you cannot test portproxy or
// SSH-readiness without a created, running guest); 2's remaining half needs
// a real gateway, which needs a real control-plane deployment reachable
// from a real Windows host, neither of which exists yet either. All of it
// describes FUNCTIONAL INCAPACITY — a host that passes every other check,
// including a founder-waived isolation posture, still cannot actually
// serve a VM or be reached by a real gateway — which is a different
// question from the one the founder was asked, and his ruling does not
// resolve it. This stays a standing, unconditional append rather than a
// live per-host check: there is no runtime signal for "has any Windows
// host, anywhere, ever completed a VM lifecycle or been peered by a real
// gateway" — that is a project-wide historical fact, not per-machine
// state, so it can only be retired by a future code change once a real run
// on capable, elevated hardware against a real gateway (M4A-0) actually
// proves it, never by anything observable on a given host at preflight
// time.
const VirtBackendMissing = "winpreflight: virt_backend_missing: Windows VM lifecycle has never been completed live, and no real NodeHive gateway has ever programmed a peer for a real Windows host — no proven Hyper-V create/start/stop/destroy, no live end-to-end portproxy TCP connection, no successful SSH-ready guest, no real gateway-peered tunnel (the local tunnel mechanism is proven; the gateway side of it is not). Not a per-host defect: holds regardless of this machine's own hardware, and clears only once a real run completes the full lifecycle, including real gateway registration, on capable, elevated hardware"

// Errors maps a gpudetect readiness onto preflight_errors entries. Pure.
// READY contributes nothing; NEEDS_SETUP/REJECT contribute one entry per
// blocker (stable, greppable codes).
func Errors(r gpudetect.Readiness) []string {
	var out []string
	for _, b := range r.Blockers {
		out = append(out, fmt.Sprintf("winpreflight: %s: %s", b.Code, b.Detail))
	}
	return out
}

// StateDirWritable verifies the agent can persist state (journal, identity).
func StateDirWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	probe := filepath.Join(dir, ".preflight-probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return err
	}
	return os.Remove(probe)
}
