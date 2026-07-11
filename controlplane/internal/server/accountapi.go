// Account lifecycle: GDPR erasure (Phase 4.6). Scrubs PII while preserving the
// append-only financial/audit ledger — a deleted account can no longer
// authenticate (disabled_at), its identifiers are anonymized, and everything
// it owns is torn down, but invoices/payouts/events survive for legal records.
package server

import (
	"fmt"
	"net/http"

	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/store"
)

// DELETE /v1/account — the caller erases their own account. Requires the typed
// confirmation {"confirm":"delete my account"}. Cascade: active instances are
// marked for deletion (torn down by the normal path), hosts retired + tokens
// revoked, and all credentials/PII removed. Session-only (an API key must not
// be able to nuke the account).
func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if p.ViaAPIKey {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeForbidden, "account deletion needs a dashboard session")
		return
	}
	var req struct {
		Confirm string `json:"confirm"`
	}
	_ = httpx.DecodeJSON(r, &req)
	if req.Confirm != "delete my account" {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest,
			`confirm must be exactly "delete my account"`)
		return
	}
	ctx := r.Context()
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Tear down what the account owns. Active instances -> delete_requested so
	// the pipeline destroys the real VMs; hosts -> RETIRED with tokens revoked.
	if _, err := tx.Exec(ctx, `UPDATE instances SET delete_requested=true, updated_at=now()
		WHERE account_id=$1 AND state NOT IN ('DESTROYED','FAILED')`, p.AccountID); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE hosts SET status='RETIRED', agent_token_hash=NULL,
		enrollment_token_hash=NULL, updated_at=now() WHERE account_id=$1 AND status <> 'RETIRED'`, p.AccountID); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	// Remove credentials + PII-bearing rows.
	for _, q := range []string{
		`DELETE FROM ssh_keys WHERE account_id=$1`,
		`UPDATE api_keys SET revoked_at=now() WHERE account_id=$1 AND revoked_at IS NULL`,
		`DELETE FROM sessions WHERE account_id=$1`,
		`DELETE FROM payout_accounts WHERE account_id=$1`,
		`DELETE FROM device_authorizations WHERE account_id=$1`,
		`DELETE FROM email_verifications WHERE account_id=$1`,
	} {
		if _, err := tx.Exec(ctx, q, p.AccountID); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
	}
	// Anonymize the account row (kept for FK integrity of financial records).
	anonEmail := fmt.Sprintf("deleted-%s@deleted.invalid", p.AccountID)
	if _, err := tx.Exec(ctx, `UPDATE accounts SET email=$2, password_hash='', role='user', is_admin=false,
		spend_cap_usd=NULL, deleted_at=now(), disabled_at=now(), updated_at=now() WHERE id=$1`,
		p.AccountID, anonEmail); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := store.InsertEvent(ctx, tx, "customer", p.AccountID, "account", p.AccountID, "account.deleted", nil); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	// Clear the session cookie (the account is now disabled).
	http.SetCookie(w, &http.Cookie{Name: "nh_session", Value: "", Path: "/", MaxAge: -1})
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
