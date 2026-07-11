package catalog

import "testing"

func TestClassForGPU(t *testing.T) {
	cases := []struct {
		model string
		vram  int
		want  string
	}{
		{"NVIDIA GeForce RTX 4090", 24576, "rtx4090.24g"},
		{"GeForce RTX 4080", 16384, "rtx4080.1x"},
		{"NVIDIA GeForce RTX 4070 Ti", 12288, "rtx4070.1x"},
		{"RTX 3090", 24576, "rtx3090.1x"},
		{"NVIDIA GeForce RTX 3080", 10240, "rtx3080.1x"},
		{"GeForce RTX 3070 Laptop GPU", 8192, "rtx3070.1x"},
		{"NVIDIA GeForce RTX 3060", 12288, "rtx3060.1x"},
		{"NVIDIA RTX A4000", 16384, "rtxa4000.1x"},
		{"NVIDIA GeForce GTX 1050", 3072, GenericClass}, // unknown -> generic
		{"", 0, GenericClass},                           // empty -> generic
		{"some future card", 99999, GenericClass},
	}
	for _, c := range cases {
		if got := ClassForGPU(c.model, c.vram); got != c.want {
			t.Errorf("ClassForGPU(%q,%d) = %q, want %q", c.model, c.vram, got, c.want)
		}
	}
}

// A 4090 must not be mis-caught by the 4080/4070 rules (order/word-boundary).
func TestClassSpecificity(t *testing.T) {
	if ClassForGPU("RTX 4090", 24576) != "rtx4090.24g" {
		t.Fatal("4090 must map to its own class, not a broader one")
	}
	// '40' alone must not match a '4090' rule.
	if got := ClassForGPU("Quadro 4000", 8192); got != "rtxa4000.1x" && got != GenericClass {
		t.Fatalf("unexpected class for Quadro 4000: %q", got)
	}
}
