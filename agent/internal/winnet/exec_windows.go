//go:build windows

package winnet

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"nodehive/agent/internal/netshim"
	"nodehive/agent/internal/run"
	"nodehive/agent/internal/wincmd"
)

// Exec is the exec layer this package's doc comment promises: it runs
// winnet's pure command builders through run.Runner and implements
// pipeline.Net + reconciler.NetManager — the Windows analogue of
// netshim.Manager. Desired rules are tracked in memory only (no on-disk
// state — reconcile is the persistence mechanism, R-20's rule applied to the
// Windows path too).
type Exec struct {
	Run         run.Runner
	WGInterface string // the vNIC alias winnet.HostIP is bound to, e.g. "wg0"

	mu    sync.Mutex
	rules map[int]string // port -> vm_ip
}

func NewExec(r run.Runner, wgInterface string) *Exec {
	return &Exec{Run: r, WGInterface: wgInterface, rules: map[int]string{}}
}

func (e *Exec) runOne(ctx context.Context, c wincmd.Cmd) (string, error) {
	name, args := c.Argv()
	out, _, err := e.Run(ctx, name, args...)
	return out, err
}

func (e *Exec) runAll(ctx context.Context, cmds []wincmd.Cmd) error {
	for _, c := range cmds {
		if _, err := e.runOne(ctx, c); err != nil {
			return err
		}
	}
	return nil
}

// wgIP resolves the host's current WireGuard tunnel address. portproxy binds
// a literal listenaddress (unlike nft's `iif "wg0"` interface match), so
// AddInstance/RemoveInstance need the live IP, not just the interface name.
func (e *Exec) wgIP(ctx context.Context) (string, error) {
	stmt := "(Get-NetIPAddress -InterfaceAlias " + wincmd.Quote(e.WGInterface) + " -AddressFamily IPv4).IPAddress"
	out, err := e.runOne(ctx, wincmd.Raw(stmt))
	if err != nil {
		return "", err
	}
	ip := strings.TrimSpace(out)
	if ip == "" {
		return "", fmt.Errorf("winnet: no IPv4 address on interface %q", e.WGInterface)
	}
	return ip, nil
}

// currentPortproxy queries the live table for the port-conflict guard — the
// winnet analogue of netshim.Shim.CurrentDNAT.
func (e *Exec) currentPortproxy(ctx context.Context) (map[int]string, error) {
	out, err := e.runOne(ctx, wincmd.Exe("netsh", "interface", "portproxy", "show", "v4tov4"))
	if err != nil {
		return nil, err
	}
	return ParsePortproxy(out), nil
}

// AddInstance enforces the PORT_CONFLICT guard against the LIVE table (never
// overwrite, never re-pick — same contract as netshim.Manager.AddInstance),
// then adds the DNAT.
func (e *Exec) AddInstance(ctx context.Context, port int, vmIP string) error {
	cur, err := e.currentPortproxy(ctx)
	if err != nil {
		return err
	}
	if ip, ok := cur[port]; ok && ip != vmIP {
		return fmt.Errorf("%w: port %d already forwards to %s (wanted %s)", netshim.ErrPortConflict, port, ip, vmIP)
	}
	ip, err := e.wgIP(ctx)
	if err != nil {
		return err
	}
	if err := e.runAll(ctx, AddInstance(ip, port, vmIP)); err != nil {
		return err
	}
	e.mu.Lock()
	e.rules[port] = vmIP
	e.mu.Unlock()
	return nil
}

// RemoveInstance is tolerant on teardown — matching the Linux delete body's
// contract, absence is success.
func (e *Exec) RemoveInstance(ctx context.Context, port int) error {
	ip, err := e.wgIP(ctx)
	if err != nil {
		return err
	}
	if err := e.runAll(ctx, RemoveInstance(ip, port)); err != nil {
		return err
	}
	e.mu.Lock()
	delete(e.rules, port)
	e.mu.Unlock()
	return nil
}

// AuditBase asserts every guest-isolation firewall rule IsolationRules
// creates is still present (SEC-WIN-1) — the Windows analogue of
// netshim.Shim.AuditBase. Wired into both reconciler.Reconciler.AuditBase
// (called every reconcile cycle) and winpreflight.Check (called every
// heartbeat) so a rule removed after setup — by a host operator, who has
// Administrator on their own machine, or by anything else — is caught and
// reported, not silently trusted. Replaces the prior no-op
// (agent_windows.go used to hand the reconciler `func() error { return nil
// }` here).
func (e *Exec) AuditBase(ctx context.Context) error {
	out, err := e.runOne(ctx, AuditQuery())
	if err != nil {
		return fmt.Errorf("winnet: audit query failed: %w", err)
	}
	return VerifyIsolation(out)
}

// SetAll is the reconciler's rebuild-from-expectation call. portproxy has no
// atomic full-table replace (unlike nft -f -, netshim.Shim.Apply), so this
// diffs desired vs the live table instead of blindly flushing — a mid-diff
// crash otherwise leaves every tenant briefly unreachable, exactly the
// failure mode netshim's atomic rebuild was built to avoid on Linux.
func (e *Exec) SetAll(ctx context.Context, rules []netshim.Rule) error {
	cur, err := e.currentPortproxy(ctx)
	if err != nil {
		return err
	}
	want := map[int]string{}
	for _, r := range rules {
		want[r.SSHPort] = r.VMIP
	}
	for port := range cur {
		if _, ok := want[port]; !ok {
			if err := e.RemoveInstance(ctx, port); err != nil {
				return err
			}
		}
	}
	for port, ip := range want {
		if cur[port] != ip {
			if err := e.AddInstance(ctx, port, ip); err != nil {
				return err
			}
		}
	}
	return nil
}
