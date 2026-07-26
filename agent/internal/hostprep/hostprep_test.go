package hostprep

import (
	"strings"
	"testing"

	"nodehive/agent/internal/gpudetect"
)

func TestVendorBIOSSettable(t *testing.T) {
	for _, v := range []Vendor{VendorDell, VendorHP, VendorLenovo} {
		if !v.BIOSSettableFromOS() {
			t.Fatalf("%s must be OS-settable", v)
		}
	}
	for _, v := range []Vendor{VendorOther, VendorUnknown} {
		if v.BIOSSettableFromOS() {
			t.Fatalf("%s must NOT be OS-settable", v)
		}
	}
	if VendorFromManufacturer("ASUSTeK COMPUTER INC.") != VendorOther {
		t.Fatal("ASUS must map to Other (no BIOS WMI)")
	}
	if VendorFromManufacturer("Dell Inc.") != VendorDell {
		t.Fatal("Dell mapping")
	}
	if VendorFromManufacturer("LENOVO") != VendorLenovo {
		t.Fatal("Lenovo mapping")
	}
}

// On an OEM machine the IOMMU/VT-x firmware toggles are automatable; on a
// non-OEM board they degrade to guided — the honest core of the whole feature.
func TestPlanFirmwareAutomatableOnOEMOnly(t *testing.T) {
	r := gpudetect.Readiness{Verdict: gpudetect.NeedsSetup, Blockers: []gpudetect.Blocker{
		{Code: "iommu_disabled", Fix: gpudetect.FixBIOS, Detail: "IOMMU off", Steps: []string{"enter BIOS"}},
	}}

	oem := Plan(r, Facts{OS: "windows", Vendor: VendorDell})
	if len(oem) != 1 || !oem[0].Automatable || oem[0].Method != MethodVendorWMI {
		t.Fatalf("Dell IOMMU must be automatable via vendor WMI: %+v", oem)
	}
	if oem[0].Consent == "" || !oem[0].NeedsReboot {
		t.Fatal("automatable firmware action must carry consent + reboot flag")
	}

	other := Plan(r, Facts{OS: "windows", Vendor: VendorOther})
	if len(other) != 1 || other[0].Automatable || other[0].Method != MethodManual {
		t.Fatalf("ASUS IOMMU must degrade to guided: %+v", other)
	}
	if len(other[0].Manual) == 0 {
		t.Fatal("guided action must carry the human steps")
	}
}

func TestPlanHyperVAlwaysAutomatable(t *testing.T) {
	r := gpudetect.Readiness{Blockers: []gpudetect.Blocker{
		{Code: "hyperv_not_enabled", Fix: gpudetect.FixSoftware},
	}}
	p := Plan(r, Facts{OS: "windows", Vendor: VendorOther})
	if len(p) != 1 || !p[0].Automatable || p[0].Method != MethodDISM {
		t.Fatalf("Hyper-V enable must be automatable regardless of vendor: %+v", p)
	}
}

func TestPlanEditionUpgradeNeverAutomated(t *testing.T) {
	r := gpudetect.Readiness{Blockers: []gpudetect.Blocker{
		{Code: "edition_no_hyperv", Fix: gpudetect.FixUpgrade, Steps: []string{"buy Pro"}},
	}}
	p := Plan(r, Facts{OS: "windows", Vendor: VendorDell})
	if len(p) != 1 || p[0].Automatable {
		t.Fatal("a paid OS upgrade must never be automated")
	}
}

func TestGeForceUnlockAutomatableButHonest(t *testing.T) {
	r := gpudetect.Readiness{Blockers: []gpudetect.Blocker{
		{Code: "geforce_unlock", Fix: gpudetect.FixSoftware, Steps: []string{"unlock"}},
	}}
	p := Plan(r, Facts{OS: "windows", Vendor: VendorLenovo})
	if len(p) != 1 || !p[0].Automatable || p[0].Method != MethodRegistry {
		t.Fatalf("GeForce unlock must be automatable via registry: %+v", p)
	}
	if !strings.Contains(strings.ToLower(p[0].Consent), "code 43") {
		t.Fatal("consent must still name the Code-43 fallback honestly")
	}
}

func TestLinuxPlan(t *testing.T) {
	p := LinuxPlan(Facts{OS: "linux", IntelCPU: false, GPUPCIAddress: "0000:01:00.0"})
	if len(p) != 2 {
		t.Fatalf("linux plan should be IOMMU + vfio, got %d", len(p))
	}
	if !strings.Contains(p[0].Preview, "amd_iommu=on") {
		t.Fatalf("AMD host must get amd_iommu: %q", p[0].Preview)
	}
	for _, a := range p {
		if !a.Automatable || a.Consent == "" {
			t.Fatalf("linux actions must be automatable with consent: %+v", a)
		}
	}
	if AutomatableCount(p) != 2 {
		t.Fatal("both linux actions automatable")
	}
	// Intel host gets the intel token; no GPU / non-linux yields nothing.
	if p := LinuxPlan(Facts{OS: "linux", IntelCPU: true, GPUPCIAddress: "0000:01:00.0"}); !strings.Contains(p[0].Preview, "intel_iommu=on") {
		t.Fatal("Intel host must get intel_iommu")
	}
	if LinuxPlan(Facts{OS: "windows", GPUPCIAddress: "x"}) != nil {
		t.Fatal("LinuxPlan on windows must be nil")
	}
}
