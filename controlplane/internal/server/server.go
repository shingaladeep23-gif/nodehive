// Package server wires the monolith's HTTP surface: customer /v1, admin
// /v1/admin, agent /agent, and GET /healthz — per the §2.1 tables. It is shared
// by cmd/nodehive-api and the test harness.
package server

import (
	"context"
	"net/http"
	"time"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/mailer"
	"nodehive/controlplane/internal/payments"
	"nodehive/controlplane/internal/store"
)

// Nudger is the scheduler seam (inline placement after create; fleet
// data-volume default for availability math + dashboard copy, Δ2).
type Nudger interface {
	Nudge(instanceID, pinHostID string)
	DataVolumeGB() int
}

type Config struct {
	GatewayHost  string // gw.nodehive.io — rendered into ssh_command
	BaseURL      string // for verification links
	CookieSecure bool   // false in local dev/tests (no TLS)
	// AuthRatePerMin caps unauthenticated /v1/auth/* requests per IP per minute.
	// 0 => the production default (10). Raised by load/E2E harnesses that drive
	// many auth flows from a single IP.
	AuthRatePerMin int
	// Payments is the inbound rail (PAY-1). Zero value = not configured, which
	// is correct until the India entity exists: top-up then answers 503 and no
	// webhook can ever verify (an empty secret rejects every signature).
	Payments payments.Client
}

type Server struct {
	cfg    Config
	st     *store.Store
	mail   mailer.Mailer
	sched  Nudger
	limits *httpx.RateLimiter
	// topupLimits bounds POST /v1/billing/topup per ACCOUNT (AUDIT-5 FIX-8),
	// not per IP like limits above — see the constant's doc in paymentsapi.go
	// for why the two must not be conflated on this endpoint.
	topupLimits *httpx.RateLimiter
	// pay is the inbound payment rail (PAY-1). Never nil; an unconfigured
	// client returns ErrNotConfigured and /v1/billing/topup answers 503, which
	// is the expected state until the India entity is registered.
	pay *payments.Client
}

func New(cfg Config, st *store.Store, mail mailer.Mailer, sched Nudger) http.Handler {
	authRate := cfg.AuthRatePerMin
	if authRate <= 0 {
		authRate = 10 // production default
	}
	pay := cfg.Payments
	if pay.Currency == "" {
		pay.Currency = "USD"
	}
	s := &Server{cfg: cfg, st: st, mail: mail, sched: sched,
		limits:      httpx.NewRateLimiter(authRate, time.Minute),
		topupLimits: httpx.NewRateLimiter(topupRateLimitPerMin, time.Minute),
		pay:         &pay}

	mux := http.NewServeMux()

	// Health (deploy smoke + UptimeRobot anchor).
	mux.HandleFunc("GET /healthz", s.handleHealthz)

	// Auth surface.
	mux.HandleFunc("POST /v1/auth/signup", s.handleSignup)
	mux.HandleFunc("GET /v1/auth/verify-email", s.handleVerifyEmail)
	mux.HandleFunc("POST /v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /v1/auth/logout", s.requireCustomer(s.handleLogout))

	// Account erasure (GDPR right-to-erasure, Phase 4.6).
	mux.HandleFunc("DELETE /v1/account", s.requireCustomer(s.handleDeleteAccount))

	// Credential self-service. Without these a customer whose session cookie
	// was stolen had no remedy at all: sessions slide 30 days on every use, so
	// the thief kept access indefinitely and deleting the account was the only
	// escape. Both are session-only.
	mux.HandleFunc("POST /v1/account/password", s.requireCustomer(s.handleChangePassword))
	mux.HandleFunc("DELETE /v1/account/sessions", s.requireCustomer(s.handleRevokeSessions))

	// API keys (create is session-only: blocks key->key escalation).
	// Device authorization (M4A-3): start/token are unauthenticated (the app
	// has no credentials yet) and ride the /v1/auth/* rate limiter; approve is
	// session-only inside the handler.
	mux.HandleFunc("POST /v1/auth/device/start", s.handleDeviceStart)
	mux.HandleFunc("POST /v1/auth/device/token", s.handleDeviceToken)
	mux.HandleFunc("POST /v1/auth/device/approve", s.requireCustomer(s.handleDeviceApprove))

	mux.HandleFunc("POST /v1/api-keys", s.requireCustomer(s.handleCreateAPIKey))
	mux.HandleFunc("GET /v1/api-keys", s.requireCustomer(s.handleListAPIKeys))
	mux.HandleFunc("DELETE /v1/api-keys/{id}", s.requireCustomer(s.handleDeleteAPIKey))

	// SSH keys.
	mux.HandleFunc("POST /v1/ssh-keys", s.requireCustomer(s.handleCreateSSHKey))
	mux.HandleFunc("GET /v1/ssh-keys", s.requireCustomer(s.handleListSSHKeys))
	mux.HandleFunc("DELETE /v1/ssh-keys/{id}", s.requireCustomer(s.handleDeleteSSHKey))

	// Instances.
	mux.HandleFunc("POST /v1/instances", s.requireCustomer(s.handleCreateInstance))
	mux.HandleFunc("GET /v1/instances", s.requireCustomer(s.handleListInstances))
	mux.HandleFunc("GET /v1/instances/{id}", s.requireCustomer(s.handleGetInstance))
	mux.HandleFunc("GET /v1/instances/{id}/sessions", s.requireCustomer(s.handleInstanceSessions))
	mux.HandleFunc("DELETE /v1/instances/{id}", s.requireCustomer(s.handleDeleteInstance))
	mux.HandleFunc("POST /v1/instances/{id}/reboot", s.requireCustomer(s.handleRebootInstance))
	mux.HandleFunc("GET /v1/instance-types", s.requireCustomer(s.handleInstanceTypes))

	// Admin.
	// Self-serve hosts (M4A-3 / HOST-1): account-scoped supply side.
	mux.HandleFunc("POST /v1/hosts", s.requireCustomer(s.handleCreateHost))
	mux.HandleFunc("GET /v1/hosts", s.requireCustomer(s.handleListHosts))
	mux.HandleFunc("GET /v1/hosts/{id}", s.requireCustomer(s.handleGetHost))
	mux.HandleFunc("GET /v1/hosts/{id}/earnings", s.requireCustomer(s.handleHostEarnings))
	mux.HandleFunc("PUT /v1/hosts/{id}/availability", s.requireCustomer(s.handleSetHostAvailability))
	mux.HandleFunc("DELETE /v1/hosts/{id}", s.requireCustomer(s.handleDeleteHost))

	// Money (Phase 4): renter billing + host payouts. Reads materialized records.
	mux.HandleFunc("GET /v1/billing", s.requireCustomer(s.handleBilling))
	// Inbound payments (PAY-1). Top-up rides the /v1/auth/* rate limiter's
	// sibling: it is authenticated, so the account is the natural bound.
	mux.HandleFunc("POST /v1/billing/topup", s.requireCustomer(s.handleCreateTopUp))
	// The provider calls this one, so it cannot be session-authenticated: the
	// HMAC signature over the raw body IS the authentication.
	mux.HandleFunc("POST /webhooks/razorpay", s.handleRazorpayWebhook)
	mux.HandleFunc("PUT /v1/billing/spend-cap", s.requireCustomer(s.handleSetSpendCap))
	mux.HandleFunc("PUT /v1/payout-account", s.requireCustomer(s.handleSetPayoutAccount))
	mux.HandleFunc("GET /v1/payouts", s.requireCustomer(s.handlePayouts))

	// Shadow-billing comparison view (Phase 4.1): computed usage vs the manual
	// weekly statements. Admin-only; nothing charges off this.
	// Read-only admin views: support tier may see them. Mutations stay admin.
	mux.HandleFunc("GET /v1/admin/billing", s.requireSupport(s.handleAdminBilling))
	mux.HandleFunc("POST /v1/admin/billing/run", s.requireAdmin(s.handleAdminBillingRun))
	mux.HandleFunc("GET /v1/admin/payouts", s.requireSupport(s.handleAdminPayouts))
	mux.HandleFunc("POST /v1/admin/payouts/{id}/mark-paid", s.requireAdmin(s.handleAdminMarkPaid))

	mux.HandleFunc("POST /v1/admin/hosts", s.requireAdmin(s.handleAdminCreateHost))
	mux.HandleFunc("GET /v1/admin/hosts", s.requireSupport(s.handleAdminListHosts))
	mux.HandleFunc("PATCH /v1/admin/hosts/{id}", s.requireAdmin(s.handleAdminPatchHost))
	mux.HandleFunc("POST /v1/admin/hosts/{id}/revoke-token", s.requireAdmin(s.handleAdminRevokeToken))

	// Approved agent builds (AUDIT-1 finding 4). The allowlist fails closed, so
	// this is the path by which a build becomes trusted at all — read is
	// support-visible, approving/revoking is admin.
	mux.HandleFunc("GET /v1/admin/approved-agents", s.requireSupport(s.handleAdminListApprovedAgents))
	mux.HandleFunc("POST /v1/admin/approved-agents", s.requireAdmin(s.handleAdminApproveAgent))
	mux.HandleFunc("DELETE /v1/admin/approved-agents/{sha256}", s.requireAdmin(s.handleAdminRevokeAgent))

	// Currency + price lists (PAY-2). Reads are support-visible; setting a
	// price or an account currency is admin, and therefore session-only.
	mux.HandleFunc("GET /v1/admin/prices", s.requireSupport(s.handleAdminListPrices))
	mux.HandleFunc("PUT /v1/admin/prices", s.requireAdmin(s.handleAdminSetPrice))
	mux.HandleFunc("PUT /v1/admin/accounts/{id}/currency", s.requireAdmin(s.handleAdminSetAccountCurrency))

	// Role management (Δ10): admin grants/revokes support+admin roles.
	mux.HandleFunc("GET /v1/admin/roles", s.requireAdmin(s.handleAdminListRoles))
	mux.HandleFunc("PUT /v1/admin/roles", s.requireAdmin(s.handleAdminSetRole))

	// Orchestrator: gateway provisioning (admin) + the gateway control plane.
	mux.HandleFunc("POST /v1/admin/gateways", s.requireAdmin(s.handleAdminCreateGateway))
	mux.HandleFunc("GET /v1/admin/gateways", s.requireSupport(s.handleAdminListGateways))
	// Parity with host token revoke (R-18): a compromised gateway VPS keeps
	// reading the whole fleet's WG topology and every renter's SSH port until
	// its token is cut off, and there was previously no way to cut it.
	mux.HandleFunc("POST /v1/admin/gateways/{id}/revoke-token", s.requireAdmin(s.handleAdminRevokeGatewayToken))

	// Console SPA (§2.8 successor) — same origin (R-29), embedded bundle; all
	// non-API GETs fall through to the client-routed shell.
	mux.HandleFunc("GET /v1/me", s.handleMe)
	mux.Handle("GET /", spaHandler())

	// Agent (per-host bearer; token IS the host identity).
	mux.HandleFunc("POST /agent/register", s.handleAgentRegister)
	mux.HandleFunc("POST /agent/heartbeat", s.requireAgent(s.handleAgentHeartbeat))
	mux.HandleFunc("GET /agent/commands", s.requireAgent(s.handleAgentCommands))
	mux.HandleFunc("POST /agent/commands/{id}/result", s.requireAgent(s.handleAgentResult))

	// Gateway control plane (orchestrator; per-gateway bearer, outbound-only).
	mux.HandleFunc("POST /gateway/register", s.handleGatewayRegister)
	mux.HandleFunc("GET /gateway/peers", s.requireGateway(s.handleGatewayPeers))
	mux.HandleFunc("POST /gateway/connections", s.requireGateway(s.handleGatewayConnections))

	var h http.Handler = mux
	h = s.limits.Middleware("/v1/auth/", h)
	// Throttle the unauthenticated enrollment edge (WS-4): a real agent registers
	// once, so a generous per-IP cap blocks enroll-token spraying without
	// affecting authenticated /agent/heartbeat|commands (exact prefix).
	h = httpx.NewRateLimiter(20, time.Minute).Middleware("/agent/register", h)
	h = httpx.NewRateLimiter(20, time.Minute).Middleware("/gateway/register", h)
	h = httpx.LogRequests(h)
	h = httpx.Recover(h)
	return h
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var one int
	if err := s.st.Pool.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded", "db": "error"})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "db": "ok"})
}

// ---- principals ----

type principal struct {
	AccountID     string
	IsAdmin       bool
	Role          string // user | support | admin (Δ10)
	ViaAPIKey     bool
	EmailVerified bool
}

// IsSupport reports read-only admin access (support tier or full admin).
func (p principal) IsSupport() bool { return p.IsAdmin || p.Role == "support" }

type ctxKey int

const principalKey ctxKey = 1

func principalFrom(r *http.Request) principal {
	p, _ := r.Context().Value(principalKey).(principal)
	return p
}

// resolvePrincipal: session cookie or nh_live_ bearer (§2.1 auth table).
func (s *Server) resolvePrincipal(r *http.Request) (principal, bool) {
	ctx := r.Context()
	if c, err := r.Cookie("nh_session"); err == nil && c.Value != "" {
		h := auth.HashToken(c.Value)
		var p principal
		var verified *time.Time
		err := s.st.Pool.QueryRow(ctx, `SELECT a.id::text, a.is_admin, a.role, a.email_verified_at
			FROM sessions s JOIN accounts a ON a.id = s.account_id
			WHERE s.token_hash=$1 AND s.expires_at > now() AND a.disabled_at IS NULL`, h).
			Scan(&p.AccountID, &p.IsAdmin, &p.Role, &verified)
		if err == nil {
			p.EmailVerified = verified != nil
			// 30-day sliding expiry, refreshed on use.
			_, _ = s.st.Pool.Exec(ctx, `UPDATE sessions SET expires_at = now() + interval '30 days' WHERE token_hash=$1`, h)
			return p, true
		}
	}
	if ah := r.Header.Get("Authorization"); len(ah) > 7 && ah[:7] == "Bearer " {
		tok := ah[7:]
		if len(tok) > len(auth.PrefixAPIKey) && tok[:len(auth.PrefixAPIKey)] == auth.PrefixAPIKey {
			h := auth.HashToken(tok)
			var p principal
			var verified *time.Time
			err := s.st.Pool.QueryRow(ctx, `SELECT a.id::text, a.is_admin, a.role, a.email_verified_at
				FROM api_keys k JOIN accounts a ON a.id = k.account_id
				WHERE k.token_hash=$1 AND k.revoked_at IS NULL AND a.disabled_at IS NULL`, h).
				Scan(&p.AccountID, &p.IsAdmin, &p.Role, &verified)
			if err == nil {
				p.EmailVerified = verified != nil
				p.ViaAPIKey = true
				_, _ = s.st.Pool.Exec(ctx, `UPDATE api_keys SET last_used_at = now() WHERE token_hash=$1`, h)
				return p, true
			}
		}
	}
	return principal{}, false
}

func (s *Server) requireCustomer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.resolvePrincipal(r)
		if !ok {
			httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "authentication required")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	}
}

// Admin and support tiers are SESSION ONLY — the same trust split API-key
// creation and device approval already enforce. An nh_live_ key inherits its
// account's role, and the device flow hands such a key to the desktop host app
// on a consumer machine; without this, that key would carry full admin.
func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.requireCustomer(func(w http.ResponseWriter, r *http.Request) {
		p := principalFrom(r)
		if p.ViaAPIKey {
			httpx.WriteErr(w, http.StatusForbidden, httpx.CodeForbidden, "admin actions need a dashboard session")
			return
		}
		if !p.IsAdmin {
			httpx.WriteErr(w, http.StatusForbidden, httpx.CodeForbidden, "admin only")
			return
		}
		next(w, r)
	})
}

// requireSupport gates read-only admin surfaces to the support tier or above
// (Δ10); mutations still use requireAdmin. Session-only for the same reason.
func (s *Server) requireSupport(next http.HandlerFunc) http.HandlerFunc {
	return s.requireCustomer(func(w http.ResponseWriter, r *http.Request) {
		p := principalFrom(r)
		if p.ViaAPIKey {
			httpx.WriteErr(w, http.StatusForbidden, httpx.CodeForbidden, "admin actions need a dashboard session")
			return
		}
		if !p.IsSupport() {
			httpx.WriteErr(w, http.StatusForbidden, httpx.CodeForbidden, "admin or support only")
			return
		}
		next(w, r)
	})
}

// requireAgent resolves nh_host_ bearers; the resolved host id IS the identity.
func (s *Server) requireAgent(next func(w http.ResponseWriter, r *http.Request, hostID string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ah := r.Header.Get("Authorization")
		if len(ah) <= 7 || ah[:7] != "Bearer " {
			httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "agent token required")
			return
		}
		h := auth.HashToken(ah[7:])
		var hostID string
		err := s.st.Pool.QueryRow(r.Context(),
			`SELECT id::text FROM hosts WHERE agent_token_hash=$1`, h).Scan(&hostID)
		if err != nil {
			// Revoked (R-18) or unknown -> 401; agent halts and retries auth.
			httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "invalid agent token")
			return
		}
		next(w, r, hostID)
	}
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: "nh_session", Value: token, Path: "/",
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
		MaxAge: 30 * 24 * 3600,
	})
}
