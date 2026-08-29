// Package metering is the Phase 4.1 (BIZ-1) shadow-billing engine: it derives
// weekly per-instance usage lines from the append-only events ledger (the
// billing seam, R-30) and materializes them into usage_lines. Rails-agnostic
// by construction — it computes, it never charges; invoicing rides on top
// after the >= 2-week shadow comparison against manual statements.
//
// Billing semantics (all from event pairs, pure and unit-tested):
//   - billable: instance.running -> the FIRST of instance.deleting /
//     instance.destroyed / instance.failed / instance.resuming. A host-loss
//     resume stops the meter until the next instance.running — renters are
//     never billed for a dead host's gap.
//   - credits (R-25 unreachable windows): host.tunnel_down->host.tunnel_up and
//     host.offline->host.online windows of the ASSIGNED host (the latest
//     instance.scheduled host_id before that running interval), intersected
//     with the billable interval. ops/sql/credit.sql remains the manual audit.
//   - open intervals clamp to min(now, period end); periods are ISO weeks
//     (UTC, Monday 00:00).
package metering

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/store"
)

// HostSharePct is the ratified host cut of billed GPU-hours (R-04). The exact
// number stays founder-gated until pricing sign-off (B1); this is the shadow
// basis used for the >= 2-week comparison against manual statements.
const HostSharePct = 0.65

type Meter struct {
	St       *store.Store
	Interval time.Duration
}

func New(st *store.Store, interval time.Duration) *Meter {
	return &Meter{St: st, Interval: interval}
}

// TryLockPeriod takes a Postgres advisory lock scoped to one billing period, so
// the scheduled hourly run and an admin-triggered POST /v1/admin/billing/run
// can never process the same period concurrently — without it, an interleaved
// pair would recompute against a partially-updated usage_lines set, and once
// credit application writes to account_credits (BILL-1), an interleaved pair
// would race on WRITES to the ledger, not just reads.
//
// The lock is session-scoped on a dedicated connection held for the duration of
// the run; ok is true iff the lock was acquired. Callers must call unlock
// exactly once (it is a safe no-op when ok is false).
func (m *Meter) TryLockPeriod(ctx context.Context, ps time.Time) (unlock func(), ok bool, err error) {
	conn, err := m.St.Pool.Acquire(ctx)
	if err != nil {
		return func() {}, false, err
	}
	key := ps.Unix() // ISO week starts are unique per period and stable across runs.
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&ok); err != nil {
		conn.Release()
		return func() {}, false, err
	}
	if !ok {
		conn.Release()
		return func() {}, false, nil
	}
	return func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, key)
		conn.Release()
	}, true, nil
}

// Run recomputes the current and previous week hourly (shadow cadence): the
// previous week keeps healing until its events age out of relevance, the
// current week stays fresh for the founder's comparison view.
func (m *Meter) Run(ctx context.Context) {
	t := time.NewTicker(m.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			now := time.Now().UTC()
			for _, ps := range []time.Time{WeekStart(now).AddDate(0, 0, -7), WeekStart(now)} {
				unlock, ok, err := m.TryLockPeriod(ctx, ps)
				if err != nil {
					log.Printf("metering: lock period %s: %v", ps.Format("2006-01-02"), err)
					continue
				}
				if !ok {
					// An admin-triggered run holds this period right now; this tick
					// self-heals on the next one.
					log.Printf("metering: period %s locked elsewhere, skipping this tick", ps.Format("2006-01-02"))
					continue
				}
				func() {
					defer unlock()
					if err := m.RunPeriod(ctx, ps, now); err != nil {
						log.Printf("metering: period %s: %v", ps.Format("2006-01-02"), err)
						return
					}
					// Materialize the money records off the freshly-computed usage.
					if err := m.RunInvoices(ctx, ps); err != nil {
						log.Printf("metering: invoices %s: %v", ps.Format("2006-01-02"), err)
					}
					if err := m.RunPayouts(ctx, ps); err != nil {
						log.Printf("metering: payouts %s: %v", ps.Format("2006-01-02"), err)
					}
				}()
			}
		}
	}
}

// WeekStart returns the ISO week start (UTC Monday 00:00) containing t.
func WeekStart(t time.Time) time.Time {
	t = t.UTC().Truncate(24 * time.Hour)
	// Weekday(): Sunday=0 ... Monday=1; shift back to Monday.
	off := (int(t.Weekday()) + 6) % 7
	return t.AddDate(0, 0, -off)
}

// Interval is a half-open [From, To) span.
type Interval struct{ From, To time.Time }

func (iv Interval) seconds() int64 {
	if !iv.To.After(iv.From) {
		return 0
	}
	return int64(iv.To.Sub(iv.From) / time.Second)
}

// Event is the slice of the ledger the pure core consumes.
type Event struct {
	At   time.Time
	Type string
	Host string // instance.scheduled host_id; empty otherwise
}

// stopTypes end a billable interval (see package doc).
var stopTypes = map[string]bool{
	"instance.deleting": true, "instance.destroyed": true,
	"instance.failed": true, "instance.resuming": true,
}

// BillableIntervals pairs running->stop events into clamped billable spans,
// each carrying the host assigned by the latest preceding instance.scheduled.
// Pure. Events must be in ledger order.
func BillableIntervals(events []Event, periodStart, periodEnd, now time.Time) []struct {
	Interval
	Host string
} {
	clampEnd := periodEnd
	if now.Before(clampEnd) {
		clampEnd = now
	}
	var out []struct {
		Interval
		Host string
	}
	var openAt *time.Time
	host, openHost := "", ""
	emit := func(from, to time.Time) {
		if from.Before(periodStart) {
			from = periodStart
		}
		if to.After(clampEnd) {
			to = clampEnd
		}
		if to.After(from) {
			out = append(out, struct {
				Interval
				Host string
			}{Interval{from, to}, openHost})
		}
	}
	for _, e := range events {
		switch {
		case e.Type == "instance.scheduled":
			host = e.Host
		case e.Type == "instance.running":
			if openAt == nil {
				at := e.At
				openAt, openHost = &at, host
			}
		case stopTypes[e.Type]:
			if openAt != nil {
				emit(*openAt, e.At)
				openAt = nil
			}
		}
	}
	if openAt != nil {
		emit(*openAt, clampEnd)
	}
	return out
}

// CreditSeconds sums the overlap between one billable interval and its host's
// unreachable windows. Pure. Windows must be non-overlapping per pair type;
// overlap across the two pair types is deduped by capping at the interval.
func CreditSeconds(iv Interval, windows []Interval) int64 {
	var merged []Interval
	for _, w := range windows {
		from, to := w.From, w.To
		if from.Before(iv.From) {
			from = iv.From
		}
		if to.After(iv.To) {
			to = iv.To
		}
		if to.After(from) {
			merged = append(merged, Interval{from, to})
		}
	}
	// Merge overlaps (tunnel_down and offline windows can coincide — a credited
	// second is credited once).
	if len(merged) == 0 {
		return 0
	}
	sortIntervals(merged)
	var total int64
	cur := merged[0]
	for _, w := range merged[1:] {
		if w.From.After(cur.To) {
			total += cur.seconds()
			cur = w
			continue
		}
		if w.To.After(cur.To) {
			cur.To = w.To
		}
	}
	return total + cur.seconds()
}

func sortIntervals(ivs []Interval) {
	for i := 1; i < len(ivs); i++ {
		for j := i; j > 0 && ivs[j].From.Before(ivs[j-1].From); j-- {
			ivs[j], ivs[j-1] = ivs[j-1], ivs[j]
		}
	}
}

// downPairs turns a host's ordered down/up events into clamped windows; a down
// without an up is open until clampEnd.
func downPairs(events []Event, down, up string, clampEnd time.Time) []Interval {
	var out []Interval
	var openAt *time.Time
	for _, e := range events {
		switch e.Type {
		case down:
			if openAt == nil {
				at := e.At
				openAt = &at
			}
		case up:
			if openAt != nil {
				out = append(out, Interval{*openAt, e.At})
				openAt = nil
			}
		}
	}
	if openAt != nil {
		out = append(out, Interval{*openAt, clampEnd})
	}
	return out
}

// RunPeriod recomputes every usage line for the ISO week starting ps.
func (m *Meter) RunPeriod(ctx context.Context, ps time.Time, now time.Time) error {
	pe := ps.AddDate(0, 0, 7)

	// Instances with any lifecycle event before period end and not terminal
	// before period start would be the precise set; the ledger is small at
	// this fleet size, so meter every instance that has a running event
	// intersecting the period's superset window.
	// PAY-2: price from the price list for the ACCOUNT'S currency, not from the
	// single implicit-USD catalog column. LEFT JOIN on purpose — an account
	// whose currency has no price list must be visible and skipped, never
	// silently priced at zero.
	rows, err := m.St.Pool.Query(ctx, `SELECT i.id::text, i.account_id::text,
		a.billing_currency, p.price_hour::float8
		FROM instances i
		JOIN accounts a ON a.id = i.account_id
		JOIN instance_types t ON t.id = i.instance_type_id
		LEFT JOIN instance_type_prices p
		       ON p.instance_type_id = t.id AND p.currency = a.billing_currency
		WHERE EXISTS (SELECT 1 FROM events e WHERE e.entity_type='instance' AND e.entity_id=i.id::text
		              AND e.event_type='instance.running' AND e.occurred_at < $1)
		  AND NOT EXISTS (SELECT 1 FROM events e WHERE e.entity_type='instance' AND e.entity_id=i.id::text
		              AND e.event_type IN ('instance.destroyed','instance.failed') AND e.occurred_at < $2)`,
		pe, ps)
	if err != nil {
		return err
	}
	type inst struct {
		id, account, currency string
		price                 float64
	}
	var insts []inst
	for rows.Next() {
		var in inst
		var price *float64
		if err := rows.Scan(&in.id, &in.account, &in.currency, &price); err != nil {
			rows.Close()
			return err
		}
		if price == nil {
			// No price list for this account's currency. Refuse to guess: an
			// unpriced instance is a billing question for a human, not a free
			// one. Loud, and it stays unbilled until a price exists.
			log.Printf("metering: NO PRICE LIST for instance %s (account %s, currency %s) — not billed for %s",
				in.id, in.account, in.currency, ps.Format("2006-01-02"))
			continue
		}
		in.price = *price
		insts = append(insts, in)
	}
	rows.Close()

	clampEnd := pe
	if now.Before(clampEnd) {
		clampEnd = now
	}
	hostWindows := map[string][]Interval{} // host_id -> unreachable windows (lazy)
	// Per-host accumulation for host_earnings: net GPU-seconds + gross of the
	// renter-billed time served on each host (net of that host's own downtime).
	//
	// Keyed by host AND CURRENCY (PAY-2): one host can serve a USD renter and an
	// INR renter in the same week, and adding those two grosses together would
	// produce a meaningless number and a wrong payout.
	hostSeconds := map[hostCurrency]int64{}
	hostGross := map[hostCurrency]float64{}
	for _, in := range insts {
		events, err := m.instanceEvents(ctx, in.id)
		if err != nil {
			return err
		}
		ivs := BillableIntervals(events, ps, pe, now)
		var billable, credited int64
		for _, iv := range ivs {
			ivBill := iv.seconds()
			billable += ivBill
			if iv.Host == "" {
				continue
			}
			win, ok := hostWindows[iv.Host]
			if !ok {
				win, err = m.hostDownWindows(ctx, iv.Host, clampEnd)
				if err != nil {
					return err
				}
				hostWindows[iv.Host] = win
			}
			ivCredit := CreditSeconds(iv.Interval, win)
			if ivCredit > ivBill {
				ivCredit = ivBill
			}
			credited += ivCredit
			net := ivBill - ivCredit
			hc := hostCurrency{host: iv.Host, currency: in.currency}
			hostSeconds[hc] += net
			hostGross[hc] += float64(net) / 3600 * in.price
		}
		if billable == 0 {
			continue
		}
		if credited > billable {
			credited = billable
		}
		amount := float64(billable-credited) / 3600 * in.price
		if _, err := m.St.Pool.Exec(ctx, `INSERT INTO usage_lines
			(id, account_id, instance_id, period_start, period_end, billable_seconds, credited_seconds, price_usd_hour, amount_usd, currency, computed_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,now())
			ON CONFLICT (instance_id, period_start) DO UPDATE SET
			  billable_seconds=EXCLUDED.billable_seconds, credited_seconds=EXCLUDED.credited_seconds,
			  price_usd_hour=EXCLUDED.price_usd_hour, amount_usd=EXCLUDED.amount_usd,
			  currency=EXCLUDED.currency, computed_at=now()`,
			auth.NewUUIDv7(), in.account, in.id, ps, pe, billable, credited, in.price, amount, in.currency); err != nil {
			return err
		}
	}
	return m.writeHostEarnings(ctx, ps, pe, hostSeconds, hostGross)
}

// writeHostEarnings materializes the per-host 65% earnings for the period.
func (m *Meter) writeHostEarnings(ctx context.Context, ps, pe time.Time, seconds map[hostCurrency]int64, gross map[hostCurrency]float64) error {
	for hc, secs := range seconds {
		if secs == 0 {
			continue
		}
		var owner *string
		if err := m.St.Pool.QueryRow(ctx, `SELECT account_id::text FROM hosts WHERE id=$1`, hc.host).Scan(&owner); err != nil {
			return err
		}
		share := gross[hc] * HostSharePct
		// One row per (host, period, CURRENCY): a host serving both a USD and an
		// INR renter earns in both, and those are two different amounts of two
		// different things.
		if _, err := m.St.Pool.Exec(ctx, `INSERT INTO host_earnings
			(id, host_id, owner_account_id, period_start, period_end, gpu_seconds, gross_usd, host_share_usd, currency, computed_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,now())
			ON CONFLICT (host_id, period_start, currency) DO UPDATE SET
			  owner_account_id=EXCLUDED.owner_account_id, gpu_seconds=EXCLUDED.gpu_seconds,
			  gross_usd=EXCLUDED.gross_usd, host_share_usd=EXCLUDED.host_share_usd, computed_at=now()`,
			auth.NewUUIDv7(), hc.host, owner, ps, pe, secs, gross[hc], share, hc.currency); err != nil {
			return err
		}
	}
	return nil
}

// hostCurrency keys per-host accumulation so two currencies never merge into
// one meaningless total.
type hostCurrency struct{ host, currency string }

// RunInvoices materializes one renter invoice per account for the period from
// usage_lines, applying available prepaid credit. Idempotent per (account,
// period). PAID/VOID invoices are never recomputed (a payment already settled).
func (m *Meter) RunInvoices(ctx context.Context, ps time.Time) error {
	pe := ps.AddDate(0, 0, 7)
	// Grouped by currency as well as account. In practice an account has exactly
	// one currency (the schema pins usage_lines.currency to the account's), so
	// this yields one row per account — but grouping by it means a stray
	// mismatched row would surface as its own invoice rather than being summed
	// into an unrelated total.
	rows, err := m.St.Pool.Query(ctx, `SELECT account_id::text, currency, COALESCE(SUM(amount_usd),0)::float8
		FROM usage_lines WHERE period_start=$1 GROUP BY account_id, currency`, ps)
	if err != nil {
		return err
	}
	type acc struct {
		id       string
		currency string
		gross    float64
	}
	var accts []acc
	for rows.Next() {
		var a acc
		if err := rows.Scan(&a.id, &a.currency, &a.gross); err != nil {
			rows.Close()
			return err
		}
		accts = append(accts, a)
	}
	rows.Close()
	for _, a := range accts {
		if err := m.applyInvoice(ctx, a.id, a.currency, a.gross, ps, pe); err != nil {
			return err
		}
	}
	return nil
}

// applyInvoice upserts one account's invoice for the period and, if credit is
// available, consumes it from account_credits — in one transaction, so an
// invoice is never written with an applied-credit figure that the ledger
// doesn't also reflect (BILL-1: this is the fix for account_credits being
// insert-only and summed fresh every period, which let one top-up apply to
// every invoice forever).
//
// account_credits is an APPEND-ONLY LEDGER (payments.go, paymentsapi.go): its
// balance is SUM(amount_usd), so "spending" credit means inserting a NEGATIVE
// row, not mutating or deleting anything. That keeps the ledger auditable and
// matches ops/sql/credit.sql's read model unchanged.
//
// Idempotent across re-runs of the SAME period: the invoice id is stable
// (assigned once, never touched by the upsert's DO UPDATE), and a debit row is
// tagged with invoice_id — so a recompute finds its own prior debit and reuses
// that amount instead of consuming the ledger again. This is also what makes
// the fix correct ACROSS periods: a fresh invoice for a later period has no
// debit row yet, so it reads the ledger's balance net of every earlier
// period's debit, which is exactly "consumed once, not forever."
func (m *Meter) applyInvoice(ctx context.Context, accountID, currency string, gross float64, ps, pe time.Time) error {
	tx, err := m.St.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Lock the invoice row (if any) for the duration of this decision so two
	// concurrent recomputes of the same period can't both decide to debit.
	var existingID, status string
	err = tx.QueryRow(ctx, `SELECT id::text, status FROM invoices WHERE account_id=$1 AND period_start=$2 FOR UPDATE`,
		accountID, ps).Scan(&existingID, &status)
	switch {
	case err == nil && status != "PENDING":
		// Already settled (PAID/VOID) — never recomputed, credit or otherwise.
		return nil
	case err == nil:
		// existingID stays.
	case errors.Is(err, pgx.ErrNoRows):
		existingID = auth.NewUUIDv7()
	default:
		return err
	}
	invoiceID := existingID

	// Has THIS invoice already debited the ledger on a prior run? If so, reuse
	// that amount rather than consuming the ledger again — that is what makes
	// a same-period recompute idempotent.
	var alreadyApplied float64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(-SUM(amount_usd),0)::float8
		FROM account_credits WHERE invoice_id=$1`, invoiceID).Scan(&alreadyApplied); err != nil {
		return err
	}

	applied := alreadyApplied
	if applied == 0 {
		// Credit is only applicable in the same currency as the charge — the
		// schema guarantees they match, and the filter makes that explicit
		// rather than relying on it.
		var balance float64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(amount_usd),0)::float8
			FROM account_credits WHERE account_id=$1 AND currency=$2`, accountID, currency).Scan(&balance); err != nil {
			return err
		}
		if balance > 0 {
			applied = balance
			if applied > gross {
				applied = gross
			}
		}
		if applied > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO account_credits (id, account_id, amount_usd, reason, invoice_id, currency)
				VALUES ($1,$2,$3,$4,$5,$6)`,
				auth.NewUUIDv7(), accountID, -applied, "applied to invoice "+invoiceID, invoiceID, currency); err != nil {
				return err
			}
		}
	}

	net := gross - applied
	if _, err := tx.Exec(ctx, `INSERT INTO invoices
		(id, account_id, period_start, period_end, gross_usd, credits_applied_usd, net_usd, currency, status, computed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'PENDING',now())
		ON CONFLICT (account_id, period_start) DO UPDATE SET
		  gross_usd=EXCLUDED.gross_usd, credits_applied_usd=EXCLUDED.credits_applied_usd,
		  net_usd=EXCLUDED.net_usd, currency=EXCLUDED.currency, computed_at=now() WHERE invoices.status='PENDING'`,
		invoiceID, accountID, ps, pe, gross, applied, net, currency); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RunPayouts materializes one payout per owner account for the period from
// host_earnings. HELD when any of the account's hosts carries a payout hold
// (attestation quarantine). Idempotent; PAID payouts are never recomputed.
func (m *Meter) RunPayouts(ctx context.Context, ps time.Time) error {
	pe := ps.AddDate(0, 0, 7)
	rows, err := m.St.Pool.Query(ctx, `SELECT owner_account_id::text, COALESCE(SUM(host_share_usd),0)::float8
		FROM host_earnings WHERE period_start=$1 AND owner_account_id IS NOT NULL
		GROUP BY owner_account_id`, ps)
	if err != nil {
		return err
	}
	type acc struct {
		id     string
		amount float64
	}
	var accts []acc
	for rows.Next() {
		var a acc
		if err := rows.Scan(&a.id, &a.amount); err != nil {
			rows.Close()
			return err
		}
		accts = append(accts, a)
	}
	rows.Close()
	for _, a := range accts {
		var status string
		err := m.St.Pool.QueryRow(ctx, `SELECT status FROM payouts WHERE account_id=$1 AND period_start=$2`, a.id, ps).Scan(&status)
		if err == nil && status == "PAID" {
			continue
		}
		// Hold if any of the account's hosts is on a payout hold.
		var held bool
		_ = m.St.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hosts WHERE account_id=$1 AND payout_hold=true)`, a.id).Scan(&held)
		newStatus, holdReason := "PENDING", ""
		if held {
			newStatus, holdReason = "HELD", "attestation_hold"
		}
		if _, err := m.St.Pool.Exec(ctx, `INSERT INTO payouts
			(id, account_id, period_start, period_end, amount_usd, status, hold_reason, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,now())
			ON CONFLICT (account_id, period_start) DO UPDATE SET
			  amount_usd=EXCLUDED.amount_usd, status=EXCLUDED.status, hold_reason=EXCLUDED.hold_reason
			  WHERE payouts.status <> 'PAID'`,
			auth.NewUUIDv7(), a.id, ps, pe, a.amount, newStatus, nullIfEmpty(holdReason)); err != nil {
			return err
		}
	}
	return nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (m *Meter) instanceEvents(ctx context.Context, instanceID string) ([]Event, error) {
	rows, err := m.St.Pool.Query(ctx, `SELECT occurred_at, event_type, COALESCE(payload->>'host_id','')
		FROM events WHERE entity_type='instance' AND entity_id=$1
		AND event_type IN ('instance.scheduled','instance.running','instance.deleting',
		                   'instance.destroyed','instance.failed','instance.resuming')
		ORDER BY occurred_at, id`, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.At, &e.Type, &e.Host); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (m *Meter) hostDownWindows(ctx context.Context, hostID string, clampEnd time.Time) ([]Interval, error) {
	rows, err := m.St.Pool.Query(ctx, `SELECT occurred_at, event_type FROM events
		WHERE entity_type='host' AND entity_id=$1
		AND event_type IN ('host.tunnel_down','host.tunnel_up','host.offline','host.online')
		ORDER BY occurred_at, id`, hostID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.At, &e.Type); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	win := downPairs(events, "host.tunnel_down", "host.tunnel_up", clampEnd)
	return append(win, downPairs(events, "host.offline", "host.online", clampEnd)...), nil
}
