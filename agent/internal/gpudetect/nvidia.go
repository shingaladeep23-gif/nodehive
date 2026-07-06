package gpudetect

import (
	"encoding/xml"
	"strconv"
	"strings"
	"unicode/utf16"
)

// nvidia-smi -q -x structs (only the fields we need; unknown fields are ignored).
type nvLog struct {
	XMLName       xml.Name `xml:"nvidia_smi_log"`
	DriverVersion string   `xml:"driver_version"`
	CUDAVersion   string   `xml:"cuda_version"`
	GPUs          []nvGPU  `xml:"gpu"`
}

type nvGPU struct {
	ID           string `xml:"id,attr"`
	ProductName  string `xml:"product_name"`
	ProductBrand string `xml:"product_brand"`
	ComputeCap   string `xml:"compute_cap"` // present only on newer drivers; best-effort
	FB           struct {
		Total string `xml:"total"`
	} `xml:"fb_memory_usage"`
	MIG struct {
		Current string `xml:"current_mig"`
	} `xml:"mig_mode"`
}

// ParseNvidiaSmiXML parses `nvidia-smi -q -x` output into Adapters. It transcodes
// UTF-16 (nvidia-smi emits UTF-16LE on Windows) to UTF-8 before parsing.
func ParseNvidiaSmiXML(raw []byte) ([]Adapter, error) {
	var log nvLog
	if err := xml.Unmarshal(toUTF8(raw), &log); err != nil {
		return nil, err
	}
	out := make([]Adapter, 0, len(log.GPUs))
	for _, g := range log.GPUs {
		out = append(out, Adapter{
			Vendor:          VendorNVIDIA,
			Model:           strings.TrimSpace(g.ProductName),
			Brand:           strings.TrimSpace(g.ProductBrand),
			PCILocationPath: normalizePCI(g.ID),
			DedicatedVRAMMB: parseMiB(g.FB.Total),
			DriverVersion:   strings.TrimSpace(log.DriverVersion),
			CUDAVersion:     strings.TrimSpace(log.CUDAVersion),
			ComputeCap:      naBlank(g.ComputeCap),
			MIGCapable:      isPresent(g.MIG.Current),
			Integrated:      false, // NVIDIA discrete
		})
	}
	return out, nil
}

// normalizePCI turns nvidia-smi's "00000000:01:00.0" into the contract form
// "0000:01:00.0" (4-hex domain, lowercase).
func normalizePCI(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	parts := strings.Split(id, ":")
	if len(parts) == 3 {
		dom := parts[0]
		if len(dom) > 4 {
			dom = dom[len(dom)-4:]
		}
		return dom + ":" + parts[1] + ":" + parts[2]
	}
	return id
}

// parseMiB extracts the integer from strings like "4096 MiB"; "N/A" -> 0.
func parseMiB(s string) int {
	f := strings.Fields(strings.TrimSpace(s))
	if len(f) == 0 {
		return 0
	}
	n, err := strconv.Atoi(f[0])
	if err != nil {
		return 0
	}
	return n
}

func isPresent(s string) bool {
	s = strings.TrimSpace(s)
	return s != "" && !strings.EqualFold(s, "N/A")
}

func naBlank(s string) string {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "N/A") {
		return ""
	}
	return s
}

// toUTF8 transcodes a UTF-16 (LE/BE, BOM-detected) or BOM-prefixed UTF-8 byte
// slice to UTF-8. ASCII/UTF-8 without a BOM is returned unchanged.
func toUTF8(b []byte) []byte {
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		return utf16ToUTF8(b[2:], false)
	}
	if len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF {
		return utf16ToUTF8(b[2:], true)
	}
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

func utf16ToUTF8(b []byte, bigEndian bool) []byte {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		if bigEndian {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		} else {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		}
	}
	return []byte(string(utf16.Decode(u)))
}
