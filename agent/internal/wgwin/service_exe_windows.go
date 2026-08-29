//go:build windows

package wgwin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nodehive/agent/internal/run"
)

// WGWIN-2: the founder ruled (B) — hosts install WireGuard for Windows
// themselves, rather than NodeHive redistributing tunnel.dll/wireguard.dll
// (WGWIN-1's embeddable-dll-service path, which this supersedes as the
// Service implementation actually wired in — see agent_windows.go). This
// resolves the GPLv2 redistribution question by removing the redistribution
// entirely: DO NOT commit or embed a WireGuard binary anywhere in this repo
// or any release/installer manifest. The tradeoff, paid once, up front, at
// detection time: a consumer's Windows host needs a second install this
// product otherwise avoids (nodehive-hostapp/README.md's one-download
// promise) — DetectInstalled (wgwin.go — cross-platform on purpose, see its
// doc) and its preflight/hostreport wiring exist to make that one moment as
// clear as possible, not to hide it.

// ExeService implements TunnelService by shelling out to the installed
// wireguard.exe, exactly as Kelly's brief's Option B: `/installtunnelservice
// <conf>` and `/uninstalltunnelservice <name>`. wireguard.exe derives the
// service name (WireGuardTunnel$<name>) from the config file's own base
// name — Tunnel.Configure already names it `<iface>.conf`
// (tunnel_windows.go), so the resulting service name matches serviceName()
// automatically; Install cross-checks this rather than trusting it silently.
//
// wireguard.exe also owns copying the config into its own
// %ProgramFiles%\WireGuard\Data\Configurations\ and DPAPI-encrypting it
// there (Kelly's brief §2, Option B) — ExeService does not duplicate that;
// the plaintext conf this package writes under StateDir is a source file
// wireguard.exe consumes once at install time, not the credential store.
type ExeService struct {
	Run     run.Runner
	ExePath string // installPath by default; injectable for tests

	// VerifyRetries/VerifyDelay control Uninstall's retry-and-verify loop
	// (WGWIN-6). Live finding, not a guess: ops/live/wgwin-live-2026-08-27-
	// wgwin4.md observed `/uninstalltunnelservice` return exit 0 (err=nil)
	// WITHOUT actually removing the service when invoked within ~2.6s of
	// installing it — a real service was left RUNNING on the machine with
	// no error to detect it. Defaults (8 attempts / 2s apart) are exactly
	// what cleared that real no-op live, within one extra attempt.
	// Injectable so tests don't sleep for real.
	VerifyRetries int
	VerifyDelay   time.Duration
}

func (s *ExeService) exePath() string {
	if s.ExePath != "" {
		return s.ExePath
	}
	return installPath
}

func (s *ExeService) verifyRetries() int {
	if s.VerifyRetries > 0 {
		return s.VerifyRetries
	}
	return 8
}

func (s *ExeService) verifyDelay() time.Duration {
	if s.VerifyDelay > 0 {
		return s.VerifyDelay
	}
	return 2 * time.Second
}

// ErrNotInstalled is returned by Install/Uninstall when wireguard.exe isn't
// where DetectInstalled expects it — distinct from a real /installtunnel-
// service failure (bad config, permission, driver problem) so the caller
// can surface MissingMessage specifically rather than a generic exec error.
var ErrNotInstalled = errors.New("wgwin: " + MissingMessage)

func (s *ExeService) Install(ctx context.Context, serviceName, confPath string) error {
	wantTunnel := strings.TrimPrefix(serviceName, "WireGuardTunnel$")
	gotTunnel := strings.TrimSuffix(baseName(confPath), ".conf")
	if wantTunnel != gotTunnel {
		return fmt.Errorf("wgwin: config basename %q won't produce service %q — wireguard.exe names the service from the conf filename", gotTunnel, serviceName)
	}
	if _, err := os.Stat(s.exePath()); err != nil {
		return ErrNotInstalled
	}
	out, _, err := s.Run(ctx, s.exePath(), "/installtunnelservice", confPath)
	if err != nil {
		return fmt.Errorf("wgwin: installtunnelservice: %w (%s)", err, strings.TrimSpace(out))
	}
	return nil
}

// Uninstall shells to `/uninstalltunnelservice` and then VERIFIES the
// service is actually gone via `sc.exe query` (the same check proven live
// against real output in ops/live/wgwin-live-2026-08-27-wgwin4.md and
// ops/live/wgwin-live-2026-08-26.md — reused rather than reinvented) before
// ever reporting success. This exists because a bare `err == nil` from the
// uninstall call is not trustworthy (see VerifyRetries' doc): WGWIN-6 is
// this exact fix, motivated by Tick's stall-bounce path (tunnel_windows.go)
// calling Uninstall to recover a stalled tunnel — if Uninstall can silently
// no-op, the bounce reports success while changing nothing, and the tunnel
// stays exactly as stalled as it was, forever, on every host.
//
// Every attempt re-runs BOTH the uninstall call and the verification query,
// regardless of whether the uninstall call itself errored — a live-observed
// case (a second uninstall attempt against an already-removed service)
// returns a real command error ("service does not exist") on a system that
// is actually already in the desired state, so the command's own error is
// not the signal to act on; the query is.
func (s *ExeService) Uninstall(ctx context.Context, serviceName string) error {
	tunnelName := strings.TrimPrefix(serviceName, "WireGuardTunnel$")
	if _, err := os.Stat(s.exePath()); err != nil {
		return ErrNotInstalled
	}

	retries, delay := s.verifyRetries(), s.verifyDelay()
	var lastOut string
	var lastCmdErr error
	for attempt := 1; attempt <= retries; attempt++ {
		out, _, err := s.Run(ctx, s.exePath(), "/uninstalltunnelservice", tunnelName)
		lastOut, lastCmdErr = out, err

		if gone, verified := s.verifyGone(ctx, serviceName); verified && gone {
			return nil
		}
		if attempt < retries {
			time.Sleep(delay)
		}
	}
	if lastCmdErr != nil {
		return fmt.Errorf("wgwin: uninstalltunnelservice: %s still installed (or unverifiable) after %d attempts: %w (%s)",
			serviceName, retries, lastCmdErr, strings.TrimSpace(lastOut))
	}
	return fmt.Errorf("wgwin: uninstalltunnelservice: %s still installed (or unverifiable) after %d attempts", serviceName, retries)
}

// verifyGone queries `sc.exe query <serviceName>` — the exact mechanism the
// WGWIN-4 live run used to catch Uninstall's real no-op, reused here rather
// than a second invented check. Returns (gone, verified): verified is false
// when the answer is genuinely unknown (e.g. sc.exe itself failed for an
// unrelated reason — access denied, sc.exe missing) so a caller can never
// mistake "couldn't check" for "confirmed removed". `sc.exe query` exits 0
// and echoes "SERVICE_NAME:" back when a service exists (running or not);
// it exits non-zero with a "does not exist" message (error 1060, observed
// live in both wgwin-live-2026-08-2{6,7} reports) when it doesn't.
func (s *ExeService) verifyGone(ctx context.Context, serviceName string) (gone, verified bool) {
	out, _, err := s.Run(ctx, "sc.exe", "query", serviceName)
	if err == nil {
		return !strings.Contains(out, "SERVICE_NAME"), true
	}
	if strings.Contains(out, "1060") || strings.Contains(strings.ToLower(out), "does not exist") {
		return true, true
	}
	return false, false
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// wgExePath derives wg.exe's path from wireguard.exe's own directory rather
// than hardcoding a second constant — the WireGuard for Windows installer
// places both binaries side by side (confirmed live:
// ops/live/wgwin-live-2026-08-26.md ran 'C:\Program Files\WireGuard\wg.exe'
// against the same install whose wireguard.exe sits at installPath).
// Deriving from exePath() means an ExePath override in tests carries wg.exe
// along with it for free.
func (s *ExeService) wgExePath() string {
	return filepath.Join(filepath.Dir(s.exePath()), "wg.exe")
}

// LatestHandshake implements the unexported handshakeQuerier seam
// (tunnel_windows.go's Tick) by shelling out to wg.exe, exactly the
// mechanism WGWIN-5's dispatch confirmed needs no elevation:
// `wg.exe show <iface> latest-handshakes`, observed live and non-elevated
// against a genuine install returning clean structured output/errors
// (ops/live/wgwin-live-2026-08-26.md rung 3).
//
// Deliberately no separate os.Stat/ErrNotInstalled pre-check the way
// Install/Uninstall have (that distinction exists there so preflight can
// give a friendlier "not installed" message; Tick's caller here only ever
// does "err != nil: skip this round" regardless of error shape). Matches
// wgwatch.Tick's own shape exactly (agent/internal/wgwatch/wgwatch.go) —
// call, and let a real exec error (missing binary, missing interface alike)
// surface as-is. Real captured case from that live session: an absent
// tunnel interface fails the command for real (exit 1, "Unable to access
// interface: No such file or directory").
func (s *ExeService) LatestHandshake(ctx context.Context, iface string) (time.Time, error) {
	out, _, err := s.Run(ctx, s.wgExePath(), "show", iface, "latest-handshakes")
	if err != nil {
		return time.Time{}, fmt.Errorf("wgwin: wg show latest-handshakes: %w", err)
	}
	return parseLatestHandshakes(out), nil
}

// parseLatestHandshakes parses `wg show <iface> latest-handshakes` output:
// one "<peer-pubkey>\t<unix-seconds>" line per configured peer (0 = never),
// ported verbatim from wgwatch.Tick's parsing loop
// (agent/internal/wgwatch/wgwatch.go) rather than shared with it — see this
// package's doc for why the two are kept deliberately separate. The Linux
// wg CLI and Windows wg.exe are built from the same wireguard-tools source
// and document identical `show` output (wg(8)), which is what justifies
// reusing this shape here.
//
// HONESTY NOTE, updated by WGWIN-4: at the time this was written (WGWIN-5),
// the success path (a real handshake line) had never been observed on
// Windows — no session had elevation to install a live tunnel service. A
// later elevation window (ops/live/wgwin-live-2026-08-27-wgwin4.md) closed
// that gap for real: two real loopback tunnels were installed, a genuine
// two-way handshake occurred, and this exact function parsed the genuine
// `wg.exe show` output correctly with ZERO code changes needed. The
// success path is now LIVE-VERIFIED, not just fixture-tested — the unit
// test in service_exe_windows_test.go still uses a built fixture (fast,
// deterministic, no elevation needed for routine `go test`), but that
// fixture's format has since been independently confirmed to match a real
// captured handshake line.
func parseLatestHandshakes(out string) time.Time {
	var newest int64
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		ts, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		if ts > newest {
			newest = ts
		}
	}
	if newest == 0 {
		return time.Time{}
	}
	return time.Unix(newest, 0)
}
