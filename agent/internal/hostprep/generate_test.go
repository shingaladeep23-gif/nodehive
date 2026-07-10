package hostprep

import (
	"strings"
	"testing"
)

func TestGRUBWithIOMMUExistingLine(t *testing.T) {
	in := "GRUB_TIMEOUT=5\nGRUB_CMDLINE_LINUX_DEFAULT=\"quiet splash\"\nGRUB_DISTRIBUTOR=os\n"
	out, changed := GRUBWithIOMMU(in, false)
	if !changed {
		t.Fatal("must report a change")
	}
	if !strings.Contains(out, `GRUB_CMDLINE_LINUX_DEFAULT="quiet splash amd_iommu=on iommu=pt"`) {
		t.Fatalf("merged line wrong:\n%s", out)
	}
	if !strings.Contains(out, "GRUB_TIMEOUT=5") || !strings.Contains(out, "GRUB_DISTRIBUTOR=os") {
		t.Fatal("unrelated lines must be preserved")
	}
}

func TestGRUBWithIOMMUIdempotent(t *testing.T) {
	in := "GRUB_CMDLINE_LINUX_DEFAULT=\"quiet amd_iommu=on iommu=pt\"\n"
	out, changed := GRUBWithIOMMU(in, false)
	if changed || out != in {
		t.Fatalf("already-configured GRUB must be unchanged: changed=%v", changed)
	}
}

func TestGRUBWithIOMMUAppendsWhenAbsent(t *testing.T) {
	out, changed := GRUBWithIOMMU("GRUB_TIMEOUT=5\n", true)
	if !changed {
		t.Fatal("must add the line")
	}
	if !strings.Contains(out, `GRUB_CMDLINE_LINUX_DEFAULT="intel_iommu=on iommu=pt"`) {
		t.Fatalf("appended line wrong:\n%s", out)
	}
}

func TestGRUBPartialMerge(t *testing.T) {
	// iommu=pt already there, vendor token missing -> add only the missing one.
	in := "GRUB_CMDLINE_LINUX_DEFAULT=\"iommu=pt quiet\"\n"
	out, changed := GRUBWithIOMMU(in, false)
	if !changed {
		t.Fatal("must add amd_iommu=on")
	}
	if strings.Count(out, "iommu=pt") != 1 {
		t.Fatalf("iommu=pt must not duplicate:\n%s", out)
	}
	if !strings.Contains(out, "amd_iommu=on") {
		t.Fatal("must add the vendor token")
	}
}

func TestVFIOModprobe(t *testing.T) {
	c := VFIOModprobe([]string{"10de:1cb1", "10de:0fb9"})
	if !strings.Contains(c, "options vfio-pci ids=10de:1cb1,10de:0fb9") {
		t.Fatalf("ids line wrong:\n%s", c)
	}
	for _, drv := range []string{"nouveau", "nvidia", "amdgpu"} {
		if !strings.Contains(c, "softdep "+drv+" pre: vfio-pci") {
			t.Fatalf("missing softdep for %s", drv)
		}
	}
}

func TestModulesLoad(t *testing.T) {
	if c := ModulesLoad(); !strings.Contains(c, "vfio_pci") || !strings.Contains(c, "vfio_iommu_type1") {
		t.Fatalf("modules-load wrong:\n%s", c)
	}
}
