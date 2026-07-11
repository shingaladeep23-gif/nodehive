// Package catalog maps a detected GPU (the model string + VRAM the agent
// reports at register) to an instance_type class id (REN-6 / Δ3). Pure and
// unit-tested: model strings are messy vendor text, so matching lives in Go
// (contains/regex) rather than SQL. The register handler stamps
// hosts.instance_type_id from ClassForGPU so the catalog is driven by real
// hardware, not a founder guess.
package catalog

import (
	"regexp"
	"strings"
)

// The launch class kept its historical id; the catalog adds the rest. Any
// NVIDIA card we can't name falls back to the generic class so a host is never
// un-catalogable (it still serves; the founder can reclassify later).
const (
	GenericClass = "gpu.generic"
	// FallbackWhenUnknown is returned when the model is empty/unrecognized.
	FallbackWhenUnknown = GenericClass
)

// modelRule matches a normalized model substring to a class id. Order matters:
// the first match wins, so more specific rules precede generic ones.
type modelRule struct {
	re    *regexp.Regexp
	class string
}

var rules = []modelRule{
	{regexp.MustCompile(`\b(rtx\s*)?4090\b`), "rtx4090.24g"},
	{regexp.MustCompile(`\b(rtx\s*)?4080\b`), "rtx4080.1x"},
	{regexp.MustCompile(`\b(rtx\s*)?4070\b`), "rtx4070.1x"},
	{regexp.MustCompile(`\b(rtx\s*)?3090\b`), "rtx3090.1x"},
	{regexp.MustCompile(`\b(rtx\s*)?3080\b`), "rtx3080.1x"},
	{regexp.MustCompile(`\b(rtx\s*)?3070\b`), "rtx3070.1x"},
	{regexp.MustCompile(`\b(rtx\s*)?3060\b`), "rtx3060.1x"},
	{regexp.MustCompile(`\ba\s*4000\b`), "rtxa4000.1x"},
}

// ClassForGPU returns the instance_type id for a detected GPU. vramMB is a tie-
// breaker/guard (some laptop cards share a model name with lower VRAM); it is
// not used to invent a class, only to keep the mapping honest. An empty or
// unrecognized model yields the generic class.
func ClassForGPU(model string, vramMB int) string {
	m := normalize(model)
	if m == "" {
		return FallbackWhenUnknown
	}
	for _, r := range rules {
		if r.re.MatchString(m) {
			return r.class
		}
	}
	return FallbackWhenUnknown
}

func normalize(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "geforce", " ")
	s = strings.ReplaceAll(s, "nvidia", " ")
	s = strings.Join(strings.Fields(s), " ")
	return s
}
