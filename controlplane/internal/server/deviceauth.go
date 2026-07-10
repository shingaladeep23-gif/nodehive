// Device authorization (M4A-3, RFC-8628-style): the desktop host app gets a
// per-device nh_live_ API key without the password ever entering the app.
// App: POST /v1/auth/device/start → shows the user_code → polls
// /v1/auth/device/token. User: signs in on nodehive.io, approves the code at
// /activate (session-only, like API-key creation). The approved poll mints
// the key exactly once (CONSUMED) — the plaintext is never stored.
// Both device endpoints ride the /v1/auth/* rate limiter, hence the 10 s
// poll interval (6/min < the 10/min/IP cap).
package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/store"
)

const (
	deviceCodeTTL     = "15 minutes"
	devicePollSeconds = 10
)

// POST /v1/auth/device/start — unauthenticated; mints the code pair.
func (s *Server) handleDeviceStart(w http.ResponseWriter, r *http.Request) {
	id := auth.NewUUIDv7()
	deviceCode, deviceHash := auth.MintToken(auth.PrefixDevice)
	userCode := auth.NewUserCode()
	if _, err := s.st.Pool.Exec(r.Context(), `INSERT INTO device_authorizations
		(id, device_code_hash, user_code, expires_at)
		VALUES ($1,$2,$3, now() + $4::interval)`, id, deviceHash, userCode, deviceCodeTTL); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"device_code":      deviceCode,
		"user_code":        userCode,
		"verification_uri": s.cfg.BaseURL + "/activate",
		"interval":         devicePollSeconds,
		"expires_in":       900,
	})
}

// POST /v1/auth/device/token — the app's poll. 202 while pending; 200 with the
// minted nh_live_ token exactly once on approval; 403 denied; 410 expired/used.
func (s *Server) handleDeviceToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceCode string `json:"device_code"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil || !strings.HasPrefix(req.DeviceCode, auth.PrefixDevice) {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "device_code required")
		return
	}
	ctx := r.Context()
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var (
		id, status string
		accountID  *string
		expired    bool
	)
	err = tx.QueryRow(ctx, `SELECT id::text, status, account_id::text, expires_at < now()
		FROM device_authorizations WHERE device_code_hash=$1 FOR UPDATE`,
		auth.HashToken(req.DeviceCode)).Scan(&id, &status, &accountID, &expired)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "unknown device code")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	switch {
	case expired || status == "CONSUMED":
		httpx.WriteErr(w, http.StatusGone, httpx.CodeInvalidRequest, "device code expired or already used")
	case status == "DENIED":
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeForbidden, "authorization denied")
	case status == "PENDING":
		httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"status": "authorization_pending", "interval": devicePollSeconds})
	default: // APPROVED: mint once, mark CONSUMED in the same tx
		keyID := auth.NewUUIDv7()
		tok, tokHash := auth.MintToken(auth.PrefixAPIKey)
		if _, err := tx.Exec(ctx, `INSERT INTO api_keys (id, account_id, name, token_hash)
			VALUES ($1,$2,$3,$4)`, keyID, *accountID, "device", tokHash); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		if _, err := tx.Exec(ctx, `UPDATE device_authorizations SET status='CONSUMED' WHERE id=$1`, id); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		if err := store.InsertEvent(ctx, tx, "customer", *accountID, "api_key", keyID, "api_key.device_minted", nil); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		if err := tx.Commit(ctx); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"token": tok, "api_key_id": keyID})
	}
}

// POST /v1/auth/device/approve — session-only (never via API key: a leaked key
// must not be able to mint sibling keys — same trust split as API-key create).
func (s *Server) handleDeviceApprove(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if p.ViaAPIKey {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeForbidden, "device approval needs a dashboard session")
		return
	}
	var req struct {
		UserCode string `json:"user_code"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "user_code required")
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.UserCode))
	tag, err := s.st.Pool.Exec(r.Context(), `UPDATE device_authorizations
		SET account_id=$2, status='APPROVED'
		WHERE user_code=$1 AND status='PENDING' AND expires_at > now()`, code, p.AccountID)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if tag.RowsAffected() != 1 {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "code not found, expired, or already handled")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "approved"})
}
