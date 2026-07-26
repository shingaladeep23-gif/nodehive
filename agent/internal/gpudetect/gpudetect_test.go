package gpudetect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseNvidiaSmiXML(t *testing.T) {
	// Real UTF-16LE capture from a GTX 1050 laptop — exercises the UTF-16 path.
	raw, err := os.ReadFile(filepath.Join("testdata", "nvidia-smi-gtx1050.xml"))
	if err != nil {
		t.Fatal(err)
	}
	ads, err := ParseNvidiaSmiXML(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(ads) != 1 {
		t.Fatalf("want 1 adapter, got %d", len(ads))
	}
	a := ads[0]
	if a.Vendor != VendorNVIDIA {
		t.Errorf("vendor: %s", a.Vendor)
	}
	if !strings.Contains(a.Model, "GeForce GTX 1050") {
		t.Errorf("model: %q", a.Model)
	}
	if a.Brand != "GeForce" {
		t.Errorf("brand: %q (the DDA signal)", a.Brand)
	}
	if a.DriverVersion != "582.28" {
		t.Errorf("driver: %q", a.DriverVersion)
	}
	if a.CUDAVersion != "13.0" {
		t.Errorf("cuda: %q", a.CUDAVersion)
	}
	if a.PCILocationPath != "0000:01:00.0" {
		t.Errorf("pci: %q (want normalized 4-hex domain)", a.PCILocationPath)
	}
	if a.DedicatedVRAMMB <= 0 {
		t.Errorf("vram: %d", a.DedicatedVRAMMB)
	}
}

func TestNormalizePCI(t *testing.T) {
	cases := map[string]string{
		"00000000:01:00.0": "0000:01:00.0",
		"0000:01:00.0":     "0000:01:00.0",
		"00000000:0A:00.1": "0000:0a:00.1",
	}
	for in, want := range cases {
		if got := normalizePCI(in); got != want {
			t.Errorf("normalizePCI(%q)=%q want %q", in, got, want)
		}
	}
}

func TestClassifyEdition(t *testing.T) {
	capable := []string{"Windows 11 Pro", "Windows 10 Enterprise", "Windows Server 2022", "Windows 11 Education"}
	incapable := []string{"Microsoft Windows 11 Home Single Language", "Windows 10 Home"}
	for _, c := range capable {
		if _, ok := classifyEdition(c); !ok {
			t.Errorf("%q should be Hyper-V capable", c)
		}
	}
	for _, c := range incapable {
		if _, ok := classifyEdition(c); ok {
			t.Errorf("%q must NOT be Hyper-V capable", c)
		}
	}
}

func TestIntegratedAndVendor(t *testing.T) {
	if !isIntegratedName("AMD Radeon(TM) Vega 8 Graphics") {
		t.Error("Vega 8 must be integrated")
	}
	if isIntegratedName("NVIDIA GeForce GTX 1050") {
		t.Error("GTX 1050 must not be integrated")
	}
	if !isIntegratedName("Intel(R) UHD Graphics 620") {
		t.Error("Intel UHD must be integrated")
	}
	if vendorFromName("NVIDIA GeForce GTX 1050") != VendorNVIDIA {
		t.Error("nvidia vendor")
	}
	if vendorFromName("AMD Radeon(TM) Vega 8 Graphics") != VendorAMD {
		t.Error("amd vendor")
	}
}

func TestEvaluate(t *testing.T) {
	geforce := Adapter{Vendor: VendorNVIDIA, Model: "NVIDIA GeForce GTX 1050", Brand: "GeForce"}
	quadro := Adapter{Vendor: VendorNVIDIA, Model: "NVIDIA RTX A4000", Brand: "Quadro"}
	igpu := Adapter{Vendor: VendorAMD, Model: "AMD Radeon(TM) Vega 8 Graphics", Integrated: true}

	ready := HostInfo{HyperVCapable: true, HyperVEnabled: true, VirtFirmwareEnabled: true,
		IOMMUKnown: true, IOMMUActive: true, Adapters: []Adapter{quadro, igpu}}

	cases := []struct {
		name string
		h    HostInfo
		want Verdict
		code string // a blocker code that must be present ("" = none required)
	}{
		{"ready_pro_quadro", ready, Ready, ""},
		// Consumer GeForce is supported supply: a fresh card gets the one-step
		// unlock (NEEDS_SETUP), never a dead-end REJECT.
		{"home_geforce", HostInfo{HyperVCapable: false, Adapters: []Adapter{geforce, igpu}}, NeedsSetup, "edition_no_hyperv"},
		{"pro_geforce_only", HostInfo{HyperVCapable: true, HyperVEnabled: true, VirtFirmwareEnabled: true,
			IOMMUKnown: true, IOMMUActive: true, Adapters: []Adapter{geforce, igpu}}, NeedsSetup, "geforce_unlock"},
		// An already-unlocked GeForce (assignable) is fully READY, like any pro card.
		{"geforce_assignable_ready", HostInfo{HyperVCapable: true, HyperVEnabled: true, VirtFirmwareEnabled: true,
			IOMMUKnown: true, IOMMUActive: true, Adapters: []Adapter{
				{Vendor: VendorNVIDIA, Model: "NVIDIA GeForce RTX 4090", Brand: "GeForce", DDAAssignable: true}, igpu}}, Ready, ""},
		// A non-NVIDIA discrete GPU is the guided attempt path (NVIDIA/CUDA only today).
		{"amd_discrete_no_cuda", HostInfo{HyperVCapable: true, HyperVEnabled: true, VirtFirmwareEnabled: true,
			IOMMUKnown: true, IOMMUActive: true, Adapters: []Adapter{
				{Vendor: VendorAMD, Model: "AMD Radeon RX 7900 XTX"}, igpu}}, NeedsSetup, "no_dda_capable_gpu"},
		{"pro_virt_off", HostInfo{HyperVCapable: true, HyperVEnabled: true, VirtFirmwareEnabled: false,
			IOMMUKnown: true, IOMMUActive: true, Adapters: []Adapter{quadro, igpu}}, NeedsSetup, "virtualization_disabled"},
		{"pro_hyperv_off", HostInfo{HyperVCapable: true, HyperVEnabled: false, VirtFirmwareEnabled: true,
			Adapters: []Adapter{quadro, igpu}}, NeedsSetup, "hyperv_not_enabled"},
		// Single discrete GPU, no iGPU: guided (run headless / add a GPU), not REJECT.
		{"single_gpu_no_fallback", HostInfo{HyperVCapable: true, HyperVEnabled: true, VirtFirmwareEnabled: true,
			IOMMUKnown: true, IOMMUActive: true, Adapters: []Adapter{quadro}}, NeedsSetup, "no_host_gpu_fallback"},
		// The one honest REJECT: no discrete GPU at all (only an iGPU) — nothing to dedicate.
		{"no_discrete_gpu", HostInfo{HyperVCapable: true, HyperVEnabled: true, VirtFirmwareEnabled: true,
			IOMMUKnown: true, IOMMUActive: true, Adapters: []Adapter{igpu}}, Reject, "no_discrete_gpu"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Evaluate(c.h)
			if r.Verdict != c.want {
				t.Fatalf("verdict=%s want %s (blockers=%v)", r.Verdict, c.want, r.Blockers)
			}
			if c.code != "" && !hasBlocker(r, c.code) {
				t.Fatalf("missing blocker %q; got %v", c.code, r.Blockers)
			}
			// Every blocker must carry actionable steps (the founder's setup guide).
			for _, b := range r.Blockers {
				if len(b.Steps) == 0 {
					t.Errorf("blocker %q has no remediation steps", b.Code)
				}
			}
		})
	}
}

func TestGeForceDDAPolicyFlip(t *testing.T) {
	h := HostInfo{HyperVCapable: true, HyperVEnabled: true, VirtFirmwareEnabled: true,
		IOMMUKnown: true, IOMMUActive: true,
		Adapters: []Adapter{{Vendor: VendorNVIDIA, Model: "NVIDIA GeForce RTX 4090", Brand: "GeForce"},
			{Vendor: VendorIntel, Model: "Intel(R) UHD Graphics", Integrated: true}}}
	// A supported GeForce that isn't assignable yet needs the one-step unlock —
	// NEEDS_SETUP with the geforce_unlock blocker, never a REJECT or "unsupported".
	r := Evaluate(h)
	if r.Verdict != NeedsSetup || !hasBlocker(r, "geforce_unlock") {
		t.Fatalf("fresh GeForce must be NEEDS_SETUP/geforce_unlock, got %s (%v)", r.Verdict, r.Blockers)
	}
	// Policy override marks all GeForce ready up front (post proof-of-passthrough).
	GeForceDDASupported = true
	defer func() { GeForceDDASupported = false }()
	if r := Evaluate(h); r.Verdict != Ready {
		t.Fatalf("with GeForceDDASupported the same host must be READY, got %s (%v)", r.Verdict, r.Blockers)
	}
}

func hasBlocker(r Readiness, code string) bool {
	for _, b := range r.Blockers {
		if b.Code == code {
			return true
		}
	}
	return false
}
