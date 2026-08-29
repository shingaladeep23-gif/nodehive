// Package gwapply is the pure core of gatewayd (orchestrator increment 2): it
// turns the control plane's desired state (WireGuard peers + DNAT rules) into
// the exact wg + nft artifacts the gateway applies, and diffs sampled conntrack
// against the last poll to emit connect/disconnect events. Pure + unit-tested;
// the shell-outs live in cmd/gatewayd behind a Run shim (like the host agent).
package gwapply

import (
	"fmt"
	"sort"
	"strings"
)

// Peer is one host WireGuard peer from GET /gateway/peers.
type Peer struct {
	WGPubkey string `json:"wg_pubkey"`
	WGIP     string `json:"wg_ip"`
}

// DNAT is one public-port -> host WG IP forwarding rule.
type DNAT struct {
	PublicPort int    `json:"public_port"`
	WGIP       string `json:"wg_ip"`
	DestPort   int    `json:"dest_port"`
}

// Desired is the full gateway state served by the control plane.
type Desired struct {
	Generation string `json:"generation"`
	Unchanged  bool   `json:"unchanged"`
	Peers      []Peer `json:"peers"`
	DNAT       []DNAT `json:"dnat"`
}

// WireGuardPeers renders the `wg set <iface> peer ...` argument sets (one per
// peer), sorted for determinism. Each peer is allowed only its own /32 (a host
// cannot impersonate another's WG IP).
func WireGuardPeers(iface string, peers []Peer) [][]string {
	sorted := append([]Peer{}, peers...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].WGIP < sorted[j].WGIP })
	var out [][]string
	for _, p := range sorted {
		// persistent-keepalive keeps the gateway↔host tunnel — and the host's
		// consumer-NAT mapping in front of it — warm, so the first customer packet
		// after an idle gap doesn't wait on a fresh WireGuard handshake RTT before
		// the SSH byte can even start. 25s is the WireGuard-recommended interval.
		out = append(out, []string{"set", iface, "peer", p.WGPubkey, "allowed-ips", p.WGIP + "/32", "persistent-keepalive", "25"})
	}
	return out
}

// NftTable is the dynamic DNAT table name. Exported so gatewayd uses the identical name.
const NftTable = "nodehive_gw_dnat"

// NftRuleset renders the gateway's nft DNAT table: each public port is
// destination-NAT'd to the host's WG IP (same port; the host re-DNATs to the
// guest). Deterministic (sorted by port). This is the whole table — the gateway
// applies it atomically (`nft -f`), so it is also the source of truth.
func NftRuleset(wgIface string, dnats []DNAT) string {
	sorted := append([]DNAT{}, dnats...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].PublicPort < sorted[j].PublicPort })
	var b strings.Builder
	b.WriteString("# Managed by NodeHive gatewayd — do not edit by hand.\n")
	b.WriteString("table inet " + NftTable + " {\n")
	b.WriteString("  chain prerouting {\n")
	b.WriteString("    type nat hook prerouting priority dstnat;\n")
	for _, d := range sorted {
		fmt.Fprintf(&b, "    tcp dport %d dnat ip to %s:%d;\n", d.PublicPort, d.WGIP, d.DestPort)
	}
	b.WriteString("  }\n")
	b.WriteString("  chain postrouting {\n")
	b.WriteString("    type nat hook postrouting priority srcnat;\n")
	fmt.Fprintf(&b, "    oifname \"%s\" masquerade;\n", wgIface)
	b.WriteString("  }\n")
	// Forward chain: clamp every forwarded SYN's MSS down to the path MTU. The
	// customer's SYN enters the WireGuard tunnel (MTU ~1420) right here at the
	// gateway; without this clamp the two ends negotiate a ~1460 MSS off the
	// public 1500 link, then full-size guest segments hit the smaller tunnel and
	// fragment — or, behind a PMTUD blackhole, stall the session outright. The
	// host's netshim clamps the guest side; the gateway is the only hop that sees
	// (and must clamp) the customer's SYN. Same rule netshim uses. A filter base
	// chain coexists with the nat chains above in this single inet table, and its
	// policy accept is not final across the other hooks, so it opens nothing.
	b.WriteString("  chain forward {\n")
	b.WriteString("    type filter hook forward priority filter - 1; policy accept;\n")
	b.WriteString("    ct status dnat accept\n")
	b.WriteString("    tcp flags syn tcp option maxseg size set rt mtu\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String()
}

// Conn is one active connection: a renter source on a public port.
type Conn struct {
	PublicPort int
	SrcIP      string
}

func (c Conn) key() string { return fmt.Sprintf("%d|%s", c.PublicPort, c.SrcIP) }

// ConnEvent is an open/close delta for POST /gateway/connections.
type ConnEvent struct {
	Event      string `json:"event"` // open | close
	PublicPort int    `json:"public_port"`
	SrcIP      string `json:"src_ip"`
}

// DiffConnections compares the previous and current active sets and returns the
// open (new) and close (gone) events. Pure — the caller keeps `cur` as the next
// `prev`. Keyed by (port, src) so re-connects from the same IP are handled.
func DiffConnections(prev, cur []Conn) []ConnEvent {
	prevSet := map[string]Conn{}
	for _, c := range prev {
		prevSet[c.key()] = c
	}
	curSet := map[string]Conn{}
	for _, c := range cur {
		curSet[c.key()] = c
	}
	var events []ConnEvent
	var opened, closed []Conn
	for k, c := range curSet {
		if _, ok := prevSet[k]; !ok {
			opened = append(opened, c)
		}
	}
	for k, c := range prevSet {
		if _, ok := curSet[k]; !ok {
			closed = append(closed, c)
		}
	}
	sort.Slice(opened, func(i, j int) bool { return opened[i].key() < opened[j].key() })
	sort.Slice(closed, func(i, j int) bool { return closed[i].key() < closed[j].key() })
	for _, c := range opened {
		events = append(events, ConnEvent{"open", c.PublicPort, c.SrcIP})
	}
	for _, c := range closed {
		events = append(events, ConnEvent{"close", c.PublicPort, c.SrcIP})
	}
	return events
}

// ParseConntrack parses `conntrack -L -p tcp` into active renter connections.
// A DNAT gateway FORWARDS connections (it is not their TCP endpoint), so the
// kernel conntrack table — not `ss` — is the source of truth. Each ESTABLISHED
// line's ORIGINAL tuple carries the renter source (first src=) and the public
// port (first dport=). Only dports in the gateway's range are kept.
func ParseConntrack(out string, rangeStart, rangeEnd int) []Conn {
	var conns []Conn
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "tcp") || !strings.Contains(line, "ESTABLISHED") {
			continue
		}
		src := firstKV(line, "src=")
		port := atoiSafe(firstKV(line, "dport="))
		if src == "" || port < rangeStart || port > rangeEnd {
			continue
		}
		conns = append(conns, Conn{PublicPort: port, SrcIP: src})
	}
	return conns
}

// firstKV returns the value of the first "key=" token in s (space-delimited).
func firstKV(s, key string) string {
	i := strings.Index(s, key)
	if i < 0 {
		return ""
	}
	rest := s[i+len(key):]
	if j := strings.IndexByte(rest, ' '); j >= 0 {
		return rest[:j]
	}
	return rest
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// ParseSS parses `ss -Htn state established` output into active connections on
// the gateway's public ports. Lines look like:
//
//	ESTAB 0 0 10.0.0.5:20000 203.0.113.7:51514
//
// We take local-port = public port, peer-addr = renter source. Only ports in
// [rangeStart,rangeEnd] are kept (the gateway's DNAT space).
func ParseSS(out string, rangeStart, rangeEnd int) []Conn {
	var conns []Conn
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		peer := f[len(f)-1]
		local := f[len(f)-2]
		// A wildcard peer ('*') is a LISTEN socket, not a live connection —
		// robust across ss versions that do/don't print the state column.
		if strings.Contains(peer, "*") {
			continue
		}
		localPort := portOf(local)
		if localPort < rangeStart || localPort > rangeEnd {
			continue
		}
		src := hostOf(peer)
		if src == "" || src == "0.0.0.0" || src == "::" {
			continue
		}
		conns = append(conns, Conn{PublicPort: localPort, SrcIP: src})
	}
	return conns
}

func portOf(hostport string) int {
	i := strings.LastIndex(hostport, ":")
	if i < 0 {
		return 0
	}
	n := 0
	for _, r := range hostport[i+1:] {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func hostOf(hostport string) string {
	i := strings.LastIndex(hostport, ":")
	if i < 0 {
		return ""
	}
	return strings.Trim(hostport[:i], "[]")
}
