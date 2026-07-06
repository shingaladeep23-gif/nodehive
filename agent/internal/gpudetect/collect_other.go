//go:build !windows

package gpudetect

import (
	"context"
	"errors"
)

// Collect is Windows-only (M4A host detection). The pure parsers + Evaluate in
// this package build and test on every OS; only live collection is gated.
func Collect(_ context.Context) (HostInfo, error) {
	return HostInfo{}, errors.New("gpudetect: Collect is only supported on Windows")
}
