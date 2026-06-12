// Package reconciler is the SEPARATE safety-critical module (audit #3,
// R-16 R1): it compares libvirt reality against the control plane's
// expected_instances and corrects drift. The R1 mass-orphan cap is the single
// technical backstop against a stale DB restore mass-deleting customer VMs:
// at most ONE orphan cleaned per pass, ZERO if there is more than one
// candidate OR the expectation predates the journal's newest CREATE.
package reconciler

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"nodehive/agent/internal/config"
	"nodehive/agent/internal/journal"
	"nodehive/agent/internal/netshim"
	"nodehive/agent/internal/pipeline"
	"nodehive/agent/internal/virtshim"
	"nodehive/agent/internal/wire"
)

type Virt interface {
	pipeline.Virt
	ListDomains(ctx context.Context, runningOnly bool) ([]string, error)
}

type NetManager interface {
	SetAll(ctx context.Context, rules []netshim.Rule) error
	RemoveInstance(ctx context.Context, port int) error
	AddInstance(ctx context.Context, port int, vmIP string) error
}

type Reconciler struct {
	Virt  Virt
	Net   NetManager
	Probe pipeline.Probe
	J     *journal.Journal
	Cfg   config.Config
	// AuditBase asserts inet nodehive_base (F-HA-2); netshim.Shim.AuditBase.
	AuditBase func(ctx context.Context) error
	// PipelineDeps for the orphan-clean delete body.
	Deps pipeline.Deps
	// ExpectedAt timestamps the expectation snapshot (heartbeat receipt time);
	// the R1 staleness guard compares it to the journal's newest CREATE.
	Now func() time.Time
}

// Pass runs one reconcile (§3.5 step 4): (1) interrupted commands are the
// executor's (journal redelivery); (2) orphans under the R1 cap; (3) expected
// VMs shut-off -> start, missing -> drift, NEVER self-recreate; (4) atomic
// rebuild of inet nodehive from expectation; (5) DHCP re-assertion rides the
// rebuild; (6) SSH re-probe -> vm-unreachable (CTO ruling HA-Q5). Returns
// drift entries to ride the next heartbeats.
func (r *Reconciler) Pass(ctx context.Context, expected []wire.ExpectedInstance, expectedAt time.Time) []wire.DriftEntry {
	var drift []wire.DriftEntry

	expectedByDomain := map[string]wire.ExpectedInstance{}
	for _, e := range expected {
		expectedByDomain["nh-"+e.InstanceID] = e
	}

	// (2) Orphan domains: nh-* present locally but absent from expectation.
	all, err := r.Virt.ListDomains(ctx, false)
	if err != nil {
		log.Printf("reconciler: list domains: %v", err)
	} else {
		var orphans []string
		for _, dom := range all {
			if _, ok := expectedByDomain[dom]; !ok {
				orphans = append(orphans, dom)
			}
		}
		drift = append(drift, r.cleanOrphans(ctx, orphans, expectedAt)...)
	}

	// (3) Expected state vs reality.
	for _, e := range expected {
		dom := "nh-" + e.InstanceID
		st, err := r.Virt.DomState(ctx, dom)
		if errors.Is(err, virtshim.ErrDomainMissing) {
			if e.State == "RUNNING" {
				// Never self-recreate — the control plane redelivers CREATE.
				drift = append(drift, wire.DriftEntry{InstanceID: e.InstanceID, Kind: "vm-missing"})
			}
			continue
		}
		if err != nil {
			log.Printf("reconciler: domstate %s: %v", dom, err)
			continue
		}
		if e.State == "RUNNING" && strings.HasPrefix(st, "shut") {
			if err := r.Virt.Start(ctx, dom); err != nil {
				log.Printf("reconciler: restart %s: %v", dom, err)
			}
			drift = append(drift, wire.DriftEntry{InstanceID: e.InstanceID, Kind: "vm-shut-off"})
		}
	}

	// (4)+(5) Atomic rebuild of inet nodehive from expectation; the DHCP
	// reservations are re-asserted by re-adding any missing static host
	// entries (idempotent adds tolerated).
	var rules []netshim.Rule
	for _, e := range expected {
		ip, ok := r.Cfg.VMIPForGPU(e.GPUPCIAddress)
		if !ok {
			if e.GPUPCIAddress == "" {
				ip = "192.168.122.100"
			} else {
				log.Printf("reconciler: expectation %s names unknown gpu %s", e.InstanceID, e.GPUPCIAddress)
				continue
			}
		}
		rules = append(rules, netshim.Rule{SSHPort: e.SSHPort, VMIP: ip})
	}
	if err := r.Net.SetAll(ctx, rules); err != nil {
		log.Printf("reconciler: nft rebuild: %v", err)
	}
	if r.AuditBase != nil {
		if err := r.AuditBase(ctx); err != nil {
			// A flushed isolation table must never fail silent (F-HA-2).
			log.Printf("reconciler: BASE TABLE AUDIT FAILED: %v", err)
			drift = append(drift, wire.DriftEntry{Kind: "port-conflict"})
		}
	}

	// (6) Re-probe SSH for expected-RUNNING VMs (HA-Q5: vm-unreachable).
	for _, e := range expected {
		if e.State != "RUNNING" {
			continue
		}
		ip, ok := r.Cfg.VMIPForGPU(e.GPUPCIAddress)
		if !ok {
			ip = "192.168.122.100"
		}
		if err := r.Probe.WaitSSHReady(ctx, "nh-"+e.InstanceID, ip, 10*time.Second); err != nil {
			drift = append(drift, wire.DriftEntry{InstanceID: e.InstanceID, Kind: "vm-unreachable"})
		}
	}
	return drift
}

// cleanOrphans enforces R1: >1 candidate => delete NOTHING + mass-orphan-
// blocked; stale expectation (older than the journal's newest CREATE) =>
// delete NOTHING; exactly one fresh candidate => clean it (full delete body).
func (r *Reconciler) cleanOrphans(ctx context.Context, orphans []string, expectedAt time.Time) []wire.DriftEntry {
	if len(orphans) == 0 {
		return nil
	}
	if len(orphans) > 1 {
		log.Printf("reconciler: R1 CAP: %d orphan candidates (%v) — deleting NOTHING; founder ack required", len(orphans), orphans)
		return []wire.DriftEntry{{Kind: "mass-orphan-blocked"}}
	}
	newestCreate, err := r.J.NewestCreateAt()
	if err == nil && !newestCreate.IsZero() && expectedAt.Before(newestCreate) {
		log.Printf("reconciler: R1 CAP: expectation (%s) predates newest journaled CREATE (%s) — stale DB suspected; deleting NOTHING",
			expectedAt.Format(time.RFC3339), newestCreate.Format(time.RFC3339))
		return []wire.DriftEntry{{Kind: "mass-orphan-blocked"}}
	}
	dom := orphans[0]
	vmName := strings.TrimPrefix(dom, "nh-")
	log.Printf("reconciler: cleaning single orphan %s", dom)
	if err := pipeline.Delete(ctx, r.Deps, "", wire.DeletePayload{VMName: vmName}); err != nil {
		log.Printf("reconciler: orphan clean %s: %v", dom, err)
		return nil // retry next pass; do not report cleaned
	}
	return []wire.DriftEntry{{InstanceID: vmName, Kind: "orphan-cleaned"}}
}

// Run executes Pass at start and every interval (5 min — the audit), pulling
// the freshest expectation snapshot from getExpected.
func (r *Reconciler) Run(ctx context.Context, interval time.Duration,
	getExpected func() ([]wire.ExpectedInstance, time.Time), report func([]wire.DriftEntry)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		exp, at := getExpected()
		if !at.IsZero() {
			report(r.Pass(ctx, exp, at))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
