// Package alerter is the §2.1 in-monolith alert loop (1-min cycle; R-16 R3 +
// R-36). It consumes the host-health columns the agent already populates
// (wg_handshake_age_s, preflight_errors, drift, disk_*) plus host lifecycle,
// emits edge-triggered events into the append-only events table (the billing
// ledger — down/up pairs make outage windows computable, R-30/R-25) and a
// founder email via the SES seam (mailer). Every cycle pings an external
// dead-man healthcheck so a wedged alerter is itself alerted (R-36).
//
// Edge detection uses the events table as the source of truth (restart-safe):
// a condition fires only when the latest of its {down,up} pair is not already
// "down"; it clears (emits the up event) when the condition goes away. The
// injected clock (RunPass(now)) keeps tests deterministic, mirroring the sweeper.
package alerter

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/domain"
	"nodehive/controlplane/internal/mailer"
	"nodehive/controlplane/internal/store"
)

const (
	heartbeatFresh = 60 * time.Second // R-17 control-path freshness
	tunnelStaleS   = 300              // R-17 wg_handshake_age_s threshold
	offlineAlert   = 5 * time.Minute  // founder email after OFFLINE > 5 min

	diskWarnGB  = 150.0
	diskWarnPct = 0.15
	diskCritGB  = 75.0
	diskCritPct = 0.08
	diskEmergGB = 20.0
)

type Alerter struct {
	St       *store.Store
	Mail     mailer.Mailer
	Interval time.Duration
	PingURL  string // healthchecks.io dead-man (R-36); empty = skip
	HTTP     *http.Client
}

func New(st *store.Store, mail mailer.Mailer, interval time.Duration, pingURL string) *Alerter {
	return &Alerter{St: st, Mail: mail, Interval: interval, PingURL: pingURL,
		HTTP: &http.Client{Timeout: 10 * time.Second}}
}

func (a *Alerter) Run(ctx context.Context) {
	t := time.NewTicker(a.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := a.RunPass(ctx, time.Now().UTC()); err != nil {
				log.Printf("alerter: %v", err)
			}
		}
	}
}

type hostRow struct {
	id         string
	status     string
	hb         *time.Time
	wg         *int
	free       *float64
	total      *float64
	peLen      int
	driftLen   int
	attestedOK *bool // NULL = never attested (pre-#5 agent): no edge fires
	// attestReason distinguishes a tampered host from one merely running an
	// unapproved build (migration 0017); only the former earns the teeth.
	attestReason *string
	quarantined  *time.Time
}

// RunPass evaluates every host once at the injected clock and pings the dead-man.
func (a *Alerter) RunPass(ctx context.Context, now time.Time) error {
	rows, err := a.St.Pool.Query(ctx, `SELECT id::text, status, last_heartbeat_at, wg_handshake_age_s,
		disk_free_gb, disk_total_gb, jsonb_array_length(preflight_errors), jsonb_array_length(drift),
		attested_ok, attestation_reason, quarantined_at
		FROM hosts WHERE status IN ('ONLINE','DRAINING','OFFLINE')`)
	if err != nil {
		return err
	}
	var hosts []hostRow
	for rows.Next() {
		var h hostRow
		if err := rows.Scan(&h.id, &h.status, &h.hb, &h.wg, &h.free, &h.total, &h.peLen, &h.driftLen,
			&h.attestedOK, &h.attestReason, &h.quarantined); err != nil {
			rows.Close()
			return err
		}
		hosts = append(hosts, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	var errs []error
	for _, h := range hosts {
		if err := a.evalHost(ctx, now, h); err != nil {
			errs = append(errs, fmt.Errorf("host %s: %w", h.id, err))
		}
	}
	a.deadman(ctx)
	return errors.Join(errs...)
}

func (a *Alerter) evalHost(ctx context.Context, now time.Time, h hostRow) error {
	hbFresh := h.hb != nil && now.Sub(*h.hb) < heartbeatFresh
	live := h.status == "ONLINE" || h.status == "DRAINING"
	var errs []error

	// tunnel_down (R-17 R3): control path fresh but WG data path stale — the
	// billing-critical case (customers can't SSH while heartbeats look fine).
	tunnelDown := live && hbFresh && h.wg != nil && *h.wg > tunnelStaleS
	errs = append(errs, a.edge(ctx, h.id, "host.tunnel_down", "host.tunnel_up", tunnelDown,
		map[string]any{"wg_handshake_age_s": deref(h.wg)},
		fmt.Sprintf("host %s WireGuard tunnel down: wg_handshake_age_s=%s while heartbeats are fresh", h.id, ageStr(h.wg))))

	// preflight_failed: any preflight error blocks the Go-Live Gate (HA-Q1).
	pf := live && h.peLen > 0
	errs = append(errs, a.edge(ctx, h.id, "host.preflight_failed", "host.preflight_cleared", pf,
		map[string]any{"count": h.peLen},
		fmt.Sprintf("host %s has %d preflight error(s)", h.id, h.peLen)))

	// drift: any reconciler drift entry (esp. mass-orphan-blocked / port-conflict).
	dr := live && h.driftLen > 0
	errs = append(errs, a.edge(ctx, h.id, "host.drift", "host.drift_cleared", dr,
		map[string]any{"count": h.driftLen},
		fmt.Sprintf("host %s reported %d drift entr(ies)", h.id, h.driftLen)))

	// disk watermarks: WARN/CRITICAL via one edge pair; EMERGENCY also mails every cycle.
	if live && h.total != nil && *h.total > 0 && h.free != nil {
		sev, low := diskSeverity(*h.free, *h.total)
		errs = append(errs, a.edge(ctx, h.id, "host.disk_low", "host.disk_ok", low,
			map[string]any{"severity": sev, "free_gb": *h.free, "total_gb": *h.total},
			fmt.Sprintf("host %s disk %s: %.0f GB free of %.0f GB", h.id, sev, *h.free, *h.total)))
		if sev == "emergency" {
			if err := a.Mail.SendAlert(ctx, "[nodehive] DISK EMERGENCY "+h.id,
				fmt.Sprintf("host %s disk EMERGENCY: %.0f GB free", h.id, *h.free)); err != nil {
				errs = append(errs, err)
			}
		}
	}

	// Attestation failure (Track S #5, Q3 teeth). Edge pair as usual, but the
	// down edge also QUARANTINES: no new placements, payout hold, reputation
	// -20 (floor 0) — once per edge, not per cycle. Recovery emits the up event
	// only: quarantine + hold persist until founder SQL clears them (auto-clear
	// would let a tampered host silently regain trust by reverting).
	// Only a TAMPER verdict earns the teeth. Failing closed on the SHA
	// allowlist (migration 0017) means an honest host running a build the
	// founder has not approved yet also reports attested_ok=false — it loses
	// `trusted` eligibility, which is correct, but quarantining it and seizing
	// its payout would punish a paperwork state that resolves the moment the
	// SHA is approved. A missing tenant firewall is a different thing entirely.
	attFail := live && h.attestedOK != nil && !*h.attestedOK &&
		(h.attestReason == nil || domain.AttestationTampered(*h.attestReason))
	open, err := a.alertOpen(ctx, h.id, "host.attestation_failed", "host.attestation_recovered")
	if err != nil {
		errs = append(errs, err)
	} else {
		switch {
		case attFail && !open:
			if _, err := a.St.Pool.Exec(ctx, `UPDATE hosts SET quarantined_at=COALESCE(quarantined_at,$2),
				payout_hold=true, reputation=GREATEST(0, reputation-20), updated_at=$2 WHERE id=$1`, h.id, now); err != nil {
				errs = append(errs, err)
			}
			if err := store.InsertEvent(ctx, a.St.Pool, "system", "", "host", h.id, "host.attestation_failed", nil); err != nil {
				errs = append(errs, err)
			}
			errs = append(errs, a.Mail.SendAlert(ctx, "[nodehive] host.attestation_failed "+h.id,
				fmt.Sprintf("host %s failed attestation — QUARANTINED (no new placements) + payout hold. Investigate, then clear via ops/sql/quarantine.sql.", h.id)))
		case !attFail && open:
			errs = append(errs, store.InsertEvent(ctx, a.St.Pool, "system", "", "host", h.id, "host.attestation_recovered", nil))
		}
	}

	// OFFLINE > 5 min founder email (distinct from the sweeper's 60 s flip).
	off := h.status == "OFFLINE" && h.hb != nil && now.Sub(*h.hb) > offlineAlert
	errs = append(errs, a.edge(ctx, h.id, "host.offline_alert", "host.offline_recovered", off,
		nil, fmt.Sprintf("host %s OFFLINE > 5 min", h.id)))

	return errors.Join(errs...)
}

// edge emits the down event + a founder email when a condition newly fires, and
// the up event when it clears. "Already firing" is read from the events ledger.
func (a *Alerter) edge(ctx context.Context, hostID, downType, upType string, cond bool, payload map[string]any, msg string) error {
	open, err := a.alertOpen(ctx, hostID, downType, upType)
	if err != nil {
		return err
	}
	switch {
	case cond && !open:
		if err := store.InsertEvent(ctx, a.St.Pool, "system", "", "host", hostID, downType, payload); err != nil {
			return err
		}
		return a.Mail.SendAlert(ctx, "[nodehive] "+downType+" "+hostID, msg)
	case !cond && open:
		return store.InsertEvent(ctx, a.St.Pool, "system", "", "host", hostID, upType, nil)
	}
	return nil
}

// alertOpen reports whether the latest of the {down,up} pair for this host is the
// down event (i.e. the condition is currently in the alerted state).
func (a *Alerter) alertOpen(ctx context.Context, hostID, downType, upType string) (bool, error) {
	var t string
	err := a.St.Pool.QueryRow(ctx, `SELECT event_type FROM events
		WHERE entity_type='host' AND entity_id=$1 AND event_type IN ($2,$3)
		ORDER BY occurred_at DESC, id DESC LIMIT 1`, hostID, downType, upType).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return t == downType, nil
}

func (a *Alerter) deadman(ctx context.Context) {
	if a.PingURL == "" {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.PingURL, nil)
	if err != nil {
		log.Printf("alerter: dead-man ping build: %v", err)
		return
	}
	resp, err := a.HTTP.Do(req)
	if err != nil {
		log.Printf("alerter: dead-man ping: %v", err)
		return
	}
	resp.Body.Close()
}

func diskSeverity(free, total float64) (sev string, low bool) {
	switch {
	case free < diskEmergGB:
		return "emergency", true
	case free < diskCritGB || free/total < diskCritPct:
		return "critical", true
	case free < diskWarnGB || free/total < diskWarnPct:
		return "warn", true
	}
	return "ok", false
}

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func ageStr(p *int) string {
	if p == nil {
		return "n/a"
	}
	return fmt.Sprintf("%d", *p)
}
