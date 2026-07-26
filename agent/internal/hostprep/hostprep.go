// Package hostprep turns a gpudetect readiness verdict into a CONSENTED
// remediation plan: the concrete host changes that move a NEEDS_SETUP machine
// to READY, each labelled automatable-or-guided, reversible-or-not, and with an
// exact preview of what it changes. Nothing here touches the machine — Plan is
// pure and unit-tested cross-platform. Applying an action is the OS layer's job
// (apply_linux.go / apply_windows.go), gated on explicit host opt-in.
//
// This is how the M4A "spikes" become "yes": the host clicks allow once, and
// the agent performs the setup (enable Hyper-V, write the GeForce-DDA unlock,
// flip IOMMU on OEM firmware, configure vfio on Linux) instead of asking the
// human to. Where firmware genuinely can't be reached from the OS (no vendor
// WMI on ASUS/MSI/Gigabyte consumer boards), the action is honestly GUIDED, not
// hidden.
package hostprep

import (
	"strings"

	"nodehive/agent/internal/gpudetect"
)

func lower(s string) string       { return strings.ToLower(s) }
func contains(s, sub string) bool { return strings.Contains(s, sub) }

// Method is how an action is carried out.
type Method string

const (
	MethodDISM      Method = "dism"       // Windows optional feature enable
	MethodRegistry  Method = "registry"   // Windows registry write
	MethodVendorWMI Method = "vendor_wmi" // OEM BIOS-settings WMI (Dell/HP/Lenovo)
	MethodGRUB      Method = "grub"       // Linux kernel cmdline
	MethodModprobe  Method = "modprobe"   // Linux vfio bind config
	MethodManual    Method = "manual"     // firmware/physical step the OS can't do
)

// Vendor is the host machine maker, deciding whether BIOS settings are
// reachable from the OS (OEM WMI) or need a guided firmware step.
type Vendor string

const (
	VendorDell    Vendor = "Dell"
	VendorHP      Vendor = "HP"
	VendorLenovo  Vendor = "Lenovo"
	VendorOther   Vendor = "Other" // ASUS/MSI/Gigabyte/custom — no BIOS WMI
	VendorUnknown Vendor = "Unknown"
)

// BIOSSettableFromOS reports whether this maker exposes a BIOS-settings WMI
// interface, so firmware toggles (VT-x, VT-d/IOMMU) can be flipped from the OS
// and applied on the next cold boot.
func (v Vendor) BIOSSettableFromOS() bool {
	switch v {
	case VendorDell, VendorHP, VendorLenovo:
		return true
	default:
		return false
	}
}

// VendorFromManufacturer maps a Win32_ComputerSystem.Manufacturer string.
func VendorFromManufacturer(m string) Vendor {
	s := lower(m)
	switch {
	case contains(s, "dell"):
		return VendorDell
	case contains(s, "hp") || contains(s, "hewlett"):
		return VendorHP
	case contains(s, "lenovo"):
		return VendorLenovo
	case s == "":
		return VendorUnknown
	default:
		return VendorOther
	}
}

// Facts are the host inputs Plan needs beyond the gpudetect readiness.
type Facts struct {
	OS       string // "linux" | "windows"
	Vendor   Vendor // Windows only; firmware reachability
	IntelCPU bool   // Linux: chooses intel_iommu vs amd_iommu
	// GPUPCIAddress is the discrete GPU's location (Linux vfio bind / Windows
	// dismount target); empty when none/undetected.
	GPUPCIAddress string
}

// Action is one consented remediation step.
type Action struct {
	Code        string // mirrors the gpudetect blocker code where 1:1
	Title       string // short imperative ("Enable Hyper-V")
	Method      Method
	Automatable bool     // agent can perform it on consent
	Reversible  bool     // agent can undo it
	NeedsReboot bool     // takes effect after a reboot
	Preview     string   // EXACTLY what changes ("adds amd_iommu=on to the kernel boot line")
	Consent     string   // the one-line disclosure shown before applying
	Manual      []string // ordered steps when !Automatable (from gpudetect)
}

// Plan turns a readiness verdict + host facts into an ordered remediation plan.
// Pure. Order matters: firmware/edition first (they gate the rest), GPU/vfio
// last. A FixNone blocker (no GPU) yields no actions — nothing helps.
func Plan(r gpudetect.Readiness, f Facts) []Action {
	var out []Action
	for _, b := range r.Blockers {
		if a, ok := actionFor(b, f); ok {
			out = append(out, a)
		}
	}
	return out
}

func actionFor(b gpudetect.Blocker, f Facts) (Action, bool) {
	switch b.Code {
	case "hyperv_not_enabled":
		return Action{
			Code: b.Code, Title: "Enable Hyper-V", Method: MethodDISM,
			Automatable: true, Reversible: true, NeedsReboot: true,
			Preview: "enables the Windows Hyper-V and Virtual Machine Platform features (DISM), then reboots.",
			Consent: "NodeHive will enable Hyper-V on this machine and restart it.",
		}, true

	case "edition_no_hyperv":
		// A paid OS upgrade — never automated; guided.
		return guided(b), true

	case "virtualization_disabled":
		if f.Vendor.BIOSSettableFromOS() {
			return Action{
				Code: b.Code, Title: "Enable CPU virtualization (VT-x/SVM)", Method: MethodVendorWMI,
				Automatable: true, Reversible: true, NeedsReboot: true,
				Preview: "sets the CPU virtualization firmware option to Enabled via your PC maker's management interface; applies on the next full restart.",
				Consent: "NodeHive will turn on CPU virtualization in your firmware (" + string(f.Vendor) + " management interface) and restart.",
			}, true
		}
		return guided(b), true

	case "iommu_disabled":
		if f.Vendor.BIOSSettableFromOS() {
			return Action{
				Code: b.Code, Title: "Enable IOMMU (VT-d/AMD-Vi)", Method: MethodVendorWMI,
				Automatable: true, Reversible: true, NeedsReboot: true,
				Preview: "sets the VT-d / IOMMU firmware option to Enabled via your PC maker's management interface; applies on the next full restart.",
				Consent: "NodeHive will turn on IOMMU (VT-d) in your firmware (" + string(f.Vendor) + " management interface) and restart.",
			}, true
		}
		return guided(b), true // ASUS/MSI/Gigabyte/custom: one physical UEFI step

	case "geforce_unlock":
		// Consumer GeForce is supported supply; the passthrough unlock is a standard,
		// automatable step (registry + dismount). The first instance boot is the
		// honest final check — if a card still refuses (Code 43) we surface it plainly.
		if f.OS == "windows" {
			return Action{
				Code: b.Code, Title: "Apply the consumer-GPU passthrough unlock", Method: MethodRegistry,
				Automatable: true, Reversible: true, NeedsReboot: false,
				Preview: "writes the standard RmGpuVmMode setting and dismounts the GPU for assignment — the supported way to pass a consumer GeForce into an instance. Reversible.",
				Consent: "NodeHive will apply the standard consumer-GPU passthrough unlock. Your first instance boot confirms the GPU is live; in the rare case a card refuses (Code 43), NodeHive tells you plainly.",
				Manual:  b.Steps,
			}, true
		}
		return guided(b), true

	case "no_dda_capable_gpu":
		// Non-NVIDIA discrete GPU (AMD/Intel): NodeHive is NVIDIA/CUDA today — no
		// automated unlock applies, so this is a guided attempt.
		return guided(b), true

	case "no_host_gpu_fallback", "no_discrete_gpu":
		return guided(b), true // hardware — no software action
	}
	return guided(b), true
}

// guided wraps a blocker whose fix the agent cannot perform, carrying the
// human steps gpudetect already authored.
func guided(b gpudetect.Blocker) Action {
	return Action{
		Code: b.Code, Title: titleFor(b.Code), Method: MethodManual,
		Automatable: false, Reversible: false,
		Preview: b.Detail, Manual: b.Steps,
	}
}

// LinuxPlan is the Linux path (no gpudetect blockers on Linux yet): enabling
// IOMMU + vfio is always automatable via GRUB/modprobe. Returned when OS=linux
// and a discrete GPU is present.
func LinuxPlan(f Facts) []Action {
	if f.OS != "linux" || f.GPUPCIAddress == "" {
		return nil
	}
	iommu := "amd_iommu=on"
	if f.IntelCPU {
		iommu = "intel_iommu=on"
	}
	return []Action{
		{
			Code: "iommu_disabled", Title: "Enable IOMMU in the kernel boot line", Method: MethodGRUB,
			Automatable: true, Reversible: true, NeedsReboot: true,
			Preview: "adds " + iommu + " iommu=pt to GRUB_CMDLINE_LINUX_DEFAULT and runs update-grub.",
			Consent: "NodeHive will add IOMMU options to this machine's boot configuration and restart.",
		},
		{
			Code: "vfio_bind", Title: "Reserve the GPU for guests (vfio-pci)", Method: MethodModprobe,
			Automatable: true, Reversible: true, NeedsReboot: true,
			Preview: "writes /etc/modprobe.d/nodehive-vfio.conf binding the GPU at " + f.GPUPCIAddress + " to vfio-pci, and rebuilds the initramfs.",
			Consent: "NodeHive will reserve the discrete GPU for guest VMs; the host will no longer use it for display after the restart.",
		},
	}
}

func titleFor(code string) string {
	switch code {
	case "edition_no_hyperv":
		return "Upgrade to Windows Pro"
	case "virtualization_disabled":
		return "Enable CPU virtualization (VT-x/SVM)"
	case "iommu_disabled":
		return "Enable IOMMU (VT-d/AMD-Vi)"
	case "no_dda_capable_gpu":
		return "GPU passthrough support"
	case "no_host_gpu_fallback":
		return "Keep a display GPU for the host"
	case "no_discrete_gpu":
		return "No GPU to dedicate"
	}
	return code
}

// AutomatableCount reports how many plan actions the agent can perform on
// consent (the headline the onboarding UI shows: "N of M steps automatic").
func AutomatableCount(plan []Action) int {
	n := 0
	for _, a := range plan {
		if a.Automatable {
			n++
		}
	}
	return n
}
