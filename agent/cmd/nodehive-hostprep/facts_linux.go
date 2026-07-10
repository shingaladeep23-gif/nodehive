//go:build linux

package main

import (
	"context"
	"os"
	"strings"

	"nodehive/agent/internal/gpudetect"
	"nodehive/agent/internal/hostprep"
)

// facts on Linux: CPU vendor picks intel_iommu vs amd_iommu; the discrete GPU
// PCI address targets the vfio bind. gpudetect emits no blockers on Linux, so
// the plan comes from LinuxPlan.
func facts(h gpudetect.HostInfo) hostprep.Facts {
	f := hostprep.Facts{OS: "linux", IntelCPU: cpuIsIntel()}
	for _, a := range h.Adapters {
		if !a.Integrated {
			f.GPUPCIAddress = a.PCILocationPath
			break
		}
	}
	return f
}

// buildPlan on Linux: gpudetect has no Linux blockers, so the IOMMU+vfio plan
// comes from LinuxPlan.
func buildPlan(_ gpudetect.Readiness, f hostprep.Facts) []hostprep.Action {
	return hostprep.LinuxPlan(f)
}

func cpuIsIntel() bool {
	b, err := os.ReadFile("/proc/cpuinfo")
	return err == nil && strings.Contains(string(b), "GenuineIntel")
}

func revertHost(ctx context.Context) error { return hostprep.Revert(ctx) }
