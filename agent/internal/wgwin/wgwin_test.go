package wgwin

import (
	"os"
	"strings"
	"testing"
	"time"
)

// WGWIN-2: DetectInstalled is deliberately cross-platform (see wgwin.go's
// doc) so it — and hostreport.go, which calls it — compile and test on any
// CI runner, not just windows-latest.

func TestDetectInstalledFalseWhenAbsent(t *testing.T) {
	found, path := DetectInstalled(func(string) (os.FileInfo, error) {
		return nil, os.ErrNotExist
	})
	if found || path != "" {
		t.Fatalf("want (false, \"\"), got (%v, %q)", found, path)
	}
}

func TestDetectInstalledTrueWhenPresent(t *testing.T) {
	found, path := DetectInstalled(func(p string) (os.FileInfo, error) {
		if p == installPath {
			return nil, nil // presence is all DetectInstalled checks
		}
		return nil, os.ErrNotExist
	})
	if !found || path != installPath {
		t.Fatalf("want (true, %q), got (%v, %q)", installPath, found, path)
	}
}

func TestDetectInstalledDefaultsToRealOSStat(t *testing.T) {
	// nil statFunc must not panic — falls back to os.Stat. Verified
	// independently that this machine does not have WireGuard for Windows
	// installed, so `found` is expected false here; the point of this test
	// is "does not panic / uses the real default", not the specific verdict
	// (which would legitimately differ on another machine or OS).
	if found, _ := DetectInstalled(nil); found {
		t.Log("WireGuard for Windows appears installed on this test machine — unexpected but not a failure")
	}
}

func TestRenderConfigShape(t *testing.T) {
	out := RenderConfig(Params{
		PrivateKey: "priv==", Address: "10.77.0.2", PrefixLen: 32, MTU: 1380,
		GatewayPubkey: "gwpub==", GatewayEndpoint: "gw.nodehive.io:51820",
		AllowedIPs: "10.77.0.1/32", PersistentKeepaliveS: 25,
	})
	for _, want := range []string{
		"[Interface]", "PrivateKey = priv==", "Address = 10.77.0.2/32", "MTU = 1380",
		"[Peer]", "PublicKey = gwpub==", "Endpoint = gw.nodehive.io:51820",
		"AllowedIPs = 10.77.0.1/32", "PersistentKeepalive = 25",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("RenderConfig missing %q in:\n%s", want, out)
		}
	}
}

func TestRenderConfigOmitsZeroKeepalive(t *testing.T) {
	out := RenderConfig(Params{PrivateKey: "p", Address: "10.77.0.2", PrefixLen: 32,
		GatewayPubkey: "g", GatewayEndpoint: "e:1", AllowedIPs: "10.77.0.1/32"})
	if strings.Contains(out, "PersistentKeepalive") {
		t.Errorf("PersistentKeepalive must be omitted when zero:\n%s", out)
	}
}

func TestHandshakeMonitorNeverHandshakedSentinel(t *testing.T) {
	var m HandshakeMonitor
	// Matches wgwatch.Watcher.Tick verbatim: the sentinel (1<<20) is always
	// > the 180s stall threshold, so a never-handshaked tunnel bounces once
	// on first observation too — the watchdog trying to kick a tunnel that
	// never came up at all, not just one that stalled after connecting.
	if bounce := m.Observe(time.Time{}); !bounce {
		t.Fatal("never-handshaked must bounce once, same as any other stall (wgwatch parity)")
	}
	if got := m.AgeSeconds(); got != NeverHandshakedSentinel {
		t.Fatalf("want sentinel %d, got %d", NeverHandshakedSentinel, got)
	}
	// Debounced exactly like any other stall.
	if bounce := m.Observe(time.Time{}); bounce {
		t.Fatal("must not bounce twice for the same never-handshaked stall")
	}
}

func TestHandshakeMonitorHealthyNoBounce(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := HandshakeMonitor{Now: func() time.Time { return now }}
	if bounce := m.Observe(now.Add(-30 * time.Second)); bounce {
		t.Fatal("30s age must not bounce (well under the 180s threshold)")
	}
	if got := m.AgeSeconds(); got != 30 {
		t.Fatalf("want age 30, got %d", got)
	}
}

func TestHandshakeMonitorBouncesOncePerStall(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := HandshakeMonitor{Now: func() time.Time { return now }}
	stale := now.Add(-200 * time.Second)

	if bounce := m.Observe(stale); !bounce {
		t.Fatal("200s age (> 180s) must bounce on first observation")
	}
	// Same stale handshake observed again (poll before the bounce takes
	// effect) — debounced, must NOT bounce a second time.
	if bounce := m.Observe(stale); bounce {
		t.Fatal("must not bounce twice for the same stall")
	}
}

func TestHandshakeMonitorRearmsOnRecovery(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := HandshakeMonitor{Now: func() time.Time { return now }}
	m.Observe(now.Add(-200 * time.Second)) // bounce #1
	m.Observe(now.Add(-10 * time.Second))  // recovered — re-arms
	if bounce := m.Observe(now.Add(-200 * time.Second)); !bounce {
		t.Fatal("a second, later stall must bounce again after recovery re-armed the debounce")
	}
}
