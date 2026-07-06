package gpudetect

import "strings"

// classifyEdition maps an OS caption to the edition string + whether it can run
// the Hyper-V role. Home (incl. "Single Language") cannot; Pro/Enterprise/
// Education/Server can. Unknown is treated as not-capable (conservative).
func classifyEdition(caption string) (edition string, hyperVCapable bool) {
	c := strings.ToLower(caption)
	switch {
	case strings.Contains(c, "server"):
		return caption, true
	case strings.Contains(c, "enterprise"), strings.Contains(c, "education"):
		return caption, true
	case strings.Contains(c, "pro"): // Pro, Professional, Pro for Workstations
		return caption, true
	default: // Home, Single Language, or unknown
		return caption, false
	}
}

func vendorFromName(name string) Vendor {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "nvidia"), strings.Contains(n, "geforce"),
		strings.Contains(n, "quadro"), strings.Contains(n, "tesla"):
		return VendorNVIDIA
	case strings.Contains(n, "amd"), strings.Contains(n, "radeon"):
		return VendorAMD
	case strings.Contains(n, "intel"), strings.Contains(n, "arc"),
		strings.Contains(n, "iris"), strings.Contains(n, "uhd graphics"),
		strings.Contains(n, "hd graphics"):
		return VendorIntel
	}
	return VendorUnknown
}

// brandFromName infers the NVIDIA product brand when nvidia-smi data is absent.
func brandFromName(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "quadro"):
		return "Quadro"
	case strings.Contains(n, "tesla"):
		return "Tesla"
	case strings.Contains(n, "geforce"), strings.Contains(n, "gtx"):
		return "GeForce"
	}
	return ""
}

// isIntegratedName recognizes iGPUs (the host-display fallback): Intel UHD/Iris/HD
// Graphics, AMD APU "Radeon(TM) ... Graphics" (Vega 8 etc.), Microsoft Basic.
func isIntegratedName(name string) bool {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "uhd graphics"), strings.Contains(n, "iris"),
		strings.Contains(n, "intel(r) hd graphics"), strings.Contains(n, "microsoft basic"):
		return true
	case strings.Contains(n, "radeon(tm)") && strings.Contains(n, "graphics"):
		return true // AMD APU integrated (e.g. "Radeon(TM) Vega 8 Graphics")
	}
	return false
}

// parseAssignableLocationPaths extracts LocationPath values from
// `Get-VMHostAssignableDevice | Format-List` output (one per assignable device).
func parseAssignableLocationPaths(out string) []string {
	var paths []string
	for _, ln := range strings.Split(out, "\n") {
		ln = strings.TrimSpace(ln)
		if strings.HasPrefix(strings.ToLower(ln), "locationpath") {
			if i := strings.Index(ln, ":"); i >= 0 {
				if v := strings.TrimSpace(ln[i+1:]); v != "" {
					paths = append(paths, v)
				}
			}
		}
	}
	return paths
}
