//go:build windows

package main

import (
	"context"
	"errors"
	"time"

	"nodehive/agent/internal/netshim"
	"nodehive/agent/internal/virtshim"
)

// errM4A2 is the standing answer of every mutating backend call until
// hvshim/winnet ship: an admin command mis-routed to an M4A-1 node fails with
// an honest, greppable error result instead of silence (and the node can never
// pass the Go-Live Gate anyway — winpreflight.VirtBackendMissing).
var errM4A2 = errors.New("virt backend not implemented on Windows yet (M4A-2)")

// winVirtStub satisfies pipeline.Virt + reconciler.Virt. Reads answer "no
// domains exist" (honoring the ErrDomainMissing sentinel contract); writes fail.
type winVirtStub struct{}

func (winVirtStub) ListDomains(context.Context, bool) ([]string, error) { return nil, nil }
func (winVirtStub) DomState(context.Context, string) (string, error) {
	return "", virtshim.ErrDomainMissing
}
func (winVirtStub) DefineValidate(context.Context, string) error { return errM4A2 }
func (winVirtStub) Autostart(context.Context, string) error      { return errM4A2 }
func (winVirtStub) Start(context.Context, string) error          { return errM4A2 }
func (winVirtStub) Destroy(context.Context, string) error        { return errM4A2 }
func (winVirtStub) UndefineNVRAM(context.Context, string) error  { return errM4A2 }
func (winVirtStub) Reset(context.Context, string) error          { return errM4A2 }
func (winVirtStub) NetUpdateDHCPHost(context.Context, string, string, string) error {
	return errM4A2
}
func (winVirtStub) ReleaseStaleLease(context.Context, string, string) error { return errM4A2 }
func (winVirtStub) QemuImgOverlay(context.Context, string, string, int) error {
	return errM4A2
}
func (winVirtStub) QemuImgCreate(context.Context, string, int) error { return errM4A2 }
func (winVirtStub) CloudLocalds(context.Context, string, string, string) error {
	return errM4A2
}

// runningVMs feeds heartbeat.Sources.RunningVMs: always the honest empty list.
func (winVirtStub) runningVMs(context.Context) ([]string, error) { return []string{}, nil }

// winNetStub satisfies pipeline.Net + reconciler.NetManager. SetAll(empty) is
// the reconciler's steady-state call with no tenants — a no-op; per-instance
// mutations fail (no VM can exist to route to).
type winNetStub struct{}

func (winNetStub) AddInstance(context.Context, int, string) error { return errM4A2 }
func (winNetStub) RemoveInstance(context.Context, int) error      { return errM4A2 }
func (winNetStub) SetAll(context.Context, []netshim.Rule) error   { return nil }

// winProbeStub satisfies pipeline.Probe.
type winProbeStub struct{}

func (winProbeStub) WaitSSHReady(context.Context, string, string, time.Duration) error {
	return errM4A2
}
func (winProbeStub) Keyscan(context.Context, string) []string { return nil }
