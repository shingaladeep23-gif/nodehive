//go:build windows

package disk

import "golang.org/x/sys/windows"

// Usage reports free/total GB of the volume holding path (M4A-1 winmetrics:
// GetDiskFreeSpaceExW — the disk_free_gb/disk_total_gb heartbeat fields, R-15).
func Usage(path string) (freeGB, totalGB float64, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var freeAvail, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &freeAvail, &total, &totalFree); err != nil {
		return 0, 0, err
	}
	const gb = 1024 * 1024 * 1024
	return float64(freeAvail) / gb, float64(total) / gb, nil
}
