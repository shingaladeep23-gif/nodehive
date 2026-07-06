// Package gpudetect discovers a Windows host's GPUs and capabilities and decides
// whether the host can serve the NodeHive product: a whole, dedicated GPU passed
// into a guest VM via Hyper-V DDA (the Windows analogue of Linux VFIO). It is
// shell-first and dependency-free — the parsing + decision logic here is pure Go
// and unit-tested cross-platform; live collection is Windows-only (collect_windows.go).
//
// M4A first coding package. The readiness verdict feeds winpreflight + the
// /agent/register GPU enumeration; the same code backs the standalone
// nodehive-hostcheck diagnostic.
package gpudetect

import "strings"

type Vendor string

const (
	VendorNVIDIA  Vendor = "NVIDIA"
	VendorAMD     Vendor = "AMD"
	VendorIntel   Vendor = "Intel"
	VendorUnknown Vendor = "Unknown"
)

// Adapter is one normalized GPU.
type Adapter struct {
	Vendor          Vendor
	Model           string
	Brand           string // NVIDIA product_brand (GeForce|Quadro|RTX|Tesla|NVIDIA) — the DDA signal
	PCILocationPath string // normalized 0000:bb:dd.f (the DDA dismount key)
	DedicatedVRAMMB int
	DriverVersion   string
	CUDAVersion     string
	ComputeCap      string // best-effort, e.g. "6.1"
	MIGCapable      bool
	Integrated      bool // iGPU — the host-display fallback after a dGPU is passed through
	DDAAssignable   bool // listed by Get-VMHostAssignableDevice (proves IOMMU + DDA are live)
}

// HostInfo is the collected host state the verdict is computed from.
type HostInfo struct {
	Edition             string // raw OS caption
	HyperVCapable       bool   // edition supports the Hyper-V role (Pro/Enterprise/Education/Server)
	HyperVEnabled       bool   // Hyper-V feature currently enabled
	VirtFirmwareEnabled bool   // VT-x/SVM enabled in firmware
	IOMMUKnown          bool   // could IOMMU state be determined (only when Hyper-V is present)
	IOMMUActive         bool   // VT-d/AMD-Vi active (assignable devices enumerable)
	Adapters            []Adapter
}

type Verdict string

const (
	Ready      Verdict = "READY"       // serveable now
	NeedsSetup Verdict = "NEEDS_SETUP" // a guided fix (BIOS toggle / enable Hyper-V / Pro upgrade) gets there
	Reject     Verdict = "REJECT"      // not serveable without different hardware or an unsupported-GPU change
)

type FixKind string

const (
	FixBIOS     FixKind = "bios_toggle"     // one guided UEFI change
	FixSoftware FixKind = "software_guided" // installer can do it (enable Hyper-V; reboot)
	FixUpgrade  FixKind = "os_upgrade"      // buy/upgrade to Windows Pro
	FixHardware FixKind = "hardware"        // add a second/host GPU (or run headless)
	FixAttempt  FixKind = "attempt"         // experimental: unsupported GPU class; guided but may fail (Code 43)
	FixNone     FixKind = "none"            // no user action can help (no GPU to dedicate) — the only REJECT
)

type Blocker struct {
	Code   string
	Fix    FixKind
	Detail string
	Steps  []string // ordered, plain-English "how to get ready" for this blocker
}

type Readiness struct {
	Verdict  Verdict
	Blockers []Blocker
	Notes    []string
}

// GeForceDDASupported gates whether consumer GeForce cards count as DDA-capable.
// Default false: NVIDIA does not support GeForce DDA. M4A-0 spike 1 may flip this
// for a proven host profile, at which point the qualifying population jumps ~10x.
var GeForceDDASupported = false

// Evaluate computes the readiness verdict from collected host state. Pure.
//
// Verdict policy (founder directive 2026-07-04): favor guiding the host to
// readiness over dead-ends. The only REJECT is a machine with no discrete GPU to
// dedicate (FixNone) — nothing the user does short of new hardware can help.
// Every other gap (edition, Hyper-V, BIOS toggles, a host-display fallback, and
// the experimental consumer-GeForce path) is NEEDS_SETUP with ordered steps.
func Evaluate(h HostInfo) Readiness {
	var bl []Blocker
	var notes []string

	switch {
	case !h.HyperVCapable:
		bl = append(bl, blocker("edition_no_hyperv", FixUpgrade,
			"Windows edition has no Hyper-V (Home); upgrade to Pro/Enterprise/Education or Server"))
	case !h.HyperVEnabled:
		bl = append(bl, blocker("hyperv_not_enabled", FixSoftware,
			"Hyper-V is available but not enabled; the installer can enable it (one reboot)"))
	}

	if !h.VirtFirmwareEnabled {
		bl = append(bl, blocker("virtualization_disabled", FixBIOS,
			"CPU virtualization (VT-x/SVM) is disabled in firmware"))
	}
	if h.IOMMUKnown && !h.IOMMUActive {
		bl = append(bl, blocker("iommu_disabled", FixBIOS,
			"IOMMU (VT-d/AMD-Vi) is not active; required for DDA GPU passthrough"))
	} else if !h.IOMMUKnown {
		notes = append(notes, "IOMMU state unverified — enable Hyper-V, then re-check assignable devices")
	}

	var discrete, integrated, ddaGPUs, geForce int
	for _, a := range h.Adapters {
		if a.Integrated {
			integrated++
			continue
		}
		discrete++
		if adapterDDACapable(a) {
			ddaGPUs++
		}
		if a.Vendor == VendorNVIDIA && isGeForce(a.Brand, a.Model) && !GeForceDDASupported {
			geForce++
			notes = append(notes, "GPU "+a.Model+": GeForce — NVIDIA does not officially support GeForce passthrough (may fail with Code 43; pending M4A-0 verification)")
		}
		if a.DDAAssignable {
			notes = append(notes, "GPU "+a.Model+": currently DDA-assignable (IOMMU live)")
		}
	}
	switch {
	case discrete == 0:
		// Nothing to dedicate and no user action fixes it: the one honest REJECT.
		bl = append(bl, blocker("no_discrete_gpu", FixNone, "no discrete GPU found to pass through"))
	case ddaGPUs == 0 && geForce > 0:
		// Consumer GeForce: guided but experimental (unsupported class; may hit Code 43).
		bl = append(bl, blocker("no_dda_capable_gpu", FixAttempt,
			"only a consumer GeForce GPU was found; GeForce passthrough is unsupported by NVIDIA — you can attempt it, but a workstation/datacenter GPU is the supported path"))
	case ddaGPUs == 0:
		// A discrete non-GeForce GPU we can't yet vouch for (AMD/Intel/unknown): guided attempt.
		bl = append(bl, blocker("no_dda_capable_gpu", FixAttempt,
			"the discrete GPU is not a known DDA-supported model; you can attempt passthrough, but a workstation/datacenter GPU is the supported path"))
	}
	// Host must keep a usable GPU after a dGPU is dismounted for passthrough.
	if discrete == 1 && integrated == 0 {
		bl = append(bl, blocker("no_host_gpu_fallback", FixHardware,
			"single GPU with no iGPU; host needs a second GPU or to run headless"))
	}

	return Readiness{Verdict: verdictFor(bl), Blockers: bl, Notes: notes}
}

// blocker builds a Blocker and attaches its remediation steps (single source of
// truth shared by the CLI and the desktop app).
func blocker(code string, fix FixKind, detail string) Blocker {
	return Blocker{Code: code, Fix: fix, Detail: detail, Steps: remediationSteps[code]}
}

// remediationSteps: the ordered, plain-English "how to get this machine ready"
// for each blocker code. Kept honest — the GeForce path names the Code-43 risk.
var remediationSteps = map[string][]string{
	"edition_no_hyperv": {
		"Open Settings → System → Activation.",
		"Under \"Upgrade your edition of Windows\", choose to buy or enter a Windows Pro product key.",
		"Apply the upgrade to Windows 11/10 Pro (it will reboot).",
		"Re-run this check.",
	},
	"hyperv_not_enabled": {
		"Press Start, type \"Turn Windows features on or off\", open it.",
		"Tick \"Hyper-V\" (including all sub-items) and click OK.",
		"Reboot when prompted.",
		"Re-run this check. (The NodeHive installer can also enable this automatically.)",
	},
	"virtualization_disabled": {
		"Reboot and enter UEFI/BIOS (tap Del, F2, F10, or Esc at the maker's logo).",
		"In CPU/Advanced settings, enable \"Intel Virtualization Technology (VT-x)\" or, on AMD, \"SVM Mode\".",
		"Save & exit (usually F10) and let Windows boot.",
		"Re-run this check.",
	},
	"iommu_disabled": {
		"Reboot and enter UEFI/BIOS.",
		"Enable \"VT-d\" (Intel) or \"IOMMU / AMD-Vi\" (AMD) — often under Advanced, CPU, or Chipset.",
		"Save & exit and boot Windows.",
		"Re-run this check.",
	},
	"no_dda_capable_gpu": {
		"Heads-up: a consumer GeForce GPU is NOT officially supported for passthrough and may fail with \"Code 43\". This path is experimental.",
		"First complete any Windows Pro, Hyper-V, and BIOS steps listed above.",
		"Let the NodeHive installer dismount the GPU and attach it to the instance (it automates the DDA steps).",
		"Boot the instance and check the GPU. If it shows Code 43, this card can't be used — a workstation/datacenter GPU (RTX A-series, Quadro, Tesla) is the supported path.",
	},
	"no_host_gpu_fallback": {
		"When the GPU is dedicated to an instance, the host needs another way to show a display.",
		"Either run the host headless and manage it over Remote Desktop, OR add a second GPU / enable the CPU's integrated graphics for the host display.",
		"Re-run this check.",
	},
	"no_discrete_gpu": {
		"This machine has no discrete GPU to dedicate to an instance.",
		"On a desktop, add a supported discrete GPU (workstation/datacenter class recommended).",
		"A laptop or mini-PC with only integrated graphics cannot host GPU instances.",
	},
}

func adapterDDACapable(a Adapter) bool {
	if a.Integrated {
		return false
	}
	switch a.Vendor {
	case VendorNVIDIA:
		if isGeForce(a.Brand, a.Model) {
			return GeForceDDASupported
		}
		return true // Quadro / RTX-pro / Tesla / datacenter
	default:
		return false // AMD/Intel: conservative until validated (pro/datacenter only)
	}
}

// verdictFor: a FixNone blocker (no discrete GPU — no user action helps) → REJECT;
// any other blocker → NEEDS_SETUP; none → READY.
func verdictFor(bl []Blocker) Verdict {
	if len(bl) == 0 {
		return Ready
	}
	for _, b := range bl {
		if b.Fix == FixNone {
			return Reject
		}
	}
	return NeedsSetup
}

func isGeForce(brand, model string) bool {
	s := strings.ToLower(brand + " " + model)
	if strings.Contains(s, "quadro") || strings.Contains(s, "tesla") {
		return false
	}
	return strings.Contains(s, "geforce") || strings.Contains(s, "gtx")
}
