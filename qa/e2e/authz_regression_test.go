// AUDIT-1 fix regressions (findings 3 and 2). Both are authorization boundaries
// that a passing suite previously did not cover: an API key reaching admin
// routes, and a "read-only" support route that wrote.
package e2e

import (
	"context"
	"testing"
	"time"
)

// AUDIT-1 finding 3 (HIGH): requireAdmin/requireSupport tested only IsAdmin /
// IsSupport(), never ViaAPIKey, so an nh_live_ key inherited its account's
// role. The device-authorization flow mints exactly such a key onto the
// desktop host app — meaning the founder's consumer PC held full platform
// admin, readable by any local malware.
//
// Regression: admin and support tiers are session-only. The same key must
// still work for ordinary customer routes, so the guard is scoped, not blunt.
func TestAdminTierIsSessionOnly(t *testing.T) {
	e := startEnv(t)

	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "boss@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup boss")
	}
	e.verifyLastEmail()
	e.sql(`UPDATE accounts SET is_admin=true, role='admin' WHERE email='boss@e2e.test'`)
	if s := e.do("POST", "/v1/auth/login", map[string]string{"email": "boss@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 200 {
		t.Fatal("boss login")
	}

	// Mint an API key on the ADMIN account, exactly as the device flow does.
	var key struct {
		Token string `json:"token"`
	}
	if s := e.do("POST", "/v1/api-keys", map[string]string{"name": "desktop-host-app"}, &key, ""); s != 201 {
		t.Fatalf("create api key: %d", s)
	}
	if key.Token == "" {
		t.Fatal("no api key token returned")
	}

	// The session still reaches admin (the fix must not break the founder).
	if s := e.do("GET", "/v1/admin/hosts", nil, nil, ""); s != 200 {
		t.Fatalf("session admin read must still work, got %d", s)
	}

	// The key must NOT — not for reads, not for mutations, not for money.
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/v1/admin/hosts", nil},        // requireSupport read
		{"GET", "/v1/admin/billing", nil},      // requireSupport read
		{"GET", "/v1/admin/payouts", nil},      // requireSupport read
		{"GET", "/v1/admin/gateways", nil},     // requireSupport read
		{"GET", "/v1/admin/roles", nil},        // requireAdmin read
		{"POST", "/v1/admin/billing/run", nil}, // requireAdmin mutation
		{"PUT", "/v1/admin/roles", map[string]string{ // privilege escalation attempt
			"email": "boss@e2e.test", "role": "admin"}},
		{"POST", "/v1/admin/hosts", map[string]any{
			"name": "pwn", "instance_type": "rtx4090.1x", "port_block_start": 41000, "disk_budget_gb": 100}},
	} {
		// doBearerOnly, not do: e.cli's jar still holds boss's admin session
		// cookie from the login above, and resolvePrincipal checks the cookie
		// before ever looking at the Authorization header (server.go:233) — a
		// call through the jarred client would authenticate as the SESSION,
		// not the key, and this assertion would pass for the wrong reason
		// (FIX-6: the two RAN-FAILs god investigated were exactly this).
		if s := e.doBearerOnly(c.method, c.path, c.body, nil, key.Token); s != 403 {
			t.Errorf("%s %s via API key must be 403, got %d", c.method, c.path, s)
		}
	}

	// Scoped, not blunt: the same key still authenticates customer routes —
	// doBearerOnly here too, so this is genuinely the key working, not the
	// jar's session cookie.
	if s := e.doBearerOnly("GET", "/v1/instances", nil, nil, key.Token); s != 200 {
		t.Fatalf("API key must still reach customer routes, got %d", s)
	}
	if s := e.doBearerOnly("GET", "/v1/billing", nil, nil, key.Token); s != 200 {
		t.Fatalf("API key must still reach own billing, got %d", s)
	}
}

// AUDIT-1 finding 2 (HIGH): GET /v1/admin/billing is requireSupport but
// honoured ?recompute=1 by calling metering.RunPeriod, which writes
// usage_lines and host_earnings — the operation POST /v1/admin/billing/run
// gates behind requireAdmin. A support account could rewrite the money ledger,
// and being a state-changing GET it was also the one mutation SameSite=Lax
// does not stop.
//
// Regression: the GET writes nothing, whatever query parameters it is given.
//
// A real instance lifecycle is run first so that a recompute has something to
// materialize — against the old code the ?recompute=1 GET created the usage
// line, which is exactly what this asserts must not happen.
func TestAdminBillingGetNeverWrites(t *testing.T) {
	r := bringUp(t) // signs up an is_admin account and holds its session
	e := r.e
	ctx := context.Background()
	r.setOnline()

	inst := r.launch("billed-vm", false)
	time.Sleep(2 * time.Second) // accrue a measurable running span
	if s := e.do("DELETE", "/v1/instances/"+inst, nil, nil, ""); s != 202 {
		t.Fatal("delete")
	}
	e.waitInstanceState(inst, "DESTROYED", 15*time.Second)

	// Billable events now exist in the ledger, but nothing has materialized
	// them yet: both money tables must still be empty.
	counts := func() (lines, earnings int64) {
		t.Helper()
		if err := e.st.Pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM usage_lines),
			(SELECT count(*) FROM host_earnings)`).Scan(&lines, &earnings); err != nil {
			t.Fatalf("counts: %v", err)
		}
		return lines, earnings
	}
	l0, e0 := counts()
	if l0 != 0 || e0 != 0 {
		t.Fatalf("expected no materialized money rows before any recompute, got lines=%d earnings=%d", l0, e0)
	}

	// Every shape of the read, including the parameter that used to mutate.
	for _, path := range []string{
		"/v1/admin/billing",
		"/v1/admin/billing?recompute=1",
		"/v1/admin/billing?period=2026-08-17&recompute=1",
	} {
		if s := e.do("GET", path, nil, nil, ""); s != 200 {
			t.Fatalf("GET %s: %d", path, s)
		}
		if l1, e1 := counts(); l1 != l0 || e1 != e0 {
			t.Fatalf("GET %s wrote to the money ledger: usage_lines %d->%d, host_earnings %d->%d",
				path, l0, l1, e0, e1)
		}
	}

	// The capability still exists where it belongs — moved, not lost.
	if s := e.do("POST", "/v1/admin/billing/run", nil, nil, ""); s != 200 {
		t.Fatalf("admin billing run: %d", s)
	}
	if l2, _ := counts(); l2 == 0 {
		t.Fatal("POST /v1/admin/billing/run produced no usage line — the recompute capability was lost, not moved")
	}
}

// Support tier reaches the read but cannot recompute through it either — the
// tier boundary Δ10 drew, now actually true.
func TestSupportCannotRecomputeBilling(t *testing.T) {
	e := startEnv(t)

	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "boss@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup boss")
	}
	e.verifyLastEmail()
	e.sql(`UPDATE accounts SET is_admin=true, role='admin' WHERE email='boss@e2e.test'`)

	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "helper@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup helper")
	}
	e.verifyLastEmail()
	e.sql(`UPDATE accounts SET role='support' WHERE email='helper@e2e.test'`)

	if s := e.do("POST", "/v1/auth/login", map[string]string{"email": "helper@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 200 {
		t.Fatal("helper login")
	}
	// Support reads the view...
	if s := e.do("GET", "/v1/admin/billing?recompute=1", nil, nil, ""); s != 200 {
		t.Fatalf("support must still read billing, got %d", s)
	}
	// ...but the write path stays admin-only.
	if s := e.do("POST", "/v1/admin/billing/run", nil, nil, ""); s != 403 {
		t.Fatalf("support must NOT recompute billing, got %d", s)
	}
}
