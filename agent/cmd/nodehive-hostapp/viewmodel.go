package main

import (
	"context"

	"nodehive/agent/internal/gpudetect"
)

// view is the JSON shape the UI (and --json) consume. It is a stable façade over
// gpudetect's types so the frontend never depends on internal field layout, and
// so each machine-readable code carries a human-readable fix label + action.
type view struct {
	Verdict      gpudetect.Verdict `json:"verdict"`       // READY | NEEDS_SETUP | REJECT
	VerdictLabel string            `json:"verdict_label"` // friendly one-liner
	CollectError string            `json:"collect_error,omitempty"`

	Host     hostView    `json:"host"`
	Adapters []gpuView   `json:"adapters"`
	Blockers []blockView `json:"blockers"`
	Notes    []string    `json:"notes"`
}

type hostView struct {
	Edition        string `json:"edition"`
	HyperVCapable  bool   `json:"hyperv_capable"`
	HyperVEnabled  bool   `json:"hyperv_enabled"`
	Virtualization bool   `json:"virtualization_enabled"`
	IOMMUKnown     bool   `json:"iommu_known"`
	IOMMUActive    bool   `json:"iommu_active"`
}

type gpuView struct {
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

type blockView struct {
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

func runCheck(ctx context.Context) view {
	var v view
	h, err := gpudetect.Collect(ctx)
	if err != nil {
		v.CollectError = err.Error()
	}
	r := gpudetect.Evaluate(h)

	v.Verdict = r.Verdict
	v.VerdictLabel = verdictLabel(r.Verdict)
	v.Host = hostView{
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
		v.Adapters = append(v.Adapters, gpuView{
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
		v.Blockers = append(v.Blockers, blockView{
			Code:     b.Code,
			Fix:      string(b.Fix),
			FixLabel: fixLabels[b.Fix],
			Detail:   b.Detail,
			Steps:    b.Steps,
		})
	}
	v.Notes = r.Notes

	// If the Hyper-V feature probe could not read state (typically because the app
	// is not elevated), say so rather than implying a hard "no".
	if !h.HyperVCapable {
		// edition genuinely can't; no elevation note needed.
	} else if !h.IOMMUKnown {
		v.Notes = append(v.Notes,
			"For a definitive Hyper-V/IOMMU reading, run this app as Administrator.")
	}
	return v
}

func verdictLabel(v gpudetect.Verdict) string {
	switch v {
	case gpudetect.Ready:
		return "This machine can serve NodeHive GPU instances."
	case gpudetect.NeedsSetup:
		return "Almost there — a few guided fixes and this machine is ready."
	default:
		return "This machine can't serve GPU instances as configured."
	}
}
