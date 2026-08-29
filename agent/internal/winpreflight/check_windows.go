//go:build windows

package winpreflight

import (
	"context"
	"fmt"

	"nodehive/agent/internal/gpudetect"
	"nodehive/agent/internal/wgwin"
)

// Check is the heartbeat.Sources.Preflight source on Windows: live gpudetect
// readiness + state-dir writability + guest-isolation verification
// (SEC-WIN-1) + WireGuard-for-Windows dependency detection (WGWIN-2) + the
// standing M4A-0 VM-lifecycle/gateway-peering blocker. Never returns nil for
// a healthy host — VirtBackendMissing is always present until a real
// Windows VM lifecycle AND a real gateway-peered tunnel are both proven
// live (see the constant's own doc for the condition-by-condition account:
// what's fully unproven, and what's only half-retired by WGWIN-4/5's
// loopback-only test). guest_isolation_missing below is a SEPARATE, live,
// per-host condition — WIN-OPEN-1 (2026-08-27) is a founder WAIVER of the
// requirement that isolation be proven working before this blocker can
// drop it, not a claim that isolation IS working, and it does not touch
// this check at all: a FAILING result here (rules verifiably ABSENT right
// now) still blocks, unconditionally. Do not read the waiver as license to
// soften the check below.
//
// auditIsolation is winnet.Exec.AuditBase — a real, live-checked condition,
// not a hardcoded literal: pass nil only in contexts (tests, dev) that don't
// have a firewall to check.
//
// WireGuard-for-Windows detection is called directly (wgwin.DetectInstalled
// with its default os.Stat), not injected — same pattern as gpudetect.Collect
// just above it. This is its own conditional preflight entry
// (winpreflight: wgwin_not_installed), not folded into VirtBackendMissing,
// so a host operator sees the specific, remedy-carrying message
// (wgwin.MissingMessage) rather than a generic "virt backend missing" that
// gives them nothing to act on.
func Check(ctx context.Context, stateDir string, auditIsolation func(context.Context) error) []string {
	var errs []string
	h, err := gpudetect.Collect(ctx)
	if err != nil {
		errs = append(errs, fmt.Sprintf("winpreflight: gpudetect_failed: %v", err))
	} else {
		errs = append(errs, Errors(gpudetect.Evaluate(h))...)
	}
	if err := StateDirWritable(stateDir); err != nil {
		errs = append(errs, fmt.Sprintf("winpreflight: state_dir_unwritable: %v", err))
	}
	if auditIsolation != nil {
		if err := auditIsolation(ctx); err != nil {
			errs = append(errs, fmt.Sprintf("winpreflight: guest_isolation_missing: %v", err))
		}
	}
	if found, _ := wgwin.DetectInstalled(nil); !found {
		errs = append(errs, "winpreflight: wgwin_not_installed: "+wgwin.MissingMessage)
	}
	return append(errs, VirtBackendMissing)
}
