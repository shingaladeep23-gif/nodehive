//go:build linux

// Package disk reports free/total GB on the state volume (/var/lib/nodehive).
package disk

import "golang.org/x/sys/unix"

func Usage(path string) (freeGB, totalGB float64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	bs := float64(st.Bsize)
	return float64(st.Bavail) * bs / 1e9, float64(st.Blocks) * bs / 1e9, nil
}
