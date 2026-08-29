// Account lifecycle: GDPR erasure (Phase 4.6). Scrubs PII while preserving the
// append-only financial/audit ledger — a deleted account can no longer
// authenticate (disabled_at), its identifiers are anonymized, and everything
// it owns is torn down, but invoices/payouts/events survive for legal records.
package server

import (
	"errors"
	"fmt"
	"net/http"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/store"
)

// currentSessionHash returns the SHA-256 of the caller's own session cookie, so
// a bulk revoke can spare the session doing the revoking. Empty when the caller
// has no cookie.
func currentSessionHash(r *http.Request) string {
	c, err := r.Cookie("nh_session")
	if err != nil || c.Value == "" {
		return ""
	}
	return auth.HashToken(c.Value)
}

// POST /v1/account/password — change your own password.
//
// Before this existed there was NO way to change a password and NO way to
// revoke a stolen session: sessions slide 30 days on every use, so a thief with
// a cookie kept it indefinitely and the victim's only remedy was deleting the
// account. Requires the current password (so a hijacked session cannot lock the
// real owner out) and is session-only, per the same trust split that governs
// API-key creation and device approval.
//
// On success every OTHER session is destroyed server-side — the point of the
// endpoint is to evict a thief, so the caller keeps their own session and
// everyone else is signed out.
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if p.ViaAPIKey {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeForbidden, "password changes need a dashboard session")
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "current_password and new_password required")
		return
	}
	ctx := r.Context()

	var pwHash string
	if err := s.st.Pool.QueryRow(ctx, `SELECT password_hash FROM accounts WHERE id=$1`, p.AccountID).Scan(&pwHash); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if !auth.VerifyPassword(pwHash, req.CurrentPassword) {
		httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeInvalidCredential, "current password is incorrect")
		return
	}
	newHash, err := auth.HashPassword(req.NewPassword)
	if errors.Is(err, auth.ErrWeakPassword) {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeWeakPassword, "password must be at least 10 characters")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}

	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `UPDATE accounts SET password_hash=$2, updated_at=now() WHERE id=$1`,
		p.AccountID, newHash); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	// Evict every other session. COALESCE keeps the statement total when the
	// caller somehow has no cookie: then ALL sessions go, which is the safe
	// direction to fail.
	tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE account_id=$1 AND token_hash <> COALESCE($2,'')`,
		p.AccountID, currentSessionHash(r))
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := store.InsertEvent(ctx, tx, "customer", p.AccountID, "account", p.AccountID, "account.password_changed",
		map[string]any{"sessions_revoked": tag.RowsAffected()}); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"status": "password_changed", "other_sessions_revoked": tag.RowsAffected(),
	})
}

// DELETE /v1/account/sessions — sign out everywhere. Destroys every session on
// the account except the caller's own, without requiring a password. This is
// the "I think someone is in my account" button; API keys are revoked
// separately via DELETE /v1/api-keys/{id}, which is why the response reports
// how many are still live.
func (s *Server) handleRevokeSessions(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if p.ViaAPIKey {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeForbidden, "session revocation needs a dashboard session")
		return
	}
	ctx := r.Context()
	tag, err := s.st.Pool.Exec(ctx, `DELETE FROM sessions WHERE account_id=$1 AND token_hash <> COALESCE($2,'')`,
		p.AccountID, currentSessionHash(r))
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	var liveKeys int
	_ = s.st.Pool.QueryRow(ctx, `SELECT count(*) FROM api_keys WHERE account_id=$1 AND revoked_at IS NULL`,
		p.AccountID).Scan(&liveKeys)
	_ = store.InsertEvent(ctx, s.st.Pool, "customer", p.AccountID, "account", p.AccountID, "account.sessions_revoked",
		map[string]any{"sessions_revoked": tag.RowsAffected()})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"status": "revoked", "sessions_revoked": tag.RowsAffected(), "api_keys_still_active": liveKeys,
	})
}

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
