package e2e

import (
	"testing"
	"time"
)

// Phase 4.1 shadow-billing smoke: a real instance lifecycle (mockhived) turns
// into a usage line via GET /v1/admin/billing?recompute=1 — billable seconds
// present, credited zero (host healthy), catalog price applied. The interval
// math itself is unit-tested in controlplane/internal/metering.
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
	if s := e.do("GET", "/v1/admin/billing?recompute=1", nil, &resp, ""); s != 200 {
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
