//go:build windows

package main

import (
	"context"
	"os/exec"
	"strings"

	"nodehive/agent/internal/gpudetect"
	"nodehive/agent/internal/hostprep"
)

// facts derives the host facts Plan needs on Windows: the machine maker (does
// firmware settle from the OS?) and whether the CPU is Intel.
func facts(h gpudetect.HostInfo) hostprep.Facts {
	f := hostprep.Facts{OS: "windows"}
	if out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"(Get-CimInstance Win32_ComputerSystem).Manufacturer").Output(); err == nil {
		f.Vendor = hostprep.VendorFromManufacturer(strings.TrimSpace(string(out)))
	}
	for _, a := range h.Adapters {
		if !a.Integrated {
			f.GPUPCIAddress = a.PCILocationPath
			break
		}
	}
	return f
}

// buildPlan on Windows: from the gpudetect blockers.
func buildPlan(r gpudetect.Readiness, f hostprep.Facts) []hostprep.Action {
	return hostprep.Plan(r, f)
}

func revertHost(_ context.Context) error { return nil } // Windows revert is per-action; not needed for M4A-1 scope
