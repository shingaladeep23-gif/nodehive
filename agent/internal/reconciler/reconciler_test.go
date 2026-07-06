package reconciler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"nodehive/agent/internal/config"
	"nodehive/agent/internal/journal"
	"nodehive/agent/internal/netshim"
	"nodehive/agent/internal/pipeline"
	"nodehive/agent/internal/virtshim"
	"nodehive/agent/internal/wire"
)

const (
	uuidA = "0190b5a2-aaaa-7222-8333-0123456789aa"
	uuidB = "0190b5a2-bbbb-7222-8333-0123456789bb"
	uuidC = "0190b5a2-cccc-7222-8333-0123456789cc"
)

type fakeVirt struct {
	domains map[string]string
	started []string
}

func (v *fakeVirt) DomState(ctx context.Context, name string) (string, error) {
	st, ok := v.domains[name]
	if !ok {
		return "", virtshim.ErrDomainMissing
	}
	return st, nil
}
func (v *fakeVirt) ListDomains(ctx context.Context, runningOnly bool) ([]string, error) {
	var out []string
	for d, st := range v.domains {
		if !runningOnly || st == "running" {
			out = append(out, d)
		}
	}
	return out, nil
}
func (v *fakeVirt) DefineValidate(ctx context.Context, p string) error { return nil }
func (v *fakeVirt) Autostart(ctx context.Context, n string) error      { return nil }
func (v *fakeVirt) Start(ctx context.Context, n string) error {
	v.domains[n] = "running"
	v.started = append(v.started, n)
	return nil
}
func (v *fakeVirt) Destroy(ctx context.Context, n string) error {
	if _, ok := v.domains[n]; !ok {
		return fmt.Errorf("Domain not found")
	}
	v.domains[n] = "shut off"
	return nil
}
func (v *fakeVirt) UndefineNVRAM(ctx context.Context, n string) error {
	if _, ok := v.domains[n]; !ok {
		return fmt.Errorf("Domain not found")
	}
	delete(v.domains, n)
	return nil
}
func (v *fakeVirt) Reset(ctx context.Context, n string) error { return nil }
func (v *fakeVirt) NetUpdateDHCPHost(ctx context.Context, op, mac, ip string) error {
	return errors.New("no matching reservation") // tolerated by delete body
}
func (v *fakeVirt) ReleaseStaleLease(ctx context.Context, ip, keepMAC string) error { return nil }
func (v *fakeVirt) QemuImgOverlay(ctx context.Context, b, d string, s int) error    { return nil }
func (v *fakeVirt) QemuImgCreate(ctx context.Context, d string, s int) error        { return nil }
func (v *fakeVirt) CloudLocalds(ctx context.Context, s, u, m string) error          { return nil }

type fakeNet struct{ sets [][]netshim.Rule }

func (n *fakeNet) SetAll(ctx context.Context, rules []netshim.Rule) error {
	n.sets = append(n.sets, rules)
	return nil
}
func (n *fakeNet) RemoveInstance(ctx context.Context, port int) error         { return nil }
func (n *fakeNet) AddInstance(ctx context.Context, port int, ip string) error { return nil }

type fakeProbe struct{ ok bool }

func (p *fakeProbe) WaitSSHReady(ctx context.Context, d, ip string, t time.Duration) error {
	if !p.ok {
		return errors.New("down")
	}
	return nil
}
func (p *fakeProbe) Keyscan(ctx context.Context, ip string) []string { return nil }

func newRec(t *testing.T, v *fakeVirt) (*Reconciler, *fakeNet, *journal.Journal) {
	t.Helper()
	state := t.TempDir()
	j, err := journal.Open(filepath.Join(state, "journal"))
	if err != nil {
		t.Fatal(err)
	}
	n := &fakeNet{}
	cfg := config.Config{
		StateDir: state,
		GPUs:     []config.GPUSpec{{PCIAddress: "0000:01:00.0", AudioPCIAddress: "0000:01:00.1"}},
	}
	deps := pipeline.Deps{
		Virt: v, Net: n, Probe: &fakeProbe{ok: true}, J: noStep{}, Cfg: cfg,
		ImageOK: func(string) bool { return true }, ImagePath: func(s string) string { return s },
		DiskFree: func() (float64, error) { return 500, nil },
	}
	return &Reconciler{
		Virt: v, Net: n, Probe: &fakeProbe{ok: true}, J: j, Cfg: cfg,
		Deps: deps, Now: time.Now,
	}, n, j
}

type noStep struct{}

func (noStep) Step(c, n string) error { return nil }

// R1: two orphans + stale expectation ⇒ ZERO deletions + mass-orphan-blocked
// (host-agent plan r1_stale_expectation; the single test that protects
// customer VMs from a stale DB restore).
func TestR1TwoOrphansDeleteNothing(t *testing.T) {
	v := &fakeVirt{domains: map[string]string{
		"nh-" + uuidA: "running",
		"nh-" + uuidB: "running",
	}}
	rec, _, _ := newRec(t, v)
	drift := rec.Pass(context.Background(), nil, time.Now())
	if len(v.domains) != 2 {
		t.Fatalf("R1 BREACH: domains deleted: %v", v.domains)
	}
	if !hasKind(drift, "mass-orphan-blocked") {
		t.Fatalf("missing mass-orphan-blocked drift: %v", drift)
	}
}

// R1 staleness: ONE orphan but the expectation predates the journal's newest
// CREATE ⇒ delete nothing.
func TestR1StaleExpectationDeleteNothing(t *testing.T) {
	v := &fakeVirt{domains: map[string]string{"nh-" + uuidA: "running"}}
	rec, _, j := newRec(t, v)
	if err := j.Received("c1", "CREATE_VM", uuidA, json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	staleAt := time.Now().Add(-time.Hour) // expectation snapshot older than the CREATE
	drift := rec.Pass(context.Background(), nil, staleAt)
	if len(v.domains) != 1 {
		t.Fatalf("R1 BREACH on stale expectation: %v", v.domains)
	}
	if !hasKind(drift, "mass-orphan-blocked") {
		t.Fatalf("missing mass-orphan-blocked drift: %v", drift)
	}
}

// Exactly one fresh orphan is cleaned (cap = 1, R-16 confirmed for V1).
func TestSingleFreshOrphanCleaned(t *testing.T) {
	v := &fakeVirt{domains: map[string]string{"nh-" + uuidA: "running"}}
	rec, _, _ := newRec(t, v)
	drift := rec.Pass(context.Background(), nil, time.Now())
	if len(v.domains) != 0 {
		t.Fatalf("single orphan should be cleaned: %v", v.domains)
	}
	if !hasKind(drift, "orphan-cleaned") {
		t.Fatalf("missing orphan-cleaned drift: %v", drift)
	}
}

// Expected-RUNNING but shut off ⇒ restarted + vm-shut-off drift; missing ⇒
// vm-missing drift, never self-recreated.
func TestDriftCorrection(t *testing.T) {
	v := &fakeVirt{domains: map[string]string{"nh-" + uuidA: "shut off"}}
	rec, n, _ := newRec(t, v)
	expected := []wire.ExpectedInstance{
		{InstanceID: uuidA, State: "RUNNING", SSHPort: 20000, GPUPCIAddress: "0000:01:00.0"},
		{InstanceID: uuidC, State: "RUNNING", SSHPort: 20001, GPUPCIAddress: "0000:01:00.0"},
	}
	drift := rec.Pass(context.Background(), expected, time.Now())
	if v.domains["nh-"+uuidA] != "running" {
		t.Fatal("shut-off expected VM must be restarted")
	}
	if !hasKind(drift, "vm-shut-off") || !hasKindFor(drift, "vm-missing", uuidC) {
		t.Fatalf("drift wrong: %v", drift)
	}
	if _, exists := v.domains["nh-"+uuidC]; exists {
		t.Fatal("reconciler must NEVER self-recreate a missing VM")
	}
	// (4) the nft table was rebuilt from expectation.
	if len(n.sets) == 0 {
		t.Fatal("inet nodehive must be rebuilt every pass (reconcile is persistence, R-20)")
	}
	last := n.sets[len(n.sets)-1]
	if len(last) != 2 {
		t.Fatalf("rebuild must carry every expected instance: %v", last)
	}
}

// Unreachable expected-RUNNING VM emits vm-unreachable (CTO ruling HA-Q5).
func TestVMUnreachableDrift(t *testing.T) {
	v := &fakeVirt{domains: map[string]string{"nh-" + uuidA: "running"}}
	rec, _, _ := newRec(t, v)
	rec.Probe = &fakeProbe{ok: false}
	expected := []wire.ExpectedInstance{{InstanceID: uuidA, State: "RUNNING", SSHPort: 20000, GPUPCIAddress: "0000:01:00.0"}}
	drift := rec.Pass(context.Background(), expected, time.Now())
	if !hasKindFor(drift, "vm-unreachable", uuidA) {
		t.Fatalf("missing vm-unreachable: %v", drift)
	}
}

// TestNeighborSurvivesChurn — R-32's "single test that would otherwise let a
// broken V1 ship": churning one instance must not disturb the survivor's domain
// or its DNAT rule across the atomic nft rebuild.
func TestNeighborSurvivesChurn(t *testing.T) {
	v := &fakeVirt{domains: map[string]string{
		"nh-" + uuidA: "running",
		"nh-" + uuidB: "running",
	}}
	rec, n, _ := newRec(t, v)
	expA := wire.ExpectedInstance{InstanceID: uuidA, State: "RUNNING", SSHPort: 20000, GPUPCIAddress: "0000:01:00.0"}
	expB := wire.ExpectedInstance{InstanceID: uuidB, State: "RUNNING", SSHPort: 20001, GPUPCIAddress: "0000:01:00.0"}

	// Pass 1: both expected + running.
	rec.Pass(context.Background(), []wire.ExpectedInstance{expA, expB}, time.Now())
	if v.domains["nh-"+uuidA] != "running" || v.domains["nh-"+uuidB] != "running" {
		t.Fatalf("both must be running after pass 1: %v", v.domains)
	}

	// Pass 2: churn B (no longer expected). The survivor A must be untouched and
	// its DNAT rule must persist through the atomic rebuild.
	rec.Pass(context.Background(), []wire.ExpectedInstance{expA}, time.Now())
	if v.domains["nh-"+uuidA] != "running" {
		t.Fatalf("survivor A must stay running through B's churn: %v", v.domains)
	}
	last := n.sets[len(n.sets)-1]
	if len(last) != 1 || last[0].SSHPort != 20000 {
		t.Fatalf("survivor A's DNAT (port 20000) must persist the atomic rebuild; got %v", last)
	}
}

func hasKind(ds []wire.DriftEntry, kind string) bool {
	for _, d := range ds {
		if d.Kind == kind {
			return true
		}
	}
	return false
}

func hasKindFor(ds []wire.DriftEntry, kind, id string) bool {
	for _, d := range ds {
		if d.Kind == kind && d.InstanceID == id {
			return true
		}
	}
	return false
}

var _ = os.Remove // silence unused import if assertions change
