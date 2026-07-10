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
}
