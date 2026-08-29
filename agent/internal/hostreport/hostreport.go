// Package hostreport is the stable, machine-readable façade over gpudetect's
// compatibility verdict. It is the single source of the JSON shape consumed by
// every surface that shows "can this PC host?": the nodehive-hostapp UI, the
// `nodehive-hostcheck --json` engine the Electron desktop app embeds, and any
// future caller. Keeping it here (not in a command's package main) is what lets
// those surfaces share one definition instead of drifting copies.
package hostreport

import (
	"context"

	"nodehive/agent/internal/gpudetect"
	"nodehive/agent/internal/wgwin"
)

// View is the JSON shape the UI (and --json) consume. It is a stable façade over
// gpudetect's types so callers never depend on internal field layout, and so each
// machine-readable code carries a human-readable fix label + action.
type View struct {
	Verdict      gpudetect.Verdict `json:"verdict"`       // READY | NEEDS_SETUP | REJECT
	VerdictLabel string            `json:"verdict_label"` // friendly one-liner
	CollectError string            `json:"collect_error,omitempty"`

	Host     HostView    `json:"host"`
	Adapters []GPUView   `json:"adapters"`
	Blockers []BlockView `json:"blockers"`
	Notes    []string    `json:"notes"`
}

type HostView struct {
	Edition        string `json:"edition"`
	HyperVCapable  bool   `json:"hyperv_capable"`
	HyperVEnabled  bool   `json:"hyperv_enabled"`
	Virtualization bool   `json:"virtualization_enabled"`
	IOMMUKnown     bool   `json:"iommu_known"`
	IOMMUActive    bool   `json:"iommu_active"`
}

type GPUView struct {
	Vendor        string `json:"vendor"`
	Model         string `json:"model"`
	Brand         string `json:"brand,omitempty"`
	VRAMMB        int    `json:"vram_mb"`
	DriverVersion string `json:"driver_version,omitempty"`
	CUDAVersion   string `json:"cuda_version,omitempty"`
	Integrated    bool   `json:"integrated"`
	DDAAssignable bool   `json:"dda_assignable"`
	Kind          string `json:"kind"` // "discrete" | "integrated"
}

type BlockView struct {
	Code     string   `json:"code"`
	Fix      string   `json:"fix"`       // machine fix kind
	FixLabel string   `json:"fix_label"` // human category
	Detail   string   `json:"detail"`
	Steps    []string `json:"steps"` // ordered "how to get ready" for this blocker
}

// fixLabels maps a FixKind to a friendly category shown on each setup step.
var fixLabels = map[gpudetect.FixKind]string{
	gpudetect.FixBIOS:     "BIOS setting",
	gpudetect.FixSoftware: "One-click setup",
	gpudetect.FixUpgrade:  "Windows upgrade",
	gpudetect.FixHardware: "Display fallback",
	gpudetect.FixAttempt:  "Experimental — may not succeed",
	gpudetect.FixNone:     "Not supported on this machine",
}

// Run performs the read-only collection + evaluation and returns the View.
func Run(ctx context.Context) View {
	var v View
	h, err := gpudetect.Collect(ctx)
	if err != nil {
		v.CollectError = err.Error()
	}
	r := gpudetect.Evaluate(h)

	v.Verdict = r.Verdict
	v.VerdictLabel = VerdictLabel(r.Verdict)
	v.Host = HostView{
		Edition:        h.Edition,
		HyperVCapable:  h.HyperVCapable,
		HyperVEnabled:  h.HyperVEnabled,
		Virtualization: h.VirtFirmwareEnabled,
		IOMMUKnown:     h.IOMMUKnown,
		IOMMUActive:    h.IOMMUActive,
	}
	for _, a := range h.Adapters {
		kind := "discrete"
		if a.Integrated {
			kind = "integrated"
		}
		v.Adapters = append(v.Adapters, GPUView{
			Vendor:        string(a.Vendor),
			Model:         a.Model,
			Brand:         a.Brand,
			VRAMMB:        a.DedicatedVRAMMB,
			DriverVersion: a.DriverVersion,
			CUDAVersion:   a.CUDAVersion,
			Integrated:    a.Integrated,
			DDAAssignable: a.DDAAssignable,
			Kind:          kind,
		})
	}
	for _, b := range r.Blockers {
		v.Blockers = append(v.Blockers, BlockView{
			Code:     b.Code,
			Fix:      string(b.Fix),
			FixLabel: fixLabels[b.Fix],
			Detail:   b.Detail,
			Steps:    b.Steps,
		})
	}
	v.Notes = r.Notes

	// WGWIN-2: the founder accepted a second install (WireGuard for Windows)
	// in exchange for not redistributing a GPLv2 binary. The cost of that
	// tradeoff is paid entirely at the moment a host discovers the
	// dependency is missing, so it gets the same "guided fix" treatment as
	// a GPU blocker — a specific, remedy-carrying entry the existing UI
	// already renders generically, not a separate code path.
	if found, _ := wgwin.DetectInstalled(nil); !found {
		v.Blockers = append(v.Blockers, BlockView{
			Code: "wgwin_not_installed", Fix: string(gpudetect.FixSoftware),
			FixLabel: fixLabels[gpudetect.FixSoftware],
			Detail:   wgwin.MissingMessage,
			Steps:    []string{"Download WireGuard for Windows from wireguard.com/install", "Run the installer", "Re-run this check"},
		})
	}

	// If the Hyper-V feature probe could not read state (typically because the
	// caller is not elevated), say so rather than implying a hard "no".
	if !h.HyperVCapable {
		// edition genuinely can't; no elevation note needed.
	} else if !h.IOMMUKnown {
		v.Notes = append(v.Notes,
			"For a definitive Hyper-V/IOMMU reading, run this app as Administrator.")
	}
	return v
}

// VerdictLabel is the friendly one-liner for a verdict.
func VerdictLabel(v gpudetect.Verdict) string {
	switch v {
	case gpudetect.Ready:
		return "This machine can serve NodeHive GPU instances."
	case gpudetect.NeedsSetup:
		return "Almost there — a few guided fixes and this machine is ready."
	default:
		return "This machine can't serve GPU instances as configured."
	}
}

// ExitCode maps a verdict to the process exit convention shared by the CLIs:
// READY=0, NEEDS_SETUP=2, REJECT=3.
func ExitCode(v gpudetect.Verdict) int {
	switch v {
	case gpudetect.Ready:
		return 0
	case gpudetect.NeedsSetup:
		return 2
	default:
		return 3
	}
}
