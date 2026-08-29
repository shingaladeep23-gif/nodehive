// Package heartbeat assembles the 15 s report (all R-08 fields) and stores
// the mandatory full expected_instances response — the reconcile expectation
// channel every power-loss recovery path consumes.
package heartbeat

import (
	"context"
	"log"
	"sync"
	"time"

	"nodehive/agent/internal/wire"
)

// Sources provides every report field; nil funcs report zero values.
type Sources struct {
	AgentVersion string
	RunningVMs   func(ctx context.Context) ([]string, error)
	HandshakeAge func() int
	DiskUsage    func() (freeGB, totalGB float64, err error)
	Preflight    func(ctx context.Context) []string
	ImagesOK     func() []string
	// Attestation returns the measured-config report (Track S #5); nil omits
	// the field entirely (pre-#5 wire shape).
	Attestation func(ctx context.Context) *wire.Attestation
}

// Drift accumulates drift entries between heartbeats. mass-orphan-blocked is
// STICKY: it rides every heartbeat until Clear("mass-orphan-blocked") —
// founder ack — per R-16.
type Drift struct {
	mu     sync.Mutex
	queued []wire.DriftEntry
	sticky map[string]wire.DriftEntry
}

func (d *Drift) Add(entries ...wire.DriftEntry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, e := range entries {
		if e.Kind == "mass-orphan-blocked" {
			if d.sticky == nil {
				d.sticky = map[string]wire.DriftEntry{}
			}
			d.sticky[e.Kind] = e
			continue
		}
		d.queued = append(d.queued, e)
	}
}

// Drain returns queued one-shot entries plus all sticky entries.
func (d *Drift) Drain() []wire.DriftEntry {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := d.queued
	d.queued = nil
	for _, e := range d.sticky {
		out = append(out, e)
	}
	if out == nil {
		out = []wire.DriftEntry{}
	}
	return out
}

func (d *Drift) Clear(kind string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.sticky, kind)
}

// Expectation stores the latest full expected_instances snapshot + when it
// was received (the R1 staleness reference input).
type Expectation struct {
	mu   sync.Mutex
	list []wire.ExpectedInstance
	at   time.Time
}

func (e *Expectation) Set(list []wire.ExpectedInstance, at time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.list, e.at = list, at
}

func (e *Expectation) Get() ([]wire.ExpectedInstance, time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.list, e.at
}

type Beater struct {
	Client  *wire.Client
	Sources Sources
	Drift   *Drift
	Exp     *Expectation
	// OnAuthRevoked fires on 401 (R-18 pairing).
	OnAuthRevoked func()
	// OnTunnel is the tunnel-parameter refresh seam (WIN-1). It fires ONLY
	// when the control plane actually sent params this beat; a nil response
	// means "nothing said", never "revoked", so the callback is skipped and a
	// running tunnel is left strictly alone. nil OnTunnel = the agent does not
	// manage its own tunnel (every Linux host today: the installer owns
	// wg0.conf and the agent must never rewrite it).
	OnTunnel func(*wire.TunnelParams)
}

func (b *Beater) beat(ctx context.Context) {
	req := wire.HeartbeatRequest{
		AgentVersion:    b.Sources.AgentVersion,
		RunningVMs:      []string{},
		PreflightErrors: []string{},
		Drift:           b.Drift.Drain(),
		ImagesOK:        []string{},
	}
	if b.Sources.RunningVMs != nil {
		if vms, err := b.Sources.RunningVMs(ctx); err == nil && vms != nil {
			req.RunningVMs = vms
		}
	}
	if b.Sources.HandshakeAge != nil {
		req.WGHandshakeAgeS = b.Sources.HandshakeAge()
	}
	if b.Sources.DiskUsage != nil {
		if free, total, err := b.Sources.DiskUsage(); err == nil {
			req.DiskFreeGB, req.DiskTotalGB = free, total
		}
	}
	if b.Sources.Preflight != nil {
		if errs := b.Sources.Preflight(ctx); errs != nil {
			req.PreflightErrors = errs
		}
	}
	if b.Sources.ImagesOK != nil {
		if ok := b.Sources.ImagesOK(); ok != nil {
			req.ImagesOK = ok
		}
	}
	if b.Sources.Attestation != nil {
		req.Attestation = b.Sources.Attestation(ctx)
	}
	expected, tunnel, err := b.Client.Heartbeat(ctx, req)
	if err != nil {
		if err == wire.ErrUnauthorized && b.OnAuthRevoked != nil {
			b.OnAuthRevoked()
			return
		}
		// Failed heartbeat: re-queue the drift we drained so it is not lost.
		b.Drift.Add(req.Drift...)
		log.Printf("heartbeat: %v", err)
		return
	}
	b.Exp.Set(expected, time.Now().UTC())
	// Tunnel refresh (WIN-1). Only on a non-nil payload: absence is silence,
	// not revocation.
	if tunnel != nil && b.OnTunnel != nil {
		b.OnTunnel(tunnel)
	}
}

func (b *Beater) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	b.beat(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			b.beat(ctx)
		}
	}
}
