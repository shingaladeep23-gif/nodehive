// Package preflight re-checks the installer gates at runtime (§2.3, audit
// #4; list CONFIRMED by CTO ruling HA-Q1). Errors ride every heartbeat; the
// agent registers anyway (§3.4) — the host never passes the Go-Live Gate
// while non-empty.
package preflight

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"nodehive/agent/internal/config"
	"nodehive/agent/internal/run"
)

type Checker struct {
	Run run.Runner
	// AuditBase from netshim (inet nodehive_base loaded).
	AuditBase func(ctx context.Context) error
	// Filesystem root seam for tests ("" = real /).
	Root string
}

func (c *Checker) path(p string) string {
	if c.Root == "" {
		return p
	}
	return filepath.Join(c.Root, p)
}

// Check returns the preflight_errors[] list — empty when healthy (HA-Q1 list,
// nothing more).
func (c *Checker) Check(ctx context.Context, cfg config.Config) []string {
	var errs []string

	// 1. Configured GPUs vfio-bound.
	for _, g := range cfg.GPUs {
		for _, dev := range []string{g.PCIAddress, g.AudioPCIAddress} {
			if dev == "" {
				continue
			}
			link := c.path("/sys/bus/pci/devices/" + dev + "/driver")
			target, err := os.Readlink(link)
			if err != nil {
				errs = append(errs, fmt.Sprintf("gpu %s: no driver bound", dev))
				continue
			}
			if filepath.Base(target) != "vfio-pci" {
				errs = append(errs, fmt.Sprintf("gpu %s: bound to %s, want vfio-pci", dev, filepath.Base(target)))
			}
		}
	}

	// 2. IOMMU active.
	if entries, err := os.ReadDir(c.path("/sys/kernel/iommu_groups")); err != nil || len(entries) == 0 {
		errs = append(errs, "iommu: not active (no /sys/kernel/iommu_groups)")
	}

	// 3. virt-host-validate.
	if _, _, err := c.Run(ctx, "virt-host-validate", "qemu"); err != nil {
		errs = append(errs, "virt-host-validate: "+firstLine(err.Error()))
	}

	// 4. libvirt default network active with <port isolated='yes'/>.
	if out, _, err := c.Run(ctx, "virsh", "net-dumpxml", "default"); err != nil {
		errs = append(errs, "default network: "+firstLine(err.Error()))
	} else if !strings.Contains(out, "<port isolated='yes'/>") {
		errs = append(errs, "default network: missing <port isolated='yes'/> (H6)")
	}

	// 5. inet nodehive_base loaded (F-HA-2).
	if c.AuditBase != nil {
		if err := c.AuditBase(ctx); err != nil {
			errs = append(errs, "nodehive_base: "+firstLine(err.Error()))
		}
	}

	// 6. state_dir writable.
	probe := filepath.Join(cfg.StateDir, ".preflight-probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		errs = append(errs, "state_dir: not writable: "+firstLine(err.Error()))
	} else {
		_ = os.Remove(probe)
	}

	// 7. image config sane.
	for i, im := range cfg.Images {
		if im.Filename == "" || im.SHA256 == "" || im.URL == "" {
			errs = append(errs, fmt.Sprintf("images[%d]: incomplete spec", i))
		}
	}
	return errs
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
