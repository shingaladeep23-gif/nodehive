//go:build windows

package main

import (
	"context"
	"errors"
	"time"
)

// errM4A2 is still the answer for whatever hvshim/winnet don't cover yet
// (winProbeStub below): an admin command mis-routed to an unready path fails
// with an honest, greppable error result instead of silence (and the node
// can never pass the Go-Live Gate anyway — winpreflight.VirtBackendMissing).
// The Virt/Net backends themselves are real now — hvshim.Exec / winnet.Exec,
// wired in agent_windows.go — this file only still stubs the probe.
var errM4A2 = errors.New("virt backend not implemented on Windows yet (M4A-2)")

// winProbeStub satisfies pipeline.Probe.
type winProbeStub struct{}

func (winProbeStub) WaitSSHReady(context.Context, string, string, time.Duration) error {
	return errM4A2
}
func (winProbeStub) Keyscan(context.Context, string) []string { return nil }
