//go:build windows

package wgwin

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestEnsureKeypairGeneratesAndPersists(t *testing.T) {
	tu := NewTunnel("wg0", t.TempDir())
	if err := tu.EnsureKeypair(); err != nil {
		t.Fatalf("EnsureKeypair: %v", err)
	}
	pub := tu.PublicKey()
	if pub == "" {
		t.Fatal("PublicKey must be non-empty after EnsureKeypair")
	}
	// Base64-decoded X25519 public keys are 32 bytes.
	if len(pub) < 40 { // base64 of 32 bytes is 44 chars incl padding; loose floor
		t.Fatalf("PublicKey doesn't look like a base64 32-byte key: %q", pub)
	}
}

func TestEnsureKeypairIsIdempotentAcrossInstances(t *testing.T) {
	dir := t.TempDir()
	t1 := NewTunnel("wg0", dir)
	if err := t1.EnsureKeypair(); err != nil {
		t.Fatalf("first EnsureKeypair: %v", err)
	}
	pub1 := t1.PublicKey()

	// A fresh Tunnel (simulating a service restart) loading the same state
	// dir must recover the SAME key — a new one would orphan the gateway's
	// peer entry (brief §0c).
	t2 := NewTunnel("wg0", dir)
	if err := t2.EnsureKeypair(); err != nil {
		t.Fatalf("second EnsureKeypair (restart): %v", err)
	}
	pub2 := t2.PublicKey()
	if pub1 != pub2 {
		t.Fatalf("key must survive a restart unchanged: %q != %q", pub1, pub2)
	}
}

func TestConfigureRendersRealConfigWithoutService(t *testing.T) {
	tu := NewTunnel("wg0", t.TempDir())
	if err := tu.EnsureKeypair(); err != nil {
		t.Fatal(err)
	}
	conf, err := tu.Configure(context.Background(), Params{
		Address: "10.77.0.2", PrefixLen: 32, MTU: 1380,
		GatewayPubkey: "gwpub==", GatewayEndpoint: "gw.nodehive.io:51820",
		AllowedIPs: "10.77.0.1/32", PersistentKeepaliveS: 25,
	})
	if err != nil {
		t.Fatalf("Configure without a Service must still render+persist: %v", err)
	}
	if !strings.Contains(conf, "Endpoint = gw.nodehive.io:51820") {
		t.Errorf("rendered config missing endpoint: %s", conf)
	}
	if !strings.Contains(conf, "PrivateKey = ") || strings.Contains(conf, "PrivateKey = \n") {
		t.Errorf("rendered config must carry the real generated private key: %s", conf)
	}
}

func TestConfigureRequiresKeypairFirst(t *testing.T) {
	tu := NewTunnel("wg0", t.TempDir())
	if _, err := tu.Configure(context.Background(), Params{}); err == nil {
		t.Fatal("Configure before EnsureKeypair must fail, not silently render a config with no key")
	}
}

type fakeService struct {
	installed   string
	uninstalled string
}

func (f *fakeService) Install(ctx context.Context, name, confPath string) error {
	f.installed = name
	return nil
}
func (f *fakeService) Uninstall(ctx context.Context, name string) error {
	f.uninstalled = name
	return nil
}

func TestConfigureInstallsInjectedService(t *testing.T) {
	tu := NewTunnel("wg0", t.TempDir())
	tu.Service = &fakeService{}
	if err := tu.EnsureKeypair(); err != nil {
		t.Fatal(err)
	}
	if _, err := tu.Configure(context.Background(), Params{Address: "10.77.0.2", PrefixLen: 32,
		GatewayPubkey: "g", GatewayEndpoint: "e:1", AllowedIPs: "10.77.0.1/32"}); err != nil {
		t.Fatal(err)
	}
	fs := tu.Service.(*fakeService)
	if fs.installed != "WireGuardTunnel$wg0" {
		t.Fatalf("want service name WireGuardTunnel$wg0, got %q", fs.installed)
	}
}

func TestTickBouncesServiceOnStall(t *testing.T) {
	tu := NewTunnel("wg0", t.TempDir())
	fs := &fakeService{}
	tu.Service = fs
	stale := time.Now().Add(-200 * time.Second)
	tu.HandshakeSource = func(context.Context) (time.Time, error) { return stale, nil }
	tu.Tick(context.Background())
	if fs.uninstalled != "WireGuardTunnel$wg0" {
		t.Fatalf("a >180s-stale handshake must bounce the service, got uninstalled=%q", fs.uninstalled)
	}
	if got := tu.AgeSeconds(); got < 199 || got > 201 {
		t.Fatalf("AgeSeconds should reflect the observed ~200s stall, got %d", got)
	}
}

func TestTickWithNoHandshakeSourceStaysHonestlySentinel(t *testing.T) {
	tu := NewTunnel("wg0", t.TempDir())
	tu.Tick(context.Background()) // no HandshakeSource injected
	if got := tu.AgeSeconds(); got != NeverHandshakedSentinel {
		t.Fatalf("with no live query wired, age must stay at the honest sentinel, got %d", got)
	}
}

// fakeServiceWithHandshake satisfies both TunnelService and the unexported
// handshakeQuerier interface — standing in for ExeService, which
// agent_windows.go assigns to tun.Service unconditionally (WGWIN-5). This
// is what proves Tick actually wires a real HandshakeSource off of Service
// alone, the way production does, rather than only exercising the explicit
// tu.HandshakeSource override every other Tick test in this file uses.
type fakeServiceWithHandshake struct {
	fakeService
	iface string
	ts    time.Time
	err   error
}

func (f *fakeServiceWithHandshake) LatestHandshake(ctx context.Context, iface string) (time.Time, error) {
	f.iface = iface
	return f.ts, f.err
}

func TestTickDerivesHandshakeSourceFromServiceWhenNotExplicitlyInjected(t *testing.T) {
	tu := NewTunnel("wg0", t.TempDir())
	stale := time.Now().Add(-200 * time.Second)
	fs := &fakeServiceWithHandshake{ts: stale}
	tu.Service = fs
	// tu.HandshakeSource deliberately left nil — Tick must derive it from
	// fs's LatestHandshake method, not merely see a Service is present.
	tu.Tick(context.Background())
	if fs.iface != "wg0" {
		t.Fatalf("Tick must query LatestHandshake with the tunnel's own interface name, got %q", fs.iface)
	}
	if got := tu.AgeSeconds(); got < 199 || got > 201 {
		t.Fatalf("AgeSeconds should reflect the derived ~200s stall, got %d", got)
	}
	if fs.uninstalled != "WireGuardTunnel$wg0" {
		t.Fatalf("a >180s-stale handshake observed via the derived source must still bounce the service, got uninstalled=%q", fs.uninstalled)
	}
}

func TestTickExplicitHandshakeSourceTakesPriorityOverService(t *testing.T) {
	tu := NewTunnel("wg0", t.TempDir())
	fs := &fakeServiceWithHandshake{ts: time.Now()} // fresh — would NOT bounce
	tu.Service = fs
	stale := time.Now().Add(-200 * time.Second)
	tu.HandshakeSource = func(context.Context) (time.Time, error) { return stale, nil } // stale — WOULD bounce
	tu.Tick(context.Background())
	if fs.iface != "" {
		t.Fatalf("an explicit HandshakeSource must be used instead of Service's, but LatestHandshake was still called (iface=%q)", fs.iface)
	}
	if fs.uninstalled != "WireGuardTunnel$wg0" {
		t.Fatal("the explicit (stale) HandshakeSource's result must drive the bounce decision")
	}
}
