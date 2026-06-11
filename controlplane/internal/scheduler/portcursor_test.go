package scheduler

import "testing"

// R-11: +1 from last allocated, wrap at block end, skip active ports.
func TestNextPort(t *testing.T) {
	// Fresh host: cursor below block -> first port is blockStart.
	if p, ok := NextPort(19999, 20000, 1000, nil); !ok || p != 20000 {
		t.Fatalf("fresh: got %d ok=%v", p, ok)
	}
	// Sequential.
	if p, _ := NextPort(20000, 20000, 1000, nil); p != 20001 {
		t.Fatalf("sequential: got %d", p)
	}
	// Skip active.
	if p, _ := NextPort(20000, 20000, 1000, []int{20001, 20002}); p != 20003 {
		t.Fatalf("skip: got %d", p)
	}
	// Wrap at block end.
	if p, _ := NextPort(20999, 20000, 1000, nil); p != 20000 {
		t.Fatalf("wrap: got %d", p)
	}
	// Wrap + skip across the boundary.
	if p, _ := NextPort(20999, 20000, 1000, []int{20000}); p != 20001 {
		t.Fatalf("wrap-skip: got %d", p)
	}
	// Full block -> no port.
	full := make([]int, 1000)
	for i := range full {
		full[i] = 20000 + i
	}
	if _, ok := NextPort(20500, 20000, 1000, full); ok {
		t.Fatal("full block must report no free port")
	}
	// Garbage cursor (outside block) is normalized.
	if p, ok := NextPort(99999, 21000, 1000, nil); !ok || p != 21000 {
		t.Fatalf("normalize: got %d ok=%v", p, ok)
	}
}
