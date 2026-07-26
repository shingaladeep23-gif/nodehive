//go:build windows

package gpudetect

import (
	"context"
	"os/exec"
	"strings"
)

// Collect gathers host GPU + virtualization state on Windows. It is read-only
// (queries only; nothing is written to disk or registry) and shell-first: a
// single PowerShell invocation for host/virt/video/assignable-device state, plus
// nvidia-smi for rich NVIDIA data. A missing tool degrades a field rather than
// failing the whole collection.
func Collect(ctx context.Context) (HostInfo, error) {
	var h HostInfo

	kv, videoNames, assignState, assignPaths := runHostQuery(ctx)

	h.Edition, h.HyperVCapable = classifyEdition(kv["CAPTION"])
	h.MachineID = strings.ToUpper(strings.TrimSpace(kv["MACHINEID"]))
	h.VirtFirmwareEnabled = strings.EqualFold(kv["VIRT"], "true")
	h.HyperVEnabled = strings.EqualFold(kv["HYPERV"], "enabled")

	// IOMMU/DDA is knowable only when the Hyper-V module answered (not missing and
	// not an access error). "known + no devices" ⇒ IOMMU not live.
	if assignState == "ok" {
		h.IOMMUKnown = true
		h.IOMMUActive = len(assignPaths) > 0
	}

	h.Adapters = buildAdapters(ctx, videoNames)
	return h, nil
}

// hostQueryScript emits a small delimited report in one PowerShell process. All
// queries are read-only. Get-VMHostAssignableDevice is wrapped so a missing
// module or an access-denied (non-elevated) run degrades to "unknown" rather
// than a false "IOMMU disabled".
const hostQueryScript = `
$os = (Get-CimInstance Win32_OperatingSystem).Caption
"CAPTION=$os"
$uuid = (Get-CimInstance Win32_ComputerSystemProduct).UUID
"MACHINEID=$uuid"
$virt = (Get-CimInstance Win32_Processor | Select-Object -First 1).VirtualizationFirmwareEnabled
"VIRT=$virt"
try { $hv = (Get-WindowsOptionalFeature -Online -FeatureName Microsoft-Hyper-V -ErrorAction Stop).State } catch { $hv = 'Unknown' }
"HYPERV=$hv"
if (Get-Command Get-VMHostAssignableDevice -ErrorAction SilentlyContinue) {
  try {
    $d = Get-VMHostAssignableDevice -ErrorAction Stop
    "ASSIGN_STATE=ok"
    if ($d) { foreach ($x in $d) { "ASSIGN=$($x.LocationPath)" } }
  } catch { "ASSIGN_STATE=error" }
} else { "ASSIGN_STATE=nomodule" }
foreach ($v in (Get-CimInstance Win32_VideoController)) { "VC=$($v.Name)" }
`

// runHostQuery runs the single host query and parses its lines.
func runHostQuery(ctx context.Context) (kv map[string]string, videoNames []string, assignState string, assignPaths []string) {
	kv = map[string]string{}
	assignState = "nomodule"
	out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", hostQueryScript).Output()
	if err != nil && len(out) == 0 {
		return kv, nil, assignState, nil
	}
	for _, ln := range strings.Split(string(out), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		key, val, ok := strings.Cut(ln, "=")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		switch key {
		case "VC":
			if val != "" {
				videoNames = append(videoNames, val)
			}
		case "ASSIGN":
			if val != "" {
				assignPaths = append(assignPaths, val)
			}
		case "ASSIGN_STATE":
			assignState = val
		default:
			kv[key] = val
		}
	}
	return kv, videoNames, assignState, assignPaths
}

// buildAdapters merges nvidia-smi (authoritative for NVIDIA) with the
// Win32_VideoController names (iGPU, AMD, Intel) already collected.
func buildAdapters(ctx context.Context, videoNames []string) []Adapter {
	var adapters []Adapter
	seenNVIDIA := false
	if out, err := exec.CommandContext(ctx, "nvidia-smi", "-q", "-x").Output(); err == nil {
		if nv, perr := ParseNvidiaSmiXML(out); perr == nil && len(nv) > 0 {
			adapters = append(adapters, nv...)
			seenNVIDIA = true
		}
	}
	for _, name := range videoNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		v := vendorFromName(name)
		if v == VendorNVIDIA && seenNVIDIA {
			continue // already have richer nvidia-smi data
		}
		adapters = append(adapters, Adapter{
			Vendor:     v,
			Model:      name,
			Brand:      brandFromName(name),
			Integrated: isIntegratedName(name),
		})
	}
	return adapters
}
