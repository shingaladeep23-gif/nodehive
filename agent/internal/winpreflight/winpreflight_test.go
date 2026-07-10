package winpreflight

import (
	"strings"
	"testing"

	"nodehive/agent/internal/gpudetect"
)

// READY hosts contribute no readiness entries; blockers map 1:1 with stable
// greppable codes. Pure — runs in CI on any OS.
func TestErrorsMapping(t *testing.T) {
	if got := Errors(gpudetect.Readiness{Verdict: gpudetect.Ready}); len(got) != 0 {
		t.Fatalf("READY must contribute no preflight errors, got %v", got)
	}
	r := gpudetect.Readiness{
		Verdict: gpudetect.NeedsSetup,
		Blockers: []gpudetect.Blocker{
			{Code: "hyperv_not_enabled", Detail: "Hyper-V is available but not enabled"},
			{Code: "virtualization_disabled", Detail: "VT-x/SVM disabled in firmware"},
		},
	}
	got := Errors(r)
	if len(got) != 2 {
		t.Fatalf("want 2 entries, got %v", got)
	}
	if !strings.HasPrefix(got[0], "winpreflight: hyperv_not_enabled: ") ||
		!strings.HasPrefix(got[1], "winpreflight: virtualization_disabled: ") {
		t.Fatalf("stable code prefixes violated: %v", got)
	}
}

func TestStateDirWritable(t *testing.T) {
	if err := StateDirWritable(t.TempDir()); err != nil {
		t.Fatalf("temp dir must be writable: %v", err)
	}
}
