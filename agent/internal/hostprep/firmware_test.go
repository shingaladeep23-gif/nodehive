package hostprep

import (
	"strings"
	"testing"
)

// The generated firmware script must attempt all three OEM interfaces and fail
// loudly (NODEHIVE_FW_FAIL) rather than silently when no vendor matches — the
// Go caller relies on that sentinel.
func TestFirmwareScriptShape(t *testing.T) {
	for _, setting := range []string{"iommu", "virtualization"} {
		s := firmwareScript(setting)
		for _, want := range []string{
			"Lenovo_SetBiosSetting", "Lenovo_SaveBiosSettings",
			"root\\hp\\InstrumentedBIOS", "HP_BIOSSettingInterface",
			"DellBIOSProvider", "DellSmbios:",
			"NODEHIVE_FW_FAIL", "NODEHIVE_FW_OK",
		} {
			if !strings.Contains(s, want) {
				t.Fatalf("setting %q: script missing %q", setting, want)
			}
		}
	}
	// The IOMMU variant targets Dell's VtForDirectIo; the virtualization variant
	// must not force that path.
	if !strings.Contains(firmwareScript("iommu"), "VtForDirectIo") {
		t.Fatal("iommu script must reference VtForDirectIo")
	}
}
