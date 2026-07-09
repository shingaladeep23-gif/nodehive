package alerter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"nodehive/controlplane/internal/mailer"
	"nodehive/controlplane/internal/store"
)

// Injected-clock alerter tests. Requires DATABASE_URL (scratch DB; resets schema).
// RunPass takes `now`, so freshness/age thresholds are crossed by choosing now.
var base = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

const host = "00000000-0000-7000-8000-0000000000b1"

func setup(t *testing.T) (*store.Store, *mailer.Capture, *Alerter) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping alerter tests")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := st.Pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	dir := "../../../migrations"
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("migrations dir not found at %s", dir)
	}
	if err := st.Migrate(ctx, dir); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { st.Pool.Close() })
	mc := &mailer.Capture{}
	return st, mc, New(st, mc, time.Minute, "")
}

// seedHost inserts one host with the health columns the alerter reads.
func seedHost(t *testing.T, st *store.Store, status string, lastHB time.Time, wg int, freeGB, totalGB float64, preflight, drift string) {
	t.Helper()
	_, err := st.Pool.Exec(context.Background(),
		`INSERT INTO hosts (id, name, status, instance_type_id, port_block_start, disk_budget_gb,
			last_heartbeat_at, wg_handshake_age_s, disk_free_gb, disk_total_gb, preflight_errors, drift)
		 VALUES ($1,'alert-host',$2,'rtx4090.1x',20000,1000,$3,$4,$5,$6,$7::jsonb,$8::jsonb)`,
		host, status, lastHB, wg, freeGB, totalGB, preflight, drift)
	if err != nil {
		t.Fatalf("seed host: %v", err)
	}
}

func setWG(t *testing.T, st *store.Store, wg int) {
	t.Helper()
	if _, err := st.Pool.Exec(context.Background(), `UPDATE hosts SET wg_handshake_age_s=$2 WHERE id=$1`, host, wg); err != nil {
		t.Fatalf("set wg: %v", err)
	}
}

func setAttested(t *testing.T, st *store.Store, ok bool) {
	t.Helper()
	if _, err := st.Pool.Exec(context.Background(), `UPDATE hosts SET attested_ok=$2, attested_at=now() WHERE id=$1`, host, ok); err != nil {
		t.Fatalf("set attested: %v", err)
	}
}

func setDrift(t *testing.T, st *store.Store, drift string) {
	t.Helper()
	if _, err := st.Pool.Exec(context.Background(), `UPDATE hosts SET drift=$2::jsonb WHERE id=$1`, host, drift); err != nil {
		t.Fatalf("set drift: %v", err)
	}
}

func eventCount(t *testing.T, st *store.Store, etype string) int {
	t.Helper()
	var n int
	if err := st.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM events WHERE entity_type='host' AND entity_id=$1 AND event_type=$2`, host, etype).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", etype, err)
	}
	return n
}

func subjectsContaining(mc *mailer.Capture, sub string) int {
	n := 0
	for _, s := range mc.Alerts {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}

// tunnel_down is the billing-critical edge: heartbeat fresh, WG stale. It must
// fire once, de-dup on repeat, then clear (host.tunnel_up) when WG recovers.
func TestTunnelDownEdgeAndClear(t *testing.T) {
	st, mc, a := setup(t)
	ctx := context.Background()
	seedHost(t, st, "ONLINE", base, 600, 500, 1000, "[]", "[]") // wg 600s > 300, disk fine

	if err := a.RunPass(ctx, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := eventCount(t, st, "host.tunnel_down"); got != 1 {
		t.Fatalf("expected 1 tunnel_down event, got %d", got)
	}
	if subjectsContaining(mc, "tunnel_down") != 1 {
		t.Fatalf("expected 1 tunnel_down alert, got %v", mc.Alerts)
	}
	// Second pass, same condition -> de-dup, no new event/alert.
	if err := a.RunPass(ctx, base.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := eventCount(t, st, "host.tunnel_down"); got != 1 {
		t.Fatalf("tunnel_down must de-dup, got %d events", got)
	}
	// Recovery -> tunnel_up, no new down alert.
	setWG(t, st, 5)
	if err := a.RunPass(ctx, base.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := eventCount(t, st, "host.tunnel_up"); got != 1 {
		t.Fatalf("expected 1 tunnel_up event, got %d", got)
	}
	if subjectsContaining(mc, "tunnel_down") != 1 {
		t.Fatalf("recovery must not add a down alert, got %v", mc.Alerts)
	}
}

// Injected drift -> outbound alert + event (WS-5 acceptance), then clears.
func TestDriftEdgeAndClear(t *testing.T) {
	st, mc, a := setup(t)
	ctx := context.Background()
	seedHost(t, st, "ONLINE", base, 5, 500, 1000, "[]", `[{"kind":"mass-orphan-blocked"}]`)

	if err := a.RunPass(ctx, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if eventCount(t, st, "host.drift") != 1 || subjectsContaining(mc, "host.drift") != 1 {
		t.Fatalf("expected 1 drift event+alert; events=%d alerts=%v", eventCount(t, st, "host.drift"), mc.Alerts)
	}
	setDrift(t, st, "[]")
	if err := a.RunPass(ctx, base.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if eventCount(t, st, "host.drift_cleared") != 1 {
		t.Fatalf("expected drift to clear")
	}
}

// EMERGENCY disk alerts EVERY cycle, but records a single edge event.
func TestDiskEmergencyEveryCycle(t *testing.T) {
	st, mc, a := setup(t)
	ctx := context.Background()
	seedHost(t, st, "ONLINE", base, 5, 10, 1000, "[]", "[]") // 10 GB free < 20 -> emergency

	for i := 0; i < 2; i++ {
		if err := a.RunPass(ctx, base.Add(time.Duration(i+1)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if got := eventCount(t, st, "host.disk_low"); got != 1 {
		t.Fatalf("disk_low edge event should fire once, got %d", got)
	}
	if got := subjectsContaining(mc, "DISK EMERGENCY"); got != 2 {
		t.Fatalf("emergency must alert every cycle (2), got %d (%v)", got, mc.Alerts)
	}
}

// A fully healthy host produces no alerts and no events.
func TestHealthyHostSilent(t *testing.T) {
	st, mc, a := setup(t)
	ctx := context.Background()
	seedHost(t, st, "ONLINE", base, 5, 500, 1000, "[]", "[]")

	if err := a.RunPass(ctx, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if mc.AlertCount() != 0 {
		t.Fatalf("healthy host must be silent, got alerts %v", mc.Alerts)
	}
}

// OFFLINE > 5 min raises a distinct founder alert (beyond the sweeper's 60 s flip).
func TestOfflineAlertEdge(t *testing.T) {
	st, mc, a := setup(t)
	ctx := context.Background()
	seedHost(t, st, "OFFLINE", base, 5, 500, 1000, "[]", "[]")

	if err := a.RunPass(ctx, base.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if eventCount(t, st, "host.offline_alert") != 1 || subjectsContaining(mc, "offline_alert") != 1 {
		t.Fatalf("expected 1 offline_alert event+alert; events=%d alerts=%v", eventCount(t, st, "host.offline_alert"), mc.Alerts)
	}
}

// Attestation failure (Track S #5): one edge = one event + one mail + the Q3
// teeth exactly once (quarantine, payout hold, reputation -20). Recovery emits
// the up event but quarantine/hold persist until founder SQL clears them.
func TestAttestationFailedEdgeQuarantines(t *testing.T) {
	st, mc, a := setup(t)
	ctx := context.Background()
	seedHost(t, st, "ONLINE", base, 5, 500, 1000, "[]", "[]")
	setAttested(t, st, false)

	// Two passes: the edge must fire (and decrement reputation) exactly once.
	if err := a.RunPass(ctx, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := a.RunPass(ctx, base.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := eventCount(t, st, "host.attestation_failed"); got != 1 {
		t.Fatalf("attestation_failed must fire once, got %d", got)
	}
	if got := subjectsContaining(mc, "attestation_failed"); got != 1 {
		t.Fatalf("one founder mail expected, got %d (%v)", got, mc.Alerts)
	}
	var quarantined *time.Time
	var hold bool
	var rep int
	if err := st.Pool.QueryRow(ctx, `SELECT quarantined_at, payout_hold, reputation FROM hosts WHERE id=$1`, host).
		Scan(&quarantined, &hold, &rep); err != nil {
		t.Fatal(err)
	}
	if quarantined == nil || !hold || rep != 80 {
		t.Fatalf("Q3 teeth: quarantined=%v hold=%v reputation=%d (want set/true/80)", quarantined, hold, rep)
	}

	// Recovery: up event fires, but quarantine + hold persist (founder-cleared).
	setAttested(t, st, true)
	if err := a.RunPass(ctx, base.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := eventCount(t, st, "host.attestation_recovered"); got != 1 {
		t.Fatalf("attestation_recovered must fire once, got %d", got)
	}
	if err := st.Pool.QueryRow(ctx, `SELECT quarantined_at, payout_hold FROM hosts WHERE id=$1`, host).
		Scan(&quarantined, &hold); err != nil {
		t.Fatal(err)
	}
	if quarantined == nil || !hold {
		t.Fatal("quarantine + payout hold must persist until founder SQL clears them")
	}
}

// A host that has never attested (pre-#5 agent, attested_ok IS NULL) fires no
// attestation edge — safe rollout.
func TestNeverAttestedHostSilent(t *testing.T) {
	st, mc, a := setup(t)
	seedHost(t, st, "ONLINE", base, 5, 500, 1000, "[]", "[]")
	if err := a.RunPass(context.Background(), base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := eventCount(t, st, "host.attestation_failed"); got != 0 || mc.AlertCount() != 0 {
		t.Fatalf("NULL attested_ok must be silent: events=%d alerts=%v", got, mc.Alerts)
	}
}

// The dead-man ping is sent each cycle (R-36). DB-free.
func TestDeadmanPing(t *testing.T) {
	hit := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit <- struct{}{} }))
	defer srv.Close()
	a := &Alerter{PingURL: srv.URL, HTTP: srv.Client()}
	a.deadman(context.Background())
	select {
	case <-hit:
	case <-time.After(2 * time.Second):
		t.Fatal("dead-man ping was not sent")
	}
}
