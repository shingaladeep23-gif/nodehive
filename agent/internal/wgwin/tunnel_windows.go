//go:build windows

package wgwin

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/crypto/curve25519"
	"golang.org/x/sys/windows"
)

// Tunnel owns the Windows tunnel lifecycle: keypair generation + DPAPI
// persistence (real, and needs neither a driver nor a DLL — a WireGuard key
// IS a Curve25519 keypair), config rendering, and the 60s watchdog tick
// built on HandshakeMonitor.
//
// WGWIN-2 (superseding WGWIN-1's original plan): the founder ruled that
// hosts install WireGuard for Windows themselves rather than NodeHive
// redistributing tunnel.dll/wireguard.dll — see service_exe_windows.go's
// ExeService, the Service implementation actually wired in
// (agent_windows.go), which shells out to the installed wireguard.exe
// instead of loading a DLL in-process.
//
// WGWIN-5: querying a live handshake time back from the running tunnel now
// ships. The earlier concern (WGWIN-1/2) was that this would need a
// hand-rolled named-pipe UAPI client — retired by observation, not guess:
// ops/live/wgwin-live-2026-08-26.md rung 3 ran `wg.exe show <iface>
// latest-handshakes` for real, non-elevated, against a genuine WireGuard for
// Windows install, and got clean structured output/errors. So the mechanism
// is the same shell-out-via-run.Runner pattern every other command in this
// package already uses — see ExeService.LatestHandshake
// (service_exe_windows.go), which Tick (below) picks up automatically via
// the unexported handshakeQuerier interface when HandshakeSource itself is
// left nil, so agent_windows.go's existing `tun.Service = &wgwin.ExeService{...}`
// wires this for free without a second call. What's still NOT observed: an
// actual successful handshake line from `wg.exe show` — this environment has
// never had a live tunnel service running (see ops/live/wgwin-live-2026-08-26.md's
// rung 2 elevation wall) — so the success-path parser is tested against the
// documented wg(8) output format, not a captured live one. See
// service_exe_windows.go's parseLatestHandshakes doc for the exact line.
type Tunnel struct {
	Interface string
	StateDir  string
	Now       func() time.Time

	// Service installs/starts/stops the live tunnel. Nil in this pass —
	// Configure still renders and persists the config file (real,
	// verifiable), but does not attempt to bring the tunnel up without an
	// injected Service.
	Service TunnelService
	// HandshakeSource returns the live latest-handshake time (zero = never)
	// for Tick to feed into the HandshakeMonitor. Left nil by
	// agent_windows.go — Tick derives it automatically from Service when
	// Service satisfies handshakeQuerier (ExeService does, see
	// service_exe_windows.go), so this field only needs setting explicitly
	// in tests or by a future non-ExeService TunnelService implementation.
	HandshakeSource func(ctx context.Context) (time.Time, error)

	monitor HandshakeMonitor
	mu      sync.Mutex
	privRaw [32]byte
	pub     string // base64, cached after EnsureKeypair
	loaded  bool
}

// TunnelService is the seam over the embeddable-dll-service integration —
// install/start/stop the WireGuardTunnel$<iface> service. See the package
// doc: no implementation ships in this pass.
type TunnelService interface {
	Install(ctx context.Context, serviceName, confPath string) error
	Uninstall(ctx context.Context, serviceName string) error
}

func NewTunnel(iface, stateDir string) *Tunnel {
	t := &Tunnel{Interface: iface, StateDir: stateDir, Now: time.Now}
	t.monitor.Now = t.Now
	return t
}

func (t *Tunnel) keyPath() string { return filepath.Join(t.StateDir, "wg-private.dpapi") }

// EnsureKeypair generates a Curve25519 keypair on first run and persists the
// private key via DPAPI (CryptProtectData, machine-scope — same primitive
// winstore uses for the agent token, duplicated here rather than importing
// winstore directly since that package is shaped around enroll.Identity,
// which this has no need of). Idempotent: a second call loads the existing
// key rather than regenerating — regenerating orphans the gateway's peer
// entry (brief §0c: the keypair must exist before register, and it must be
// STABLE across restarts, because register sends the pubkey exactly once
// and the gateway peers against it thereafter).
func (t *Tunnel) EnsureKeypair() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.loaded {
		return nil
	}
	if blob, err := os.ReadFile(t.keyPath()); err == nil {
		raw, err := dpapiUnprotect(blob)
		if err != nil {
			return fmt.Errorf("wgwin: decrypt persisted key: %w", err)
		}
		if len(raw) != 32 {
			return fmt.Errorf("wgwin: persisted key has wrong length %d, want 32", len(raw))
		}
		copy(t.privRaw[:], raw)
		t.pub = derivePublic(t.privRaw)
		t.loaded = true
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("wgwin: read persisted key: %w", err)
	}

	var priv [32]byte
	if _, err := rand.Read(priv[:]); err != nil {
		return fmt.Errorf("wgwin: generate key: %w", err)
	}
	clampPrivate(&priv)

	if err := os.MkdirAll(t.StateDir, 0o700); err != nil {
		return fmt.Errorf("wgwin: state dir: %w", err)
	}
	blob, err := dpapiProtect(priv[:])
	if err != nil {
		return fmt.Errorf("wgwin: encrypt key: %w", err)
	}
	if err := os.WriteFile(t.keyPath(), blob, 0o600); err != nil {
		return fmt.Errorf("wgwin: persist key: %w", err)
	}
	t.privRaw = priv
	t.pub = derivePublic(priv)
	t.loaded = true
	return nil
}

// PublicKey returns the base64 public key — valid after EnsureKeypair,
// so it can be sent at register (Seam 1) before Configure is ever called.
func (t *Tunnel) PublicKey() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.pub
}

// Configure renders and persists wg0.conf (real) and, if a Service is
// injected, installs/starts the live tunnel (not attempted otherwise — see
// the package doc). Returns the rendered config text so a caller without a
// Service can still verify what WOULD have been applied.
func (t *Tunnel) Configure(ctx context.Context, p Params) (string, error) {
	t.mu.Lock()
	p.PrivateKey = base64.StdEncoding.EncodeToString(t.privRaw[:])
	loaded := t.loaded
	t.mu.Unlock()
	if !loaded {
		return "", fmt.Errorf("wgwin: Configure called before EnsureKeypair")
	}
	conf := RenderConfig(p)
	confPath := filepath.Join(t.StateDir, t.Interface+".conf")
	if err := os.WriteFile(confPath, []byte(conf), 0o600); err != nil {
		return "", fmt.Errorf("wgwin: write config: %w", err)
	}
	if t.Service != nil {
		if err := t.Service.Install(ctx, serviceName(t.Interface), confPath); err != nil {
			return conf, fmt.Errorf("wgwin: install tunnel service: %w", err)
		}
	}
	return conf, nil
}

// serviceName is the WGWIN-1-mandated naming: WireGuardTunnel$<iface> —
// the embeddable-dll-service convention (brief §2), required so the
// service's own /service invocation and any manual `sc query` diagnosis
// match what the WireGuard tooling ecosystem expects.
func serviceName(iface string) string { return "WireGuardTunnel$" + iface }

// AgeSeconds feeds the heartbeat (Seam 2) — HandshakeMonitor's externally-
// reported sentinel, unchanged whether or not a HandshakeSource is wired.
func (t *Tunnel) AgeSeconds() int { return t.monitor.AgeSeconds() }

// handshakeQuerier is the seam ExeService.LatestHandshake satisfies
// (service_exe_windows.go), matched structurally (no explicit "implements"
// needed) so Tick can pick it up off whatever Service is injected. This is
// how WGWIN-5 wires a real HandshakeSource without agent_windows.go needing
// a second call beyond the tun.Service assignment it already makes — that
// file is out of scope for this change, so the wiring has to happen on this
// side of the seam.
type handshakeQuerier interface {
	LatestHandshake(ctx context.Context, iface string) (time.Time, error)
}

// Tick polls HandshakeSource (explicit, if injected — mainly for tests) or,
// failing that, derives one from Service via handshakeQuerier, and lets
// HandshakeMonitor decide whether a bounce is due. With neither available,
// AgeSeconds stays at the never-handshaked sentinel forever — honest, since
// there is genuinely nothing this pass can query.
func (t *Tunnel) Tick(ctx context.Context) {
	src := t.HandshakeSource
	if src == nil {
		if hq, ok := t.Service.(handshakeQuerier); ok {
			iface := t.Interface
			src = func(ctx context.Context) (time.Time, error) { return hq.LatestHandshake(ctx, iface) }
		}
	}
	if src == nil {
		return
	}
	ts, err := src(ctx)
	if err != nil {
		return
	}
	if bounce := t.monitor.Observe(ts); bounce && t.Service != nil {
		_ = t.Service.Uninstall(ctx, serviceName(t.Interface))
		// Re-install picks up on the next Configure call from the reconcile
		// loop, mirroring wg-quick down (here) / up (there) — see
		// agent_windows.go wiring.
	}
}

func (t *Tunnel) Run60s(ctx context.Context) {
	tk := time.NewTicker(PollInterval)
	defer tk.Stop()
	t.Tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			t.Tick(ctx)
		}
	}
}

// ---- Curve25519 keygen (RFC 7748 clamping — the standard WireGuard key
// derivation, no driver/DLL involved) ----

func clampPrivate(k *[32]byte) {
	k[0] &= 248
	k[31] &= 127
	k[31] |= 64
}

func derivePublic(priv [32]byte) string {
	pub, err := curve25519.X25519(priv[:], curve25519.Basepoint)
	if err != nil {
		// Unreachable: X25519 only errors on a low-order/degenerate input,
		// which clampPrivate's RFC 7748 clamping of a crypto/rand source
		// cannot produce.
		panic(fmt.Sprintf("wgwin: derive public key: %v", err))
	}
	return base64.StdEncoding.EncodeToString(pub)
}

// ---- DPAPI (machine-scope, mirrors winstore.protect/unprotect exactly —
// duplicated rather than imported, see the package doc) ----

var dpapiEntropy = []byte("nodehive-agent-wgwin-key-v1")

func dpapiProtect(secret []byte) ([]byte, error) {
	in := dpapiBlob(secret)
	ent := dpapiBlob(dpapiEntropy)
	var out windows.DataBlob
	if err := windows.CryptProtectData(in, nil, ent, 0, nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN|windows.CRYPTPROTECT_LOCAL_MACHINE, &out); err != nil {
		return nil, fmt.Errorf("dpapi protect: %w", err)
	}
	defer dpapiFree(&out)
	return dpapiCopy(&out), nil
}

func dpapiUnprotect(data []byte) ([]byte, error) {
	in := dpapiBlob(data)
	ent := dpapiBlob(dpapiEntropy)
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(in, nil, ent, 0, nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, fmt.Errorf("dpapi unprotect: %w", err)
	}
	defer dpapiFree(&out)
	return dpapiCopy(&out), nil
}

func dpapiBlob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func dpapiCopy(b *windows.DataBlob) []byte {
	out := make([]byte, b.Size)
	if b.Data != nil {
		copy(out, unsafe.Slice(b.Data, b.Size))
	}
	return out
}

func dpapiFree(b *windows.DataBlob) {
	if b.Data != nil {
		_, _ = windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(b.Data))))
	}
}
