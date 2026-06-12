package netshim

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Golden ruleset (host-agent plan: netshim_ruleset_golden — byte-stable §5.4 shape).
func TestBuildRulesetGolden(t *testing.T) {
	got := BuildRuleset("wg0", []Rule{
		{SSHPort: 20001, VMIP: "192.168.122.101"},
		{SSHPort: 20000, VMIP: "192.168.122.100"},
	})
	want := `flush table inet nodehive
table inet nodehive {
  chain prerouting {
    type nat hook prerouting priority dstnat; policy accept;
    iif "wg0" tcp dport 20000 dnat ip to 192.168.122.100:22
    iif "wg0" tcp dport 20001 dnat ip to 192.168.122.101:22
  }
  chain forward {
    type filter hook forward priority filter - 1; policy accept;
    ct status dnat accept
    tcp flags syn tcp option maxseg size set rt mtu
  }
}
`
	if got != want {
		t.Fatalf("ruleset drift:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

type fakeNft struct {
	live    map[int]string // current DNAT state reported by `nft list`
	applies []string
	baseOut string
	baseErr error
}

func (f *fakeNft) run(ctx context.Context, stdin, name string, args ...string) (string, string, error) {
	cmd := name + " " + strings.Join(args, " ")
	switch {
	case strings.HasPrefix(cmd, "nft -f"):
		f.applies = append(f.applies, stdin)
		return "", "", nil
	case cmd == "nft list table inet nodehive":
		var b strings.Builder
		for p, ip := range f.live {
			b.WriteString("    iif \"wg0\" tcp dport ")
			b.WriteString(itoa(p))
			b.WriteString(" dnat ip to " + ip + ":22\n")
		}
		return b.String(), "", nil
	case cmd == "nft list table inet nodehive_base":
		return f.baseOut, "", f.baseErr
	}
	return "", "", errors.New("unexpected: " + cmd)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}

// PORT_CONFLICT guard: existing DNAT at a DIFFERENT IP ⇒ hard error, no
// overwrite (§2.3).
func TestPortConflictGuard(t *testing.T) {
	f := &fakeNft{live: map[int]string{20000: "192.168.122.105"}}
	m := NewManager(&Shim{Run: f.run, WGInterface: "wg0"})
	err := m.AddInstance(context.Background(), 20000, "192.168.122.100")
	if !errors.Is(err, ErrPortConflict) {
		t.Fatalf("want ErrPortConflict, got %v", err)
	}
	if len(f.applies) != 0 {
		t.Fatal("conflict must never apply a ruleset (no overwrite)")
	}
	// Same IP is not a conflict (idempotent re-add).
	f2 := &fakeNft{live: map[int]string{20000: "192.168.122.100"}}
	m2 := NewManager(&Shim{Run: f2.run, WGInterface: "wg0"})
	if err := m2.AddInstance(context.Background(), 20000, "192.168.122.100"); err != nil {
		t.Fatalf("same-IP re-add must pass: %v", err)
	}
}

// Every mutation is a full atomic rebuild.
func TestManagerAtomicRebuilds(t *testing.T) {
	f := &fakeNft{live: map[int]string{}}
	m := NewManager(&Shim{Run: f.run, WGInterface: "wg0"})
	ctx := context.Background()
	if err := m.AddInstance(ctx, 20000, "192.168.122.100"); err != nil {
		t.Fatal(err)
	}
	if err := m.AddInstance(ctx, 20001, "192.168.122.101"); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveInstance(ctx, 20000); err != nil {
		t.Fatal(err)
	}
	if len(f.applies) != 3 {
		t.Fatalf("want 3 atomic applies, got %d", len(f.applies))
	}
	last := f.applies[2]
	if strings.Contains(last, "20000") || !strings.Contains(last, "20001") {
		t.Fatalf("final ruleset wrong:\n%s", last)
	}
	if !strings.HasPrefix(last, "add table inet nodehive\nflush table inet nodehive\n") {
		t.Fatalf("apply must be the atomic flush+rebuild form:\n%s", last)
	}
}

// F-HA-2: a flushed/damaged isolation table must be detected.
func TestAuditBase(t *testing.T) {
	ok := &fakeNft{baseOut: "table inet nodehive_base {\n  chain input {...}\n  chain forward {...}\n}"}
	s := &Shim{Run: ok.run, WGInterface: "wg0"}
	if err := s.AuditBase(context.Background()); err != nil {
		t.Fatalf("healthy base table flagged: %v", err)
	}
	missing := &fakeNft{baseErr: errors.New("No such file or directory")}
	s2 := &Shim{Run: missing.run, WGInterface: "wg0"}
	if err := s2.AuditBase(context.Background()); err == nil {
		t.Fatal("missing base table must fail the audit (F-HA-2)")
	}
	flushed := &fakeNft{baseOut: "table inet nodehive_base {\n}"}
	s3 := &Shim{Run: flushed.run, WGInterface: "wg0"}
	if err := s3.AuditBase(context.Background()); err == nil {
		t.Fatal("chainless base table must fail the audit")
	}
}
