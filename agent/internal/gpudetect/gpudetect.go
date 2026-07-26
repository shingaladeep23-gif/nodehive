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
	MachineID           string // SMBIOS system UUID (upper-cased) — identifies one physical machine; used only by the dev testing allowlist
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
	FixAttempt  FixKind = "attempt"         // a discrete GPU we can't yet vouch for (non-NVIDIA); guided attempt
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

// GeForceDDASupported is a policy override that marks EVERY consumer GeForce card
// serve-ready up front, before the passthrough unlock has made it DDA-assignable.
//
// Consumer GeForce is a FIRST-CLASS SUPPORTED class — it is NodeHive's core supply
// (ordinary gaming desktops + laptops). NVIDIA vendor-unlocked GeForce inside VMs in
// driver 465+ (2021, the Code-43 anti-VM block is gone); our Linux golden image ships
// driver 550+, and on a Windows host the installer applies the standard consumer-GPU
// unlock (RmGpuVmMode). See design/execution/ceilings-to-yes.md (C2a/C2b). Default
// false does NOT mean "unsupported" — a fresh, not-yet-assignable GeForce simply gets
// the guided one-step `geforce_unlock` (NEEDS_SETUP), never a REJECT. Flip to true to
// call all GeForce ready up front once the passthrough proof (C1) is broadly settled.
var GeForceDDASupported = false

// Evaluate computes the readiness verdict from collected host state. Pure.
//
// Verdict policy (founder directive 2026-07-04): favor guiding the host to
// readiness over dead-ends. The only REJECT is a machine with no discrete GPU to
// dedicate (FixNone) — nothing the user does short of new hardware can help.
// Every other gap (edition, Hyper-V, BIOS toggles, a host-display fallback, and
// the one-step consumer-GeForce passthrough unlock) is NEEDS_SETUP with ordered
// steps. Consumer GeForce is supported supply — never rejected as "unsupported".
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

	// geForceOK: is a consumer GeForce treated as serve-ready on THIS host? True
	// under the general policy flag, or when this exact machine is on the dev
	// testing allowlist (a single-machine exception — never a class-wide "yes").
	// devHostAllowsGeForce is build-tag-gated: the inert stub (always false) in
	// default/production builds, entries only under `-tags dev_allowlist`.
	devAllowed := devHostAllowsGeForce(h.MachineID)
	geForceOK := GeForceDDASupported || devAllowed

	var discrete, integrated, ddaGPUs, geForceNeedsUnlock int
	for _, a := range h.Adapters {
		if a.Integrated {
			integrated++
			continue
		}
		discrete++
		isGeForceCard := a.Vendor == VendorNVIDIA && isGeForce(a.Brand, a.Model)
		switch {
		case adapterDDACapable(a, geForceOK):
			ddaGPUs++
			switch {
			case isGeForceCard && devAllowed && !a.DDAAssignable && !GeForceDDASupported:
				// Honest: this card is allowed only because this one machine is on
				// the testing allowlist — not because the class is generally served.
				notes = append(notes, "GPU "+a.Model+": consumer GeForce force-allowed on THIS machine via the dev testing allowlist (testing only — not general support).")
			case isGeForceCard:
				notes = append(notes, "GPU "+a.Model+": consumer GeForce — supported and passthrough-ready.")
			}
		case isGeForceCard:
			// A supported consumer GeForce that isn't assignable yet: it needs the
			// one-time passthrough unlock (the installer applies it), not a reject.
			geForceNeedsUnlock++
		}
		if a.DDAAssignable {
			notes = append(notes, "GPU "+a.Model+": currently DDA-assignable (IOMMU live)")
		}
	}
	switch {
	case discrete == 0:
		// Nothing to dedicate and no user action fixes it: the one honest REJECT.
		bl = append(bl, blocker("no_discrete_gpu", FixNone, "no discrete GPU found to pass through"))
	case ddaGPUs == 0 && geForceNeedsUnlock > 0:
		// Consumer GeForce IS the product's supply — it just needs the one-time
		// passthrough unlock the installer applies. NEEDS_SETUP, never a reject.
		bl = append(bl, blocker("geforce_unlock", FixSoftware,
			"a consumer GeForce GPU was found — it's supported; the installer applies the standard consumer-GPU passthrough unlock (one automated step) and then it can serve"))
	case ddaGPUs == 0:
		// A discrete GPU that isn't an NVIDIA CUDA card (AMD/Intel/unknown): our
		// instances are NVIDIA/CUDA today, so this is a guided attempt only.
		bl = append(bl, blocker("no_dda_capable_gpu", FixAttempt,
			"the discrete GPU isn't an NVIDIA CUDA card; NodeHive instances are NVIDIA/CUDA today — you can attempt passthrough, but an NVIDIA GeForce RTX or workstation card is the supported path"))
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
// for each blocker code. Consumer GeForce is presented as supported supply with a
// one-step unlock; only genuine gaps (no GPU, non-NVIDIA) steer elsewhere.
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
	"geforce_unlock": {
		"Good news: your consumer GeForce GPU is exactly what NodeHive rents out — it's supported.",
		"First complete any Windows Pro, Hyper-V, and BIOS steps listed above.",
		"Let the NodeHive installer apply the standard consumer-GPU passthrough unlock — it writes the RmGpuVmMode setting and dismounts the GPU for the instance (one automated, reversible step).",
		"Create your first instance: NodeHive attaches the GPU and confirms it comes up live in the guest before you rely on it.",
	},
	"no_dda_capable_gpu": {
		"NodeHive instances are NVIDIA-CUDA today, and this machine's discrete GPU isn't an NVIDIA card we can serve yet.",
		"First complete any Windows Pro, Hyper-V, and BIOS steps listed above.",
		"You can still let the installer attempt passthrough, but an NVIDIA GeForce RTX (30/40-series) or workstation card is the supported path.",
		"AMD and Intel GPU support is on the roadmap, not available today.",
	},
	"no_host_gpu_fallback": {
		"When the GPU is dedicated to an instance, the host needs another way to show a display.",
		"Either run the host headless and manage it over Remote Desktop, OR add a second GPU / enable the CPU's integrated graphics for the host display.",
		"Re-run this check.",
	},
	"no_discrete_gpu": {
		"This machine has no discrete GPU to dedicate to an instance.",
		"On a desktop, add a supported NVIDIA GeForce RTX (30/40-series) or workstation GPU.",
		"A laptop or mini-PC with only integrated graphics cannot host GPU instances.",
	},
}

// adapterDDACapable reports whether one adapter can be passed through now.
// geForceOK folds in the GeForce policy (general flag or this-machine dev
// allowlist) so the caller decides once per host.
func adapterDDACapable(a Adapter, geForceOK bool) bool {
	if a.Integrated {
		return false
	}
	switch a.Vendor {
	case VendorNVIDIA:
		if isGeForce(a.Brand, a.Model) {
			// Supported class. Ready now if the unlock already made it assignable,
			// or if policy/allowlist says so; otherwise it gets the one-step
			// geforce_unlock (still NEEDS_SETUP, never a reject).
			return a.DDAAssignable || geForceOK
		}
		return true // Quadro / RTX-pro / Tesla / datacenter
	default:
		return false // AMD/Intel: NodeHive is NVIDIA/CUDA today (roadmap, not yet)
	}
}

// devHostAllowsGeForce is defined in a build-tag-gated pair so the dev testing
// allowlist can never ship in a release binary: the default (production) build
// links the inert stub in allowlist_prod.go (always false, no data), while
// allowlist_dev.go — compiled only under `-tags dev_allowlist` — carries the single
// dev-laptop entry and the real case/space-insensitive SMBIOS-UUID lookup.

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
