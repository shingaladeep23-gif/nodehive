//go:build windows

package winpreflight

import (
	"context"
	"fmt"

	"nodehive/agent/internal/gpudetect"
)

// Check is the heartbeat.Sources.Preflight source on Windows: live gpudetect
// readiness + state-dir writability + the standing M4A-1 virt blocker. Never
// returns nil for a healthy host — VirtBackendMissing is always present until
// M4A-2, which keeps the node honestly un-gateable.
func Check(ctx context.Context, stateDir string) []string {
	var errs []string
	h, err := gpudetect.Collect(ctx)
	if err != nil {
		errs = append(errs, fmt.Sprintf("winpreflight: gpudetect_failed: %v", err))
	} else {
		errs = append(errs, Errors(gpudetect.Evaluate(h))...)
	}
	if err := StateDirWritable(stateDir); err != nil {
		errs = append(errs, fmt.Sprintf("winpreflight: state_dir_unwritable: %v", err))
	}
	return append(errs, VirtBackendMissing)
}
