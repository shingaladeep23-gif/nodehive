package e2e

import "testing"

// Δ10 multi-admin roles: an admin grants a support role; support can read admin
// views but not mutate; nobody can demote themselves out of admin.
func TestAdminRoles(t *testing.T) {
	e := startEnv(t)

	// Admin (via is_admin, backfilled to role=admin by migration 0014).
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "boss@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup boss")
	}
	e.verifyLastEmail()
	e.sql(`UPDATE accounts SET is_admin=true, role='admin' WHERE email='boss@e2e.test'`)

	// A second account to promote to support.
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "helper@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup helper")
	}
	e.verifyLastEmail()
	e.sql(`UPDATE accounts SET email_verified_at=now() WHERE email='helper@e2e.test'`)

	// Re-auth as boss (verifyLastEmail doesn't change the session, but the last
	// signup switched the cookie jar to helper) → log back in as boss.
	if s := e.do("POST", "/v1/auth/login", map[string]string{"email": "boss@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 200 {
		t.Fatal("boss login")
	}
	if s := e.do("PUT", "/v1/admin/roles", map[string]string{"email": "helper@e2e.test", "role": "support"}, nil, ""); s != 200 {
		t.Fatalf("grant support: %d", s)
	}
	var roles []struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	e.do("GET", "/v1/admin/roles", nil, &roles, "")
	if len(roles) != 2 {
		t.Fatalf("expected boss+helper in roles, got %+v", roles)
	}
	// Admin cannot demote self.
	if s := e.do("PUT", "/v1/admin/roles", map[string]string{"email": "boss@e2e.test", "role": "user"}, nil, ""); s != 403 {
		t.Fatalf("self-demote must be 403, got %d", s)
	}

	// Support: can read admin views, cannot mutate.
	if s := e.do("POST", "/v1/auth/login", map[string]string{"email": "helper@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 200 {
		t.Fatal("helper login")
	}
	if s := e.do("GET", "/v1/admin/hosts", nil, nil, ""); s != 200 {
		t.Fatalf("support must read fleet, got %d", s)
	}
	if s := e.do("GET", "/v1/admin/payouts", nil, nil, ""); s != 200 {
		t.Fatalf("support must read payouts, got %d", s)
	}
	if s := e.do("POST", "/v1/admin/hosts", map[string]any{"name": "z", "instance_type": "rtx4090.1x", "port_block_start": 41000, "disk_budget_gb": 100}, nil, ""); s != 403 {
		t.Fatalf("support must NOT create hosts, got %d", s)
	}
	if s := e.do("PUT", "/v1/admin/roles", map[string]string{"email": "boss@e2e.test", "role": "user"}, nil, ""); s != 403 {
		t.Fatalf("support must NOT manage roles, got %d", s)
	}
}
