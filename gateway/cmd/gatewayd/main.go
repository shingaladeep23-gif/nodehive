// gatewayd — the NodeHive gateway agent (orchestrator increment 2). Runs on the
// gateway VPS. Outbound-only: it polls the control plane for its desired network
// state (WireGuard peers + nft DNAT), applies it generation-gated, and samples
// active connections (ss) to report renter connect/disconnect sessions. The pure
// rule-generation + connection-diff logic lives in gwapply (unit-tested); this
// file is the thin loop + shell-outs, mirroring the host agent's shape.
//
// Runs only on a real Linux gateway (needs wg + nft + ss). Config via flags/env:
//
//	gatewayd -api-url https://api.nodehive.io -enroll-token nh_enroll_... -wg-iface wg0
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"nodehive/gateway/internal/gwapply"
	"nodehive/gateway/internal/gwwire"
)

const (
	portRangeStart = 20000
	portRangeEnd   = 59999
)

func main() {
	apiURL := flag.String("api-url", "https://api.nodehive.io", "control plane base URL")
	enroll := flag.String("enroll-token", os.Getenv("NH_GW_ENROLL_TOKEN"), "one-time gateway enrollment token")
	wgIface := flag.String("wg-iface", "wg0", "WireGuard interface")
	tokenFile := flag.String("token-file", "/var/lib/nodehive-gw/gw.token", "steady gw token persistence")
	pollEvery := flag.Duration("poll", 5*time.Second, "peers poll interval")
	connEvery := flag.Duration("conn-sample", 10*time.Second, "connection sample interval")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	c := &gwwire.Client{BaseURL: *apiURL}
	c.Token = loadToken(*tokenFile)
	if c.Token == "" {
		if *enroll == "" {
			log.Fatal("gatewayd: no saved token and no --enroll-token")
		}
		tok, err := c.Register(ctx, *enroll, wgPubkey(ctx, *wgIface))
		if err != nil {
			log.Fatalf("gatewayd: register: %v", err)
		}
		c.Token = tok
		saveToken(*tokenFile, tok)
		log.Printf("gatewayd: enrolled")
	}

	var lastGen string
	var prevConns []gwapply.Conn

	peersT := time.NewTicker(*pollEvery)
	connT := time.NewTicker(*connEvery)
	defer peersT.Stop()
	defer connT.Stop()
	reconcile(ctx, c, *wgIface, &lastGen) // once at start
	for {
		select {
		case <-ctx.Done():
			return
		case <-peersT.C:
			reconcile(ctx, c, *wgIface, &lastGen)
		case <-connT.C:
			cur := sampleConns(ctx)
			if ev := gwapply.DiffConnections(prevConns, cur); len(ev) > 0 {
				if err := c.ReportConnections(ctx, ev); err != nil {
					log.Printf("gatewayd: report connections: %v", err)
					continue // keep prevConns so the delta retries next tick
				}
			}
			prevConns = cur
		}
	}
}

// reconcile fetches the desired state and applies wg peers + nft DNAT when the
// generation changed (steady state = cheap no-op).
func reconcile(ctx context.Context, c *gwwire.Client, wgIface string, lastGen *string) {
	d, err := c.Peers(ctx, *lastGen)
	if err != nil {
		log.Printf("gatewayd: peers: %v", err)
		return
	}
	if d.Unchanged {
		return
	}
	for _, args := range gwapply.WireGuardPeers(wgIface, d.Peers) {
		if err := runc(ctx, "wg", args...); err != nil {
			log.Printf("gatewayd: wg %v: %v", args, err)
		}
	}
	ruleset := gwapply.NftRuleset(wgIface, d.DNAT)
	if err := applyNft(ctx, ruleset); err != nil {
		log.Printf("gatewayd: nft apply: %v", err)
		return
	}
	*lastGen = d.Generation
	log.Printf("gatewayd: applied generation %s (%d peers, %d dnat)", d.Generation, len(d.Peers), len(d.DNAT))
}

// sampleConns reads the kernel conntrack table — the source of truth for the
// NAT'd flows a DNAT gateway forwards (ss only shows locally-terminated
// sockets, which a forwarding gateway does not have).
func sampleConns(ctx context.Context) []gwapply.Conn {
	out, err := exec.CommandContext(ctx, "conntrack", "-L", "-p", "tcp").CombinedOutput()
	if err != nil {
		log.Printf("gatewayd: conntrack: %v", err)
		return nil
	}
	return gwapply.ParseConntrack(string(out), portRangeStart, portRangeEnd)
}

func buildNftBatch(ruleset string) string {
	return "add table inet " + gwapply.NftTable + "\nflush table inet " + gwapply.NftTable + "\n" + ruleset
}

func applyNft(ctx context.Context, ruleset string) error {
	// Atomic replace: `add table` is idempotent (no error on first run), then
	// flush empties it, then the ruleset re-declares the chains + rules — all in
	// one `nft -f` transaction. A bare `flush` would error when the table does
	// not exist yet (first apply).
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(buildNftBatch(ruleset))
	return cmd.Run()
}

func runc(ctx context.Context, name string, args ...string) error {
	return exec.CommandContext(ctx, name, args...).Run()
}

func wgPubkey(ctx context.Context, iface string) string {
	out, err := exec.CommandContext(ctx, "wg", "show", iface, "public-key").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func loadToken(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func saveToken(path, tok string) {
	_ = os.MkdirAll(dir(path), 0o700)
	_ = os.WriteFile(path, []byte(tok), 0o600)
}

func dir(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return "."
}
