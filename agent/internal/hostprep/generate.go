package hostprep

import (
	"fmt"
	"regexp"
	"strings"
)

// These generators produce the exact host artifacts the Linux apply layer
// writes. They are pure so the risky part — what precisely lands in the host's
// boot config — is golden-tested, not discovered on a stranger's machine.

var grubLineRe = regexp.MustCompile(`(?m)^(GRUB_CMDLINE_LINUX_DEFAULT=)"(.*)"\s*$`)

// GRUBWithIOMMU returns /etc/default/grub content with the IOMMU options
// merged into GRUB_CMDLINE_LINUX_DEFAULT idempotently (existing tokens are not
// duplicated; unrelated options are preserved). intel picks the vendor token.
// If the line is absent it is appended. Returns (content, changed).
func GRUBWithIOMMU(grub string, intel bool) (string, bool) {
	want := []string{"iommu=pt"}
	if intel {
		want = append([]string{"intel_iommu=on"}, want...)
	} else {
		want = append([]string{"amd_iommu=on"}, want...)
	}

	if m := grubLineRe.FindStringSubmatch(grub); m != nil {
		toks := strings.Fields(m[2])
		merged, changed := mergeTokens(toks, want)
		if !changed {
			return grub, false
		}
		newLine := m[1] + `"` + strings.Join(merged, " ") + `"`
		return grubLineRe.ReplaceAllString(grub, quoteReplace(newLine)), true
	}
	// No line present: append one.
	line := `GRUB_CMDLINE_LINUX_DEFAULT="` + strings.Join(want, " ") + `"`
	if grub != "" && !strings.HasSuffix(grub, "\n") {
		grub += "\n"
	}
	return grub + line + "\n", true
}

// mergeTokens appends each want token not already present, preserving order.
func mergeTokens(have, want []string) ([]string, bool) {
	set := map[string]bool{}
	for _, t := range have {
		set[t] = true
	}
	changed := false
	out := append([]string{}, have...)
	for _, w := range want {
		if !set[w] {
			out = append(out, w)
			set[w] = true
			changed = true
		}
	}
	return out, changed
}

// quoteReplace escapes $ so regexp.ReplaceAllString treats the new line
// literally (GRUB lines never contain $N groups, but be safe).
func quoteReplace(s string) string { return strings.ReplaceAll(s, "$", "$$") }

// VFIOModprobe returns the /etc/modprobe.d/nodehive-vfio.conf content binding
// the given PCI vendor:device IDs to vfio-pci, with softdeps so the real driver
// never claims the card first. ids are "10de:1cb1" form.
func VFIOModprobe(ids []string) string {
	var b strings.Builder
	b.WriteString("# Managed by NodeHive host agent — binds the dedicated GPU to vfio-pci.\n")
	b.WriteString("# Remove this file and rebuild the initramfs to return the GPU to the host.\n")
	b.WriteString("options vfio-pci ids=" + strings.Join(ids, ",") + "\n")
	for _, drv := range []string{"nouveau", "nvidia", "nvidia_drm", "amdgpu", "radeon", "snd_hda_intel"} {
		fmt.Fprintf(&b, "softdep %s pre: vfio-pci\n", drv)
	}
	return b.String()
}

// ModulesLoad is the /etc/modules-load.d/nodehive-vfio.conf content ensuring
// the vfio stack loads at boot.
func ModulesLoad() string {
	return "# Managed by NodeHive host agent.\nvfio\nvfio_pci\nvfio_iommu_type1\n"
}
