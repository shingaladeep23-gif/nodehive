package scheduler

// NextPort implements the R-11 per-host cursor: (last allocated)+1, wrap at
// block end, skipping ports held by active instances. Pure function.
// cursor is the last allocated port, or any value < blockStart when none yet.
func NextPort(cursor, blockStart, blockSize int, active []int) (int, bool) {
	taken := make(map[int]bool, len(active))
	for _, p := range active {
		taken[p] = true
	}
	if cursor < blockStart || cursor >= blockStart+blockSize {
		cursor = blockStart - 1
	}
	for i := 1; i <= blockSize; i++ {
		p := blockStart + ((cursor-blockStart+i)%blockSize+blockSize)%blockSize
		if !taken[p] {
			return p, true
		}
	}
	return 0, false
}
