package gwapply

import (
	"strings"
	"testing"
)

func TestWireGuardPeersDeterministicAnd32(t *testing.T) {
	peers := []Peer{{"pubB", "10.77.0.3"}, {"pubA", "10.77.0.2"}}
	got := WireGuardPeers("wg0", peers)
	if len(got) != 2 {
		t.Fatalf("want 2 peer arg-sets, got %d", len(got))
	}
	// Sorted by WG IP → pubA (…0.2) first; allowed-ips is a /32.
	if got[0][3] != "pubA" || got[0][5] != "10.77.0.2/32" {
		t.Fatalf("peer 0 wrong: %v", got[0])
	}
	if got[1][5] != "10.77.0.3/32" {
		t.Fatalf("peer must be locked to its own /32: %v", got[1])
	}
}

func TestNftRulesetDNAT(t *testing.T) {
	rs := NftRuleset("wg0", []DNAT{{20005, "10.77.0.9", 20005}, {20001, "10.77.0.2", 20001}})
	if !strings.Contains(rs, "table inet nodehive_gw") {
		t.Fatal("missing table")
	}
	// Sorted by port: 20001 before 20005.
	i1 := strings.Index(rs, "tcp dport 20001 dnat ip to 10.77.0.2:20001")
	i5 := strings.Index(rs, "tcp dport 20005 dnat ip to 10.77.0.9:20005")
	if i1 < 0 || i5 < 0 || i1 > i5 {
		t.Fatalf("DNAT rules wrong/unordered:\n%s", rs)
	}
	if !strings.Contains(rs, `oifname "wg0" masquerade`) {
		t.Fatal("missing masquerade out the WG iface")
	}
}

func TestDiffConnections(t *testing.T) {
	prev := []Conn{{20000, "1.1.1.1"}, {20001, "2.2.2.2"}}
	cur := []Conn{{20001, "2.2.2.2"}, {20002, "3.3.3.3"}} // 20000 closed, 20002 opened
	ev := DiffConnections(prev, cur)
	if len(ev) != 2 {
		t.Fatalf("want 1 open + 1 close, got %d: %+v", len(ev), ev)
	}
	if ev[0].Event != "open" || ev[0].PublicPort != 20002 {
		t.Fatalf("open event wrong: %+v", ev[0])
	}
	if ev[1].Event != "close" || ev[1].PublicPort != 20000 {
		t.Fatalf("close event wrong: %+v", ev[1])
	}
	// No change → no events.
	if len(DiffConnections(cur, cur)) != 0 {
		t.Fatal("identical sets must yield no events")
	}
	// Same port, different source = a close + an open (reconnect).
	ev2 := DiffConnections([]Conn{{20000, "1.1.1.1"}}, []Conn{{20000, "9.9.9.9"}})
	if len(ev2) != 2 {
		t.Fatalf("reconnect from a new IP must be close+open, got %+v", ev2)
	}
}

func TestParseSS(t *testing.T) {
	out := `ESTAB 0 0 10.0.0.5:20000 203.0.113.7:51514
ESTAB 0 0 10.0.0.5:22 198.51.100.2:40000
ESTAB 0 0 10.0.0.5:20005 203.0.113.9:33210
LISTEN 0 128 0.0.0.0:20000 0.0.0.0:*`
	conns := ParseSS(out, 20000, 59999)
	if len(conns) != 2 {
		t.Fatalf("want 2 in-range established conns (port 22 + LISTEN excluded), got %d: %+v", len(conns), conns)
	}
	if conns[0].PublicPort != 20000 || conns[0].SrcIP != "203.0.113.7" {
		t.Fatalf("conn 0 wrong: %+v", conns[0])
	}
	if conns[1].PublicPort != 20005 || conns[1].SrcIP != "203.0.113.9" {
		t.Fatalf("conn 1 wrong: %+v", conns[1])
	}
}
