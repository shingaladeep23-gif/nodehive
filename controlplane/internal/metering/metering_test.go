package metering

import (
	"context"
	"os"
	"testing"
	"time"

	"nodehive/controlplane/internal/store"
)

var (
	// A Monday (2026-06-01 is a Monday) keeps the fixtures inside one ISO week.
	ps  = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	pe  = ps.AddDate(0, 0, 7)
	far = ps.AddDate(0, 1, 0) // "now" long after the period
)

func at(h int) time.Time { return ps.Add(time.Duration(h) * time.Hour) }

func TestWeekStart(t *testing.T) {
	for _, d := range []int{0, 1, 3, 6} { // Mon, Tue, Thu, Sun
		if got := WeekStart(ps.AddDate(0, 0, d).Add(13 * time.Hour)); !got.Equal(ps) {
			t.Fatalf("day+%d: got %v want %v", d, got, ps)
		}
	}
}

// running -> deleting bills the span; a resume gap (resuming -> running) is
// NOT billed; the assigned host follows the latest instance.scheduled.
func TestBillableIntervalsResumeGap(t *testing.T) {
	events := []Event{
		{at(0), "instance.scheduled", "host-1"},
		{at(1), "instance.running", ""},
		{at(5), "instance.resuming", ""}, // host loss: meter stops
		{at(6), "instance.scheduled", "host-2"},
		{at(7), "instance.running", ""}, // resumed elsewhere
		{at(9), "instance.deleting", ""},
	}
	ivs := BillableIntervals(events, ps, pe, far)
	if len(ivs) != 2 {
		t.Fatalf("want 2 intervals, got %d", len(ivs))
	}
	if ivs[0].Host != "host-1" || ivs[0].seconds() != 4*3600 {
		t.Fatalf("first interval: host=%s secs=%d", ivs[0].Host, ivs[0].seconds())
	}
	if ivs[1].Host != "host-2" || ivs[1].seconds() != 2*3600 {
		t.Fatalf("second interval: host=%s secs=%d", ivs[1].Host, ivs[1].seconds())
	}
}

// A still-running instance clamps to now inside the period, and to the period
// end once now is past it; spans crossing the boundary land in both weeks.
func TestBillableIntervalsClamping(t *testing.T) {
	events := []Event{
		{at(24 * 6), "instance.scheduled", "h"},
		{at(24*6 + 12), "instance.running", ""}, // Sunday noon, never stopped
	}
	// now inside the period: clamp to now.
	now := at(24*6 + 15)
	if got := BillableIntervals(events, ps, pe, now); len(got) != 1 || got[0].seconds() != 3*3600 {
		t.Fatalf("clamp-to-now: %+v", got)
	}
	// now past the period: this week gets 12 h, next week gets the overflow.
	if got := BillableIntervals(events, ps, pe, far); len(got) != 1 || got[0].seconds() != 12*3600 {
		t.Fatalf("clamp-to-period-end: %+v", got)
	}
	next := BillableIntervals(events, pe, pe.AddDate(0, 0, 7), pe.Add(6*time.Hour))
	if len(next) != 1 || next[0].seconds() != 6*3600 {
		t.Fatalf("overflow into next week: %+v", next)
	}
}

// Credits: overlapping tunnel-down and offline windows are merged — a second
// is credited once; windows outside the interval don't count.
func TestCreditSecondsMerging(t *testing.T) {
	iv := Interval{at(0), at(10)}
	windows := []Interval{
		{at(1), at(3)},  // tunnel_down
		{at(2), at(4)},  // offline overlapping -> merged to [1,4)
		{at(8), at(20)}, // clamps to [8,10)
		{at(12), at(14)},
	}
	if got := CreditSeconds(iv, windows); got != 5*3600 {
		t.Fatalf("credited: got %d want %d", got, 5*3600)
	}
}

// RunPeriod against real Postgres: full lifecycle events -> one idempotent
// usage line with the unreachable window credited and the catalog price applied.
func TestRunPeriodDB(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping metering DB tests")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { st.Pool.Close() })
	if _, err := st.Pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, "../../../migrations"); err != nil {
		t.Fatal(err)
	}

	const (
		acct = "00000000-0000-7000-8000-0000000000a1"
		host = "00000000-0000-7000-8000-0000000000b1"
		inst = "00000000-0000-7000-8000-0000000000d1"
	)
	ex := func(q string, args ...any) {
		t.Helper()
		if _, err := st.Pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	ev := func(entityType, entityID, typ string, ts time.Time, payload string) {
		t.Helper()
		ex(`INSERT INTO events (occurred_at, actor_type, entity_type, entity_id, event_type, payload)
			VALUES ($1,'system',$2,$3,$4,$5::jsonb)`, ts, entityType, entityID, typ, payload)
	}
	ex(`INSERT INTO accounts (id, email, password_hash) VALUES ($1,'meter@test','x')`, acct)
	ex(`INSERT INTO hosts (id, name, status, instance_type_id, port_block_start, disk_budget_gb)
		VALUES ($1,'meter-host','ONLINE','rtx4090.1x',20000,1000)`, host)
	ex(`INSERT INTO instances (id, account_id, state, instance_type_id, ssh_public_key)
		VALUES ($1,$2,'DESTROYED','rtx4090.1x','k')`, inst, acct)

	// 10 h running, of which 2 h the host tunnel was down.
	ev("instance", inst, "instance.scheduled", at(0), `{"host_id":"`+host+`"}`)
	ev("instance", inst, "instance.running", at(1), `null`)
	ev("host", host, "host.tunnel_down", at(3), `null`)
	ev("host", host, "host.tunnel_up", at(5), `null`)
	ev("instance", inst, "instance.deleting", at(11), `null`)
	ev("instance", inst, "instance.destroyed", at(11), `null`)

	m := New(st, time.Hour)
	if err := m.RunPeriod(ctx, ps, far); err != nil {
		t.Fatalf("RunPeriod: %v", err)
	}
	var billable, credited int64
	var amount, price float64
	row := func() {
		t.Helper()
		if err := st.Pool.QueryRow(ctx, `SELECT billable_seconds, credited_seconds, amount_usd::float8, price_usd_hour::float8
			FROM usage_lines WHERE instance_id=$1 AND period_start=$2`, inst, ps).
			Scan(&billable, &credited, &amount, &price); err != nil {
			t.Fatalf("line: %v", err)
		}
	}
	row()
	if billable != 10*3600 || credited != 2*3600 {
		t.Fatalf("billable=%d credited=%d (want 36000/7200)", billable, credited)
	}
	if want := 8 * price; amount < want-0.001 || amount > want+0.001 {
		t.Fatalf("amount=%f want %f (8h at catalog price)", amount, want)
	}

	// Idempotent: a second pass updates in place — still exactly one line.
	if err := m.RunPeriod(ctx, ps, far); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = st.Pool.QueryRow(ctx, `SELECT count(*) FROM usage_lines WHERE instance_id=$1`, inst).Scan(&n)
	if n != 1 {
		t.Fatalf("upsert must keep one line per (instance, week), got %d", n)
	}
	row()
	if billable != 10*3600 {
		t.Fatalf("recompute changed the math: %d", billable)
	}

	// Host earnings: 65% of the 8 billed hours' gross, attributed to the host.
	var secs int64
	var gross, share float64
	var owner *string
	if err := st.Pool.QueryRow(ctx, `SELECT gpu_seconds, gross_usd::float8, host_share_usd::float8, owner_account_id::text
		FROM host_earnings WHERE host_id=$1 AND period_start=$2`, host, ps).Scan(&secs, &gross, &share, &owner); err != nil {
		t.Fatalf("host_earnings: %v", err)
	}
	if secs != 8*3600 {
		t.Fatalf("host gpu_seconds should be net 8h, got %d", secs)
	}
	if want := gross * HostSharePct; share < want-0.001 || share > want+0.001 {
		t.Fatalf("host share must be 65%% of gross: got %f want %f", share, want)
	}
	if owner != nil {
		t.Fatal("a founder-curated host (no account_id) must have NULL owner earnings")
	}

	// Invoices: one PENDING invoice for the renter equal to the usage.
	if err := m.RunInvoices(ctx, ps); err != nil {
		t.Fatalf("RunInvoices: %v", err)
	}
	var net, applied float64
	var istatus string
	if err := st.Pool.QueryRow(ctx, `SELECT net_usd::float8, credits_applied_usd::float8, status
		FROM invoices WHERE account_id=$1 AND period_start=$2`, acct, ps).Scan(&net, &applied, &istatus); err != nil {
		t.Fatalf("invoice: %v", err)
	}
	if istatus != "PENDING" || applied != 0 || net < amount-0.001 || net > amount+0.001 {
		t.Fatalf("invoice net should equal usage with no credit: net=%f applied=%f status=%s (usage=%f)", net, applied, istatus, amount)
	}

	// A prepaid credit reduces the next recompute's net.
	ex(`INSERT INTO account_credits (id, account_id, amount_usd, reason) VALUES (gen_random_uuid(),$1,$2,'topup')`, acct, 1.0)
	if err := m.RunInvoices(ctx, ps); err != nil {
		t.Fatal(err)
	}
	_ = st.Pool.QueryRow(ctx, `SELECT net_usd::float8, credits_applied_usd::float8 FROM invoices WHERE account_id=$1 AND period_start=$2`, acct, ps).Scan(&net, &applied)
	if applied < 0.999 || applied > 1.001 || net < amount-1.001 || net > amount-0.999 {
		t.Fatalf("credit must reduce net by 1.0: net=%f applied=%f (usage=%f)", net, applied, amount)
	}

	// Payouts: this host has no owner, so no payout row is produced.
	if err := m.RunPayouts(ctx, ps); err != nil {
		t.Fatalf("RunPayouts: %v", err)
	}
	var payoutCount int
	_ = st.Pool.QueryRow(ctx, `SELECT count(*) FROM payouts`).Scan(&payoutCount)
	if payoutCount != 0 {
		t.Fatalf("a curated (owner-less) host must yield no payout, got %d", payoutCount)
	}
}

// A self-serve host with an owner produces a payout; a payout hold on the host
// makes it HELD, not PENDING.
func TestPayoutOwnerAndHold(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping metering DB tests")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Pool.Close() })
	if _, err := st.Pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	const (
		acct = "00000000-0000-7000-8000-0000000000a2"
		host = "00000000-0000-7000-8000-0000000000b2"
		inst = "00000000-0000-7000-8000-0000000000d2"
	)
	ex := func(q string, args ...any) {
		t.Helper()
		if _, err := st.Pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	ev := func(entityType, entityID, typ string, ts time.Time, payload string) {
		ex(`INSERT INTO events (occurred_at, actor_type, entity_type, entity_id, event_type, payload)
			VALUES ($1,'system',$2,$3,$4,$5::jsonb)`, ts, entityType, entityID, typ, payload)
	}
	ex(`INSERT INTO accounts (id, email, password_hash) VALUES ($1,'owner@test','x')`, acct)
	ex(`INSERT INTO hosts (id, name, status, instance_type_id, port_block_start, disk_budget_gb, account_id)
		VALUES ($1,'owned-host','ONLINE','rtx4090.1x',20000,1000,$2)`, host, acct)
	ex(`INSERT INTO instances (id, account_id, state, instance_type_id, ssh_public_key)
		VALUES ($1,$2,'DESTROYED','rtx4090.1x','k')`, inst, acct)
	ev("instance", inst, "instance.scheduled", at(0), `{"host_id":"`+host+`"}`)
	ev("instance", inst, "instance.running", at(1), `null`)
	ev("instance", inst, "instance.destroyed", at(3), `null`)

	m := New(st, time.Hour)
	if err := m.RunPeriod(ctx, ps, far); err != nil {
		t.Fatal(err)
	}
	if err := m.RunPayouts(ctx, ps); err != nil {
		t.Fatal(err)
	}
	var amount float64
	var status string
	if err := st.Pool.QueryRow(ctx, `SELECT amount_usd::float8, status FROM payouts WHERE account_id=$1 AND period_start=$2`, acct, ps).Scan(&amount, &status); err != nil {
		t.Fatalf("payout: %v", err)
	}
	if status != "PENDING" || amount <= 0 {
		t.Fatalf("owned host should yield a PENDING payout > 0: status=%s amount=%f", status, amount)
	}

	// Attestation quarantine → payout hold → HELD on recompute.
	ex(`UPDATE hosts SET payout_hold=true WHERE id=$1`, host)
	if err := m.RunPayouts(ctx, ps); err != nil {
		t.Fatal(err)
	}
	_ = st.Pool.QueryRow(ctx, `SELECT status FROM payouts WHERE account_id=$1 AND period_start=$2`, acct, ps).Scan(&status)
	if status != "HELD" {
		t.Fatalf("payout hold must make the payout HELD, got %s", status)
	}
}
