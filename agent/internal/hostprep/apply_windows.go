//go:build windows

package hostprep

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Apply performs one automatable action on a Windows host, after explicit host
// consent. Shell-first (DISM / PowerShell) to stay dependency-free, matching
// the agent's ethos. Each command is idempotent or safe to re-run.
func Apply(ctx context.Context, a Action) error {
	if !a.Automatable {
		return fmt.Errorf("hostprep: %q is a guided step, not automatable", a.Code)
	}
	switch a.Method {
	case MethodDISM:
		return enableHyperV(ctx)
	case MethodRegistry:
		return applyGeForceUnlock(ctx)
	case MethodVendorWMI:
		return setFirmware(ctx, a.Code)
	default:
		return fmt.Errorf("hostprep: method %q not applicable on windows", a.Method)
	}
}

// enableHyperV turns on Hyper-V + the Virtual Machine Platform. /NoRestart so
// the caller controls the reboot (host chooses when).
func enableHyperV(ctx context.Context) error {
	for _, feat := range []string{"Microsoft-Hyper-V-All", "VirtualMachinePlatform"} {
		out, err := exec.CommandContext(ctx, "dism.exe", "/Online", "/Enable-Feature",
			"/FeatureName:"+feat, "/All", "/NoRestart").CombinedOutput()
		// DISM exit 3010 = success, reboot required; treat as success.
		if err != nil && !strings.Contains(string(out), "3010") {
			return fmt.Errorf("dism %s: %v: %s", feat, err, tail(out))
		}
	}
	return nil
}

// applyGeForceUnlock writes the standard RmGpuVmMode value that lets a supported
// consumer GeForce GPU initialize under DDA. The CREATE pipeline still surfaces
// Code 43 honestly in the rare case a specific card refuses.
func applyGeForceUnlock(ctx context.Context) error {
	ps := `New-Item -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\GraphicsDrivers' -Force | Out-Null;
	Set-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\GraphicsDrivers' -Name 'RmGpuVmMode' -Type DWord -Value 1`
	return runPS(ctx, ps)
}

// setFirmware flips a UEFI setting via the OEM's BIOS-settings WMI. Called only
// when VendorFromManufacturer said this maker is OS-settable; the exact setting
// name is enumerated live (they differ per model), then set + committed.
func setFirmware(ctx context.Context, code string) error {
	setting := "iommu"
	if code == "virtualization_disabled" {
		setting = "virtualization"
	}
	// The routing script tries Dell/HP/Lenovo interfaces in turn, matches the
	// setting by fuzzy name, sets Enabled, and commits (Lenovo needs a save).
	// It is verbose-safe: a maker mismatch is a non-fatal skip.
	ps := firmwareScript(setting)
	return runPS(ctx, ps)
}

func runPS(ctx context.Context, script string) error {
	out, err := exec.CommandContext(ctx, "powershell.exe", "-NonInteractive",
		"-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("powershell: %v: %s", err, tail(out))
	}
	if strings.Contains(string(out), "NODEHIVE_FW_FAIL") {
		return fmt.Errorf("firmware set failed: %s", tail(out))
	}
	return nil
}

func tail(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 400 {
		return s[len(s)-400:]
	}
	return s
}
