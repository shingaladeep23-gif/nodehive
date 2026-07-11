package e2e

import (
	"context"
	"testing"
)

// GDPR erasure (Phase 4.6): deleting an account scrubs PII + credentials and
// disables auth, but keeps the financial/audit ledger under an anonymized row.
func TestAccountErasure(t *testing.T) {
	e := startEnv(t)
	ctx := context.Background()

	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "erase@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup")
	}
	e.verifyLastEmail()
	if s := e.do("POST", "/v1/ssh-keys", map[string]string{"name": "k", "public_key": validKey}, nil, ""); s != 201 {
		t.Fatal("key")
	}
	var acctID string
	_ = e.st.Pool.QueryRow(ctx, `SELECT id FROM accounts WHERE email='erase@e2e.test'`).Scan(&acctID)

	// Wrong confirmation is refused.
	if s := e.do("DELETE", "/v1/account", map[string]string{"confirm": "nope"}, nil, ""); s != 422 {
		t.Fatalf("bad confirm must be 422, got %d", s)
	}
	// Correct confirmation erases.
	if s := e.do("DELETE", "/v1/account", map[string]string{"confirm": "delete my account"}, nil, ""); s != 200 {
		t.Fatalf("erasure must be 200, got %d", s)
	}

	// PII scrubbed, account disabled, ssh keys gone, deletion event recorded.
	var email string
	var disabledAt, deletedAt *string
	var pwHash string
	_ = e.st.Pool.QueryRow(ctx, `SELECT email, disabled_at::text, deleted_at::text, password_hash FROM accounts WHERE id=$1`, acctID).
		Scan(&email, &disabledAt, &deletedAt, &pwHash)
	if email == "erase@e2e.test" || disabledAt == nil || deletedAt == nil || pwHash != "" {
		t.Fatalf("PII not scrubbed: email=%s disabled=%v deleted=%v pwEmpty=%v", email, disabledAt != nil, deletedAt != nil, pwHash == "")
	}
	var keyCount int
	_ = e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM ssh_keys WHERE account_id=$1`, acctID).Scan(&keyCount)
	if keyCount != 0 {
		t.Fatalf("ssh keys must be deleted, got %d", keyCount)
	}
	if countEvents(e, acctID, "account.deleted") != 1 {
		t.Fatal("account.deleted event must be recorded")
	}

	// The disabled account can no longer log in.
	if s := e.do("POST", "/v1/auth/login", map[string]string{"email": "erase@e2e.test", "password": "a-very-long-password"}, nil, ""); s == 200 {
		t.Fatal("erased account must not authenticate")
	}
}
