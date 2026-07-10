//go:build linux

package hostprep

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Apply performs one automatable action on a Linux host. It is invoked only
// after explicit host consent (the CLI/app collects it). Reversible actions
// write NodeHive-owned files or back up the original, so Revert can undo them.
// Non-automatable actions are a no-op error (the caller shows a.Manual).
func Apply(ctx context.Context, a Action) error {
	if !a.Automatable {
		return fmt.Errorf("hostprep: %q is a guided step, not automatable", a.Code)
	}
	switch a.Method {
	case MethodGRUB:
		return applyGRUB(ctx, intelFromEnv())
	case MethodModprobe:
		return applyVFIO(ctx)
	default:
		return fmt.Errorf("hostprep: method %q not applicable on linux", a.Method)
	}
}

const grubPath = "/etc/default/grub"

func applyGRUB(ctx context.Context, intel bool) error {
	raw, err := os.ReadFile(grubPath)
	if err != nil {
		return err
	}
	next, changed := GRUBWithIOMMU(string(raw), intel)
	if !changed {
		return nil // already configured — idempotent
	}
	if err := os.WriteFile(grubPath+".nodehive.bak", raw, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(grubPath, []byte(next), 0o644); err != nil {
		return err
	}
	return runUpdateGrub(ctx)
}

// vfioIDs is set by the caller (main) from the detected GPU before Apply; kept
// as a package var so the Action stays a pure data record.
var vfioIDs []string

// SetVFIOTargets records the vendor:device IDs to bind (e.g. "10de:1cb1").
func SetVFIOTargets(ids []string) { vfioIDs = ids }

func applyVFIO(ctx context.Context) error {
	if len(vfioIDs) == 0 {
		return fmt.Errorf("hostprep: no vfio target IDs set")
	}
	if err := os.WriteFile("/etc/modprobe.d/nodehive-vfio.conf", []byte(VFIOModprobe(vfioIDs)), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile("/etc/modules-load.d/nodehive-vfio.conf", []byte(ModulesLoad()), 0o644); err != nil {
		return err
	}
	return runInitramfs(ctx)
}

func runUpdateGrub(ctx context.Context) error {
	// Debian/Ubuntu golden image uses update-grub; fall back to grub-mkconfig.
	if _, err := exec.LookPath("update-grub"); err == nil {
		return exec.CommandContext(ctx, "update-grub").Run()
	}
	return exec.CommandContext(ctx, "grub-mkconfig", "-o", "/boot/grub/grub.cfg").Run()
}

func runInitramfs(ctx context.Context) error {
	if _, err := exec.LookPath("update-initramfs"); err == nil {
		return exec.CommandContext(ctx, "update-initramfs", "-u").Run()
	}
	if _, err := exec.LookPath("dracut"); err == nil {
		return exec.CommandContext(ctx, "dracut", "-f").Run()
	}
	return fmt.Errorf("hostprep: no initramfs tool (update-initramfs/dracut) found")
}

// Revert removes NodeHive's vfio config and restores the GRUB backup, returning
// the GPU to the host (host retirement / opt-out).
func Revert(ctx context.Context) error {
	_ = os.Remove("/etc/modprobe.d/nodehive-vfio.conf")
	_ = os.Remove("/etc/modules-load.d/nodehive-vfio.conf")
	if bak, err := os.ReadFile(grubPath + ".nodehive.bak"); err == nil {
		if err := os.WriteFile(grubPath, bak, 0o644); err != nil {
			return err
		}
		_ = os.Remove(grubPath + ".nodehive.bak")
		if err := runUpdateGrub(ctx); err != nil {
			return err
		}
	}
	return runInitramfs(ctx)
}

func intelFromEnv() bool { return os.Getenv("NODEHIVE_CPU_INTEL") == "1" }

var _ = filepath.Join // reserved for future per-distro paths
