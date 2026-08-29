package hostreport

import (
	"context"
	"testing"

	"nodehive/agent/internal/wgwin"
)

// TestRunSurfacesWgwinBlockerConsistentlyWithDetectInstalled doesn't
// hardcode this machine's WireGuard-installed state (that's a real fact
// about whatever box runs this test, not something to assume) — it asserts
// Run()'s blocker list agrees with what wgwin.DetectInstalled itself
// reports, so a future change that silently stops calling DetectInstalled
// (or calls it inconsistently) fails this test on any machine, either way.
func TestRunSurfacesWgwinBlockerConsistentlyWithDetectInstalled(t *testing.T) {
	installed, _ := wgwin.DetectInstalled(nil)
	v := Run(context.Background())

	found := false
	for _, b := range v.Blockers {
		if b.Code == "wgwin_not_installed" {
			found = true
			if b.Detail != wgwin.MissingMessage {
				t.Errorf("blocker detail must be the exact remedy-carrying message, got %q", b.Detail)
			}
			if len(b.Steps) == 0 {
				t.Error("wgwin_not_installed blocker must carry remediation steps, not just a detail string")
			}
		}
	}
	if installed && found {
		t.Error("WireGuard is installed on this machine but Run() still reported it missing")
	}
	if !installed && !found {
		t.Error("WireGuard is NOT installed on this machine but Run() didn't surface the blocker")
	}
}
