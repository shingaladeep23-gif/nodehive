package server

import (
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/store"
)

type signupReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// POST /v1/auth/signup — 201 + session; sends verification email (R-01).
// Errors: 409 email_taken, 422 weak_password.
func (s *Server) handleSignup(w http.ResponseWriter, r *http.Request) {
	var req signupReq
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid JSON body")
		return
	}
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	if _, err := mail.ParseAddress(req.Email); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid email address")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if errors.Is(err, auth.ErrWeakPassword) {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeWeakPassword, "password must be at least 10 characters")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}

	accountID := auth.NewUUIDv7()
	_, err = s.st.Pool.Exec(r.Context(),
		`INSERT INTO accounts (id, email, password_hash) VALUES ($1,$2,$3)`, accountID, req.Email, hash)
	if err != nil {
		if strings.Contains(err.Error(), "accounts_email_key") || strings.Contains(err.Error(), "duplicate key") {
			httpx.WriteErr(w, http.StatusConflict, httpx.CodeEmailTaken, "an account with this email already exists")
			return
		}
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	_ = store.InsertEvent(r.Context(), s.st.Pool, "customer", accountID, "account", accountID, "account.created", nil)

	if err := s.sendVerification(r, accountID, req.Email); err != nil {
		// Account exists; verification can be re-triggered. Surface degraded, not failed.
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "account created but verification email failed; contact hello@nodehive.io")
		return
	}

	sessTok, sessHash := auth.MintToken("")
	_, err = s.st.Pool.Exec(r.Context(),
		`INSERT INTO sessions (token_hash, account_id, expires_at) VALUES ($1,$2, now() + interval '30 days')`,
		sessHash, accountID)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	s.setSessionCookie(w, sessTok)
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": accountID, "email": req.Email, "email_verified": false})
}

func (s *Server) sendVerification(r *http.Request, accountID, email string) error {
	tok, tokHash := auth.MintToken("")
	_, err := s.st.Pool.Exec(r.Context(),
		`INSERT INTO email_verifications (token_hash, account_id, expires_at) VALUES ($1,$2, now() + interval '24 hours')`,
		tokHash, accountID)
	if err != nil {
		return err
	}
	link := s.cfg.BaseURL + "/v1/auth/verify-email?token=" + url.QueryEscape(tok)
	return s.mail.SendVerification(r.Context(), email, link)
}

// GET /v1/auth/verify-email?token= — single-use token (24 h) sets email_verified_at.
func (s *Server) handleVerifyEmail(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	if tok == "" {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "missing token")
		return
	}
	h := auth.HashToken(tok)
	tx, err := s.st.Pool.Begin(r.Context())
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer tx.Rollback(r.Context()) //nolint:errcheck
	var accountID string
	err = tx.QueryRow(r.Context(),
		`DELETE FROM email_verifications WHERE token_hash=$1 AND expires_at > now() RETURNING account_id::text`, h).
		Scan(&accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "invalid or expired verification token")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if _, err := tx.Exec(r.Context(),
		`UPDATE accounts SET email_verified_at = COALESCE(email_verified_at, now()), updated_at = now() WHERE id=$1`, accountID); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "verified"})
}

// POST /v1/auth/login — sets nh_session.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req signupReq
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid JSON body")
		return
	}
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	var accountID, pwHash string
	var disabled *time.Time
	err := s.st.Pool.QueryRow(r.Context(),
		`SELECT id::text, password_hash, disabled_at FROM accounts WHERE email=$1`, req.Email).
		Scan(&accountID, &pwHash, &disabled)
	if err != nil || disabled != nil || !auth.VerifyPassword(pwHash, req.Password) {
		httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeInvalidCredential, "invalid email or password")
		return
	}
	sessTok, sessHash := auth.MintToken("")
	if _, err := s.st.Pool.Exec(r.Context(),
		`INSERT INTO sessions (token_hash, account_id, expires_at) VALUES ($1,$2, now() + interval '30 days')`,
		sessHash, accountID); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	s.setSessionCookie(w, sessTok)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// POST /v1/auth/logout — revokes the session server-side.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("nh_session"); err == nil {
		_, _ = s.st.Pool.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, auth.HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: "nh_session", Value: "", Path: "/", MaxAge: -1})
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
