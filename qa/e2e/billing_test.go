package e2e

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"nodehive/mockhived"
)

// startMockAgent spins a mockhived enrolled with the given token against env e,
// cleaned up when the test ends. Returns nothing — callers wait on the host row.
func startMockAgent(t *testing.T, e *env, enrollToken string) {
	t.Helper()
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, "control.ctl"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a := mockhived.New(mockhived.Config{
		APIURL: e.ts.URL, EnrollToken: enrollToken,
		ControlFile: filepath.Join(stateDir, "control.ctl"), StateDir: stateDir,
		HeartbeatInterval: 250 * time.Millisecond, ExitFn: func(int) {},
	})
	go func() { _ = a.Run(ctx) }()
}

// Phase 4.1 shadow-billing smoke: a real instance lifecycle (mockhived) turns
// into a usage line — recomputed via POST /v1/admin/billing/run, then read back
// via the read-only GET /v1/admin/billing. Billable seconds present, credited
// zero (host healthy), catalog price applied. The interval math itself is
// unit-tested in controlplane/internal/metering.
func TestShadowBillingLine(t *testing.T) {
	r := bringUp(t)
	e := r.e
	r.setOnline()
	inst := r.launch("billed-vm", false)

	time.Sleep(2 * time.Second) // accrue a measurable running span (whole seconds)
	if s := e.do("DELETE", "/v1/instances/"+inst, nil, nil, ""); s != 202 {
		t.Fatal("delete")
	}
	e.waitInstanceState(inst, "DESTROYED", 15*time.Second)

	var resp struct {
		Lines []struct {
			InstanceID      string  `json:"instance_id"`
			Email           string  `json:"email"`
			BillableSeconds int64   `json:"billable_seconds"`
			CreditedSeconds int64   `json:"credited_seconds"`
			PriceUSDHour    float64 `json:"price_usd_hour"`
		} `json:"lines"`
		TotalUSD float64 `json:"total_usd"`
	}
	if s := e.do("POST", "/v1/admin/billing/run", nil, nil, ""); s != 200 {
		t.Fatalf("admin billing run: %d", s)
	}
	if s := e.do("GET", "/v1/admin/billing", nil, &resp, ""); s != 200 {
		t.Fatalf("admin billing: %d", s)
	}
	if len(resp.Lines) != 1 {
		t.Fatalf("want 1 usage line, got %d", len(resp.Lines))
	}
	l := resp.Lines[0]
	if l.InstanceID != inst || l.Email != "gate@e2e.test" {
		t.Fatalf("line identity: %+v", l)
	}
	if l.BillableSeconds < 1 || l.BillableSeconds > 120 {
		t.Fatalf("billable_seconds implausible: %d", l.BillableSeconds)
	}
	if l.CreditedSeconds != 0 {
		t.Fatalf("healthy host must have zero credits, got %d", l.CreditedSeconds)
	}
	if l.PriceUSDHour <= 0 {
		t.Fatalf("catalog price missing: %f", l.PriceUSDHour)
	}
}

// Phase 4 money layer e2e: a self-serve host serves a renter, then the founder
// runs billing → the host owner sees earnings + a payout, the renter sees an
// invoice, spend caps deny new instances, and a payout hold shows HELD.
func TestMoneyLayerEndToEnd(t *testing.T) {
	e := startEnv(t)
	ctx := e.st.Pool // for direct reads

	// Owner account (also admin, to drive the billing run + host approval).
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "host-owner@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup")
	}
	e.verifyLastEmail()
	e.sql(`UPDATE accounts SET is_admin=true, instance_quota=5 WHERE email='host-owner@e2e.test'`)
	e.sql(`INSERT INTO images (filename, sha256, status) VALUES ('nodehive-ubuntu2404-nv550-v1.qcow2','deadbeef','CURRENT')`)
	if s := e.do("POST", "/v1/ssh-keys", map[string]string{"name": "k", "public_key": validKey}, nil, ""); s != 201 {
		t.Fatal("key")
	}
	var keys []struct {
		ID string `json:"id"`
	}
	e.do("GET", "/v1/ssh-keys", nil, &keys, "")

	// Self-serve host, enrolled by a real agent, approved ONLINE.
	var hr struct {
		HostID          string `json:"host_id"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	if s := e.do("POST", "/v1/hosts", map[string]string{"name": "earner"}, &hr, ""); s != 201 {
		t.Fatalf("self-serve host: %d", s)
	}
	startMockAgent(t, e, hr.EnrollmentToken)
	waitHostHeartbeat(t, e, hr.HostID, 10*time.Second)
	if s := e.do("PATCH", "/v1/admin/hosts/"+hr.HostID, map[string]string{"status": "ONLINE"}, nil, ""); s != 200 {
		t.Fatal("approve host ONLINE")
	}

	// Rent on it (the host was auto-classed from its reported GPU — REN-6 —
	// so rent that class), accrue time, delete.
	var class string
	_ = e.st.Pool.QueryRow(context.Background(), `SELECT instance_type_id FROM hosts WHERE id=$1`, hr.HostID).Scan(&class)
	var inst struct {
		ID string `json:"id"`
	}
	if s := e.do("POST", "/v1/instances", map[string]any{"ssh_key_id": keys[0].ID, "name": "earner-vm", "host_id": hr.HostID, "instance_type": class}, &inst, ""); s != 201 {
		t.Fatalf("create instance: %d", s)
	}
	e.waitInstanceState(inst.ID, "RUNNING", 25*time.Second)
	time.Sleep(2 * time.Second)
	e.do("DELETE", "/v1/instances/"+inst.ID, nil, nil, "")
	e.waitInstanceState(inst.ID, "DESTROYED", 15*time.Second)

	// Founder runs the full money materialization for this week.
	if s := e.do("POST", "/v1/admin/billing/run", nil, nil, ""); s != 200 {
		t.Fatalf("admin billing run: %d", s)
	}

	// Host earnings: 65% share, non-zero.
	var earn struct {
		HostSharePct  float64 `json:"host_share_pct"`
		TotalShareUSD float64 `json:"total_share_usd"`
		Weeks         []any   `json:"weeks"`
	}
	if s := e.do("GET", "/v1/hosts/"+hr.HostID+"/earnings", nil, &earn, ""); s != 200 {
		t.Fatalf("earnings: %d", s)
	}
	if earn.HostSharePct != 0.65 || earn.TotalShareUSD <= 0 || len(earn.Weeks) != 1 {
		t.Fatalf("earnings wrong: %+v", earn)
	}

	// Renter invoice via /v1/billing.
	var bill struct {
		MonthToDateUSD float64 `json:"month_to_date_usd"`
		Invoices       []struct {
			NetUSD float64 `json:"net_usd"`
			Status string  `json:"status"`
		} `json:"invoices"`
	}
	if s := e.do("GET", "/v1/billing", nil, &bill, ""); s != 200 {
		t.Fatalf("billing: %d", s)
	}
	if len(bill.Invoices) != 1 || bill.Invoices[0].NetUSD <= 0 || bill.Invoices[0].Status != "PENDING" {
		t.Fatalf("invoice wrong: %+v", bill)
	}

	// Payout: owned host → a PENDING payout appears; set payout method.
	if s := e.do("PUT", "/v1/payout-account", map[string]any{"method": "wise", "details": map[string]any{"iban": "XX00"}}, nil, ""); s != 200 {
		t.Fatal("payout account")
	}
	var payouts []struct {
		AmountUSD float64 `json:"amount_usd"`
		Status    string  `json:"status"`
	}
	if s := e.do("GET", "/v1/payouts", nil, &payouts, ""); s != 200 || len(payouts) != 1 {
		t.Fatalf("payouts: %d %+v", s, payouts)
	}
	if payouts[0].Status != "PENDING" || payouts[0].AmountUSD <= 0 {
		t.Fatalf("payout wrong: %+v", payouts[0])
	}

	// Spend cap: set it below the month-to-date so a new instance is denied.
	if s := e.do("PUT", "/v1/billing/spend-cap", map[string]any{"cap_usd": 0.0001}, nil, ""); s != 200 {
		t.Fatal("set cap")
	}
	if s := e.do("POST", "/v1/instances", map[string]any{"ssh_key_id": keys[0].ID, "name": "over-cap"}, nil, ""); s != 403 {
		t.Fatalf("instance over spend cap must be 403, got %d", s)
	}

	// Payout hold: quarantine the host → recompute → payout HELD.
	e.sql(`UPDATE hosts SET payout_hold=true WHERE id=$1`, hr.HostID)
	e.do("POST", "/v1/admin/billing/run", nil, nil, "")
	e.do("GET", "/v1/payouts", nil, &payouts, "")
	if len(payouts) != 1 || payouts[0].Status != "HELD" {
		t.Fatalf("payout must be HELD after quarantine: %+v", payouts)
	}
	_ = ctx
}
