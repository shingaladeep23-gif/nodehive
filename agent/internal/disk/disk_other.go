//go:build !linux

package disk

// Usage on non-Linux dev machines reports zeros — nodehived only ships on
// Linux hosts (PROJECT_STATE lock); this stub keeps the module compiling on
// the Windows dev box.
func Usage(path string) (freeGB, totalGB float64, err error) {
	return 0, 0, nil
}
