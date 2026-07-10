//go:build !linux && !windows

package disk

// Usage on other dev platforms reports zeros — nodehived ships on Linux and
// (since M4A-1) Windows hosts; this stub keeps the module compiling elsewhere.
func Usage(path string) (freeGB, totalGB float64, err error) {
	return 0, 0, nil
}
