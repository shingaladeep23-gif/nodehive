// Package netshim owns nft table `inet nodehive` ONLY (R-20): per-VM DNAT +
// forward accept at priority filter−1 + MSS clamp, applied as one atomic
// `nft -f` full-table rebuild. NO on-disk persistence — reconcile is the
// persistence mechanism. The audit also asserts `inet nodehive_base` (F-HA-2).
package netshim

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"nodehive/agent/internal/run"
)

// ErrPortConflict: an existing DNAT rule for the port points at a DIFFERENT
// IP — hard error + `port-conflict` drift; never overwrite, never re-pick.
var ErrPortConflict = fmt.Errorf("port conflict")

// Rule is one instance's DNAT mapping.
type Rule struct {
	SSHPort int
	VMIP    string
}

type Shim struct {
	Run         run.StdinRunner
	WGInterface string // wg0
}

// BuildRuleset renders the complete `inet nodehive` table for the given
// rules. Deterministic output (sorted by port) — golden-testable.
func BuildRuleset(wgIface string, rules []Rule) string {
	sorted := append([]Rule(nil), rules...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].SSHPort < sorted[j].SSHPort })
	var b strings.Builder
	b.WriteString("flush table inet nodehive\n")
	b.WriteString("table inet nodehive {\n")
	b.WriteString("  chain prerouting {\n")
	b.WriteString("    type nat hook prerouting priority dstnat; policy accept;\n")
	for _, r := range sorted {
		fmt.Fprintf(&b, "    iif \"%s\" tcp dport %d dnat ip to %s:22\n", wgIface, r.SSHPort, r.VMIP)
	}
	b.WriteString("  }\n")
	b.WriteString("  chain forward {\n")
	// filter-1: evaluates before libvirt's reject — the #1 trap, structurally closed (§5.4).
	b.WriteString("    type filter hook forward priority filter - 1; policy accept;\n")
	b.WriteString("    ct status dnat accept\n")
	b.WriteString("    tcp flags syn tcp option maxseg size set rt mtu\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String()
}

// Apply replaces the whole table atomically via `nft -f -` (stdin — never a
// file, R-20). An add or remove is always a full rebuild — atomicity by
// construction.
func (s *Shim) Apply(ctx context.Context, rules []Rule) error {
	ruleset := "add table inet nodehive\n" + BuildRuleset(s.WGInterface, rules)
	if _, _, err := s.Run(ctx, ruleset, "nft", "-f", "-"); err != nil {
		return fmt.Errorf("netshim: atomic apply: %w", err)
	}
	return nil
}

// CurrentDNAT parses the live table's port→IP map (for the conflict guard).
func (s *Shim) CurrentDNAT(ctx context.Context) (map[int]string, error) {
	out, _, err := s.Run(ctx, "", "nft", "list", "table", "inet", "nodehive")
	if err != nil {
		// Missing table = empty map; the first Apply creates it.
		if strings.Contains(err.Error(), "No such file or directory") {
			return map[int]string{}, nil
		}
		return nil, err
	}
	return parseDNAT(out), nil
}

func parseDNAT(ruleset string) map[int]string {
	m := map[int]string{}
	for _, line := range strings.Split(ruleset, "\n") {
		fields := strings.Fields(line)
		// ... tcp dport <p> dnat ip to <ip>:22
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "dport" {
				var port int
				if _, err := fmt.Sscanf(fields[i+1], "%d", &port); err != nil {
					break
				}
				for j := i; j+1 < len(fields); j++ {
					if fields[j] == "to" {
						ip := strings.Split(fields[j+1], ":")[0]
						m[port] = ip
					}
				}
			}
		}
	}
	return m
}

// CheckPortConflict enforces the PORT_CONFLICT guard against the live table.
func (s *Shim) CheckPortConflict(ctx context.Context, port int, vmIP string) error {
	cur, err := s.CurrentDNAT(ctx)
	if err != nil {
		return err
	}
	if ip, ok := cur[port]; ok && ip != vmIP {
		return fmt.Errorf("%w: port %d already DNATs to %s (wanted %s)", ErrPortConflict, port, ip, vmIP)
	}
	return nil
}

// AuditBase asserts `inet nodehive_base` exists with its input+forward chains
// (F-HA-2): a flushed isolation table must never fail silent while DNAT keeps
// working.
func (s *Shim) AuditBase(ctx context.Context) error {
	out, _, err := s.Run(ctx, "", "nft", "list", "table", "inet", "nodehive_base")
	if err != nil {
		return fmt.Errorf("netshim: nodehive_base missing: %w", err)
	}
	for _, chain := range []string{"chain input", "chain forward"} {
		if !strings.Contains(out, chain) {
			return fmt.Errorf("netshim: nodehive_base lacks %q — isolation table damaged", chain)
		}
	}
	return nil
}

// AuditTenants asserts the DNAT/tenant table `inet nodehive` exists (the second
// table of the two-table model). Attestation input (Track S #5): a deleted
// tenant table means per-instance isolation rules are gone.
func (s *Shim) AuditTenants(ctx context.Context) error {
	if _, _, err := s.Run(ctx, "", "nft", "list", "table", "inet", "nodehive"); err != nil {
		return fmt.Errorf("netshim: nodehive tenant table missing: %w", err)
	}
	return nil
}

// Manager tracks the desired rule set in memory (the ONLY copy — reconcile is
// persistence, R-20) and rebuilds the table on every change.
type Manager struct {
	Shim  *Shim
	mu    sync.Mutex
	rules map[int]string // port -> vm_ip
}

func NewManager(s *Shim) *Manager {
	return &Manager{Shim: s, rules: map[int]string{}}
}

// AddInstance applies the PORT_CONFLICT guard against the LIVE table, then
// rebuilds with the new rule.
func (m *Manager) AddInstance(ctx context.Context, port int, vmIP string) error {
	if err := m.Shim.CheckPortConflict(ctx, port, vmIP); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules[port] = vmIP
	return m.Shim.Apply(ctx, m.snapshotLocked())
}

func (m *Manager) RemoveInstance(ctx context.Context, port int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rules, port)
	return m.Shim.Apply(ctx, m.snapshotLocked())
}

// SetAll replaces the whole desired set (reconcile path: rebuilt from
// expected_instances).
func (m *Manager) SetAll(ctx context.Context, rules []Rule) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules = map[int]string{}
	for _, r := range rules {
		m.rules[r.SSHPort] = r.VMIP
	}
	return m.Shim.Apply(ctx, m.snapshotLocked())
}

func (m *Manager) snapshotLocked() []Rule {
	out := make([]Rule, 0, len(m.rules))
	for p, ip := range m.rules {
		out = append(out, Rule{SSHPort: p, VMIP: ip})
	}
	return out
}
