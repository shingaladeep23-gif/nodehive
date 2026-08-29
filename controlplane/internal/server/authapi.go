package server

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/money"
	"nodehive/controlplane/internal/store"
)

type signupReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	// BillingCountry (ISO-3166 alpha-2) decides the billing currency ONCE, here,
	// and the answer is stored on the account (PAY-2). It is deliberately not
	// re-derived per request from an IP or a header: a customer's currency must
	// not change because they travelled, and a price that moves mid-session is
	// indefensible. Absent or unrecognised => USD. Changing it later is an admin
	// action, not an inference.
	BillingCountry string `json:"billing_country"`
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
	country := strings.ToUpper(strings.TrimSpace(req.BillingCountry))
	_, err = s.st.Pool.Exec(r.Context(),
		`INSERT INTO accounts (id, email, password_hash, billing_country, billing_currency)
		 VALUES ($1,$2,$3,NULLIF($4,''),$5)`,
		accountID, req.Email, hash, country, money.ForCountry(country))
	if err != nil {
		if store.IsUniqueViolation(err, "accounts_email_key") {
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
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": accountID, "email": req.Email,
		"email_verified": false, "billing_currency": money.ForCountry(country)})
}

func (s *Server) sendVerification(r *http.Request, accountID, email string) error {
	tok, tokHash := auth.MintToken("")
	_, err := s.st.Pool.Exec(r.Context(),
		`INSERT INTO email_verifications (token_hash, account_id, expires_at) VALUES ($1,$2, now() + interval '24 hours')`,
		tokHash, accountID)
	if err != nil {
		return err
	}
	// The dashboard page consumes the token and renders the outcome; the /v1
	// endpoint stays for API parity (§2.1 contract).
	link := s.cfg.BaseURL + "/verify-email?token=" + url.QueryEscape(tok)
	return s.mail.SendVerification(r.Context(), email, link)
}

// verifyEmailToken consumes the single-use token; ok=false means invalid or
// expired. Shared by the /v1 JSON endpoint and the /verify-email page.
func (s *Server) verifyEmailToken(ctx context.Context, tok string) (bool, error) {
	h := auth.HashToken(tok)
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var accountID string
	err = tx.QueryRow(ctx,
		`DELETE FROM email_verifications WHERE token_hash=$1 AND expires_at > now() RETURNING account_id::text`, h).
		Scan(&accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE accounts SET email_verified_at = COALESCE(email_verified_at, now()), updated_at = now() WHERE id=$1`, accountID); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// GET /v1/auth/verify-email?token= — single-use token (24 h) sets email_verified_at.
func (s *Server) handleVerifyEmail(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	if tok == "" {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "missing token")
		return
	}
	ok, err := s.verifyEmailToken(r.Context(), tok)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if !ok {
		httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "invalid or expired verification token")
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
	if err != nil {
		// Unknown email. Burn the same argon2 work a real verify costs before
		// answering: short-circuiting here returned in ~1 ms versus ~50-100 ms
		// for a registered address, which made this endpoint a
		// user-enumeration oracle.
		auth.DummyVerify(req.Password)
		httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeInvalidCredential, "invalid email or password")
		return
	}
	if !auth.VerifyPassword(pwHash, req.Password) || disabled != nil {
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
