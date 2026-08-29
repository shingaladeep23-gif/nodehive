// Package wgwin is the Windows WireGuard tunnel (WGWIN-1) — the missing
// foundation under winnet (Kelly's wgwin-brief.md §0a: winnet.Exec.HostIP()
// resolves the "wg0" interface's address and every portproxy DNAT rule binds
// to it, so nothing in the already-shipped Windows networking layer can
// function without this package).
//
// Pure + OS-agnostic (no build tag): config rendering and the handshake
// stall/debounce/sentinel state machine are unit-tested on any OS, exactly
// like winnet.go/hvshim.go's command builders. tunnel_windows.go is the
// //go:build windows exec layer — keypair generation + DPAPI persistence,
// which is real and fully working (WireGuard keys are plain X25519
// keypairs; no driver or DLL is needed to generate or hold one), plus the
// seam over the embeddable-dll-service tunnel lifecycle itself.
//
// Deliberately does NOT touch agent/internal/wgwatch (the Linux-shared,
// no-build-tag watchdog) even though Kelly's brief recommends eventually
// refactoring the two into one shared helper — that package is depended on
// by agent_linux.go and touching it falls outside "Windows surfaces only".
// HandshakeMonitor below duplicates wgwatch's stall/debounce/sentinel
// semantics deliberately verbatim (same -1/1<<20 sentinel, same 180s
// threshold, same once-per-stall debounce) rather than sharing code with
// it, so the two cannot silently diverge even though they're not the same
// function. A future consolidation is recommended, not done here.
package wgwin

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// ---- WireGuard-for-Windows detection (WGWIN-2) ----
//
// Deliberately cross-platform (no build tag), unlike the rest of this
// package's Windows-specific tunnel machinery: os.Stat needs no Windows API
// to check a Windows-style path, and hostreport.go (the host-app UI /
// nodehive-hostcheck façade both surfaces consume) has no build tag either
// — it must compile everywhere gpudetect does. Keeping DetectInstalled here
// rather than behind //go:build windows is what makes that possible.

// installPath is the well-known WireGuard for Windows MSI install location.
// Checked directly via os.Stat (nodehived runs on the host itself — no need
// to shell out for a same-machine file check). WireGuard for Windows is
// 64-bit only; there is no "%ProgramFiles(x86)%" case to also check.
const installPath = `C:\Program Files\WireGuard\wireguard.exe`

// DetectInstalled reports whether WireGuard for Windows is present, and its
// path if so. statFunc defaults to os.Stat; injectable for tests. Presence
// of the binary is the check — not a version string, not a registry key
// (both rot: a version check breaks on every WireGuard release, a registry
// heuristic breaks the moment their installer changes key names). The
// functional proof that it actually WORKS is ExeService.Install's own
// /installtunnelservice call, whose failure is surfaced with the real
// stderr, not guessed at twice.
func DetectInstalled(statFunc func(string) (os.FileInfo, error)) (found bool, path string) {
	if statFunc == nil {
		statFunc = os.Stat
	}
	if _, err := statFunc(installPath); err == nil {
		return true, installPath
	}
	return false, ""
}

// MissingMessage is the exact, remedy-carrying string surfaced in preflight
// and in the host app UI (WGWIN-2 — "a message that names the hash and the
// remedy cannot rot back into 'attestation failed'", Jim's rule from the
// attestation work, applied here to a missing dependency instead of a
// missing hash).
const MissingMessage = "WireGuard for Windows is not installed — download it from https://www.wireguard.com/install/ and rerun"

// Params is everything needed to render one peer's wg-quick-format config —
// the Windows analogue of agent/installer/wg0.conf.tmpl, sourced from
// wire.TunnelParams (WIN-1, already landed) instead of an installer
// template. Deliberately decoupled from the wire package, matching how
// winnet/hvshim never import it either: the caller (agent_windows.go) does
// the translation and is responsible for calling wire.ValidateAllowedIPs
// before this ever sees a value — RenderConfig trusts its input.
type Params struct {
	PrivateKey string // base64, this host's own — never logged
	Address    string // bare IP, "10.77.0.2" (wire.TunnelParams.WGIP)
	PrefixLen  int
	MTU        int

	GatewayPubkey        string
	GatewayEndpoint      string
	AllowedIPs           string // single validated /32 — see wire.ValidateAllowedIPs
	PersistentKeepaliveS int
}

// RenderConfig renders the wg-quick-format text WireGuard for Windows
// consumes unchanged (brief §1.4) — same shape as wg0.conf.tmpl, sourced
// differently. Deterministic (needed for a clean diff-and-rewrite on
// Configure, and for golden-testing).
func RenderConfig(p Params) string {
	var b strings.Builder
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "PrivateKey = %s\n", p.PrivateKey)
	fmt.Fprintf(&b, "Address = %s/%d\n", p.Address, p.PrefixLen)
	if p.MTU > 0 {
		fmt.Fprintf(&b, "MTU = %d\n", p.MTU)
	}
	b.WriteString("\n[Peer]\n")
	fmt.Fprintf(&b, "PublicKey = %s\n", p.GatewayPubkey)
	fmt.Fprintf(&b, "Endpoint = %s\n", p.GatewayEndpoint)
	fmt.Fprintf(&b, "AllowedIPs = %s\n", p.AllowedIPs)
	if p.PersistentKeepaliveS > 0 {
		fmt.Fprintf(&b, "PersistentKeepalive = %d\n", p.PersistentKeepaliveS)
	}
	return b.String()
}

// ---- handshake stall/debounce/sentinel (wgwatch semantics, ported) ----

// stallThreshold and pollInterval match wgwatch.go's constants exactly
// (180s / 60s) — corroborated by external WireGuard disconnect-detection
// research (Kelly's brief §1.4 footnote), not a NodeHive-specific choice.
const (
	stallThreshold = 180 * time.Second
	PollInterval   = 60 * time.Second
	// NeverHandshakedSentinel is wgwatch.AgeSeconds()'s externally-reported
	// value for "no handshake observed yet" — ported verbatim so an
	// un-tunnelled or freshly-bounced Windows host is honestly unreachable
	// under R-17 rather than accidentally looking fresh. Must never change
	// independently of wgwatch's own sentinel.
	NeverHandshakedSentinel = 1 << 20
)

// HandshakeMonitor is the pure state machine behind wgwatch's Tick(): given
// each poll's observed latest-handshake time, it tracks age and decides
// whether a bounce is due, exactly once per stall. The exec layer
// (tunnel_windows.go) supplies the observation and acts on ShouldBounce();
// this type does no I/O so it is unit-tested without a tunnel, a service,
// or Windows at all.
type HandshakeMonitor struct {
	Now func() time.Time // defaults to time.Now if nil

	age          atomic.Int64 // seconds since epoch delta; -1 = unknown, mirrors wgwatch.Watcher.age
	bouncedStall atomic.Bool
	initOnce     atomic.Bool // guards the -1 zero-value fixup below
}

// init lazily sets age to -1 on first touch — atomic.Int64's real zero value
// is 0, which would otherwise misreport "just handshaked" for a monitor
// whose Observe has genuinely never run (e.g. Tick() returning early with no
// HandshakeSource wired). Mirrors wgwatch.New() explicitly calling
// `w.age.Store(-1)`; done lazily here (rather than requiring a constructor)
// so `var m HandshakeMonitor`/an embedded zero value both behave correctly
// with no extra step for callers to forget.
func (m *HandshakeMonitor) init() {
	if m.initOnce.CompareAndSwap(false, true) {
		m.age.Store(-1)
	}
}

func (m *HandshakeMonitor) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// AgeSeconds mirrors wgwatch.Watcher.AgeSeconds() exactly: -1 internally
// reports as NeverHandshakedSentinel externally.
func (m *HandshakeMonitor) AgeSeconds() int {
	m.init()
	a := m.age.Load()
	if a < 0 {
		return NeverHandshakedSentinel
	}
	return int(a)
}

// Observe records one poll's result. latestHandshake zero-value means
// "never" (mirrors wgwatch's `ts == 0` case from `wg show`'s unix-seconds
// column). Returns whether a bounce is due right now — exactly once per
// stall, debounced, re-armed automatically on recovery — so the exec layer
// only has to act on the return value, never manage the debounce itself.
func (m *HandshakeMonitor) Observe(latestHandshake time.Time) (shouldBounce bool) {
	m.init()
	if latestHandshake.IsZero() {
		m.age.Store(-1)
	} else {
		m.age.Store(int64(m.now().Sub(latestHandshake).Seconds()))
	}
	ageS := m.AgeSeconds()
	if time.Duration(ageS)*time.Second > stallThreshold {
		return m.bouncedStall.CompareAndSwap(false, true)
	}
	m.bouncedStall.Store(false) // healthy again: re-arm
	return false
}
