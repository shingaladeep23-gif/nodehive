// Package winpreflight is the Windows preflight.Checker analogue (M4A-1): it
// turns the gpudetect readiness verdict + local host checks into the
// preflight_errors[] strings that ride every heartbeat. Any entry blocks the
// Host Go-Live Gate (HA-Q1), exactly like Linux preflight — so an M4A-1 node
// is structurally DRAINING-only: the virt_backend_missing entry is emitted
// unconditionally until hvshim ships (M4A-2).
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

// VirtBackendMissing is the standing M4A-1 blocker (the Windows analogue of
// the Linux DevNoPassthrough posture): no VM lifecycle until hvshim (M4A-2).
const VirtBackendMissing = "winpreflight: virt_backend_missing: VM lifecycle not implemented on Windows yet (M4A-2)"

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
