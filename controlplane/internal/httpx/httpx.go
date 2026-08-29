// Package httpx implements the §2.1 conventions: JSON error envelope, request
// logging with token redaction, panic recovery, and the 10/min/IP auth rate limit.
package httpx

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Envelope error codes used across the API (§2.1 tables).
const (
	CodeEmailTaken        = "email_taken"
	CodeWeakPassword      = "weak_password"
	CodeInvalidCredential = "invalid_credentials"
	CodeUnauthorized      = "unauthorized"
	CodeForbidden         = "forbidden"
	CodeNotFound          = "not_found"
	CodeRateLimited       = "rate_limited"
	CodeQuotaExceeded     = "quota_exceeded"
	CodeEmailUnverified   = "email_unverified"
	CodeSSHKeyNotFound    = "ssh_key_not_found"
	CodeNoCapacity        = "no_capacity"
	CodeInvalidPublicKey  = "invalid_public_key"
	CodeDuplicateKey      = "duplicate_key"
	CodeTooManyKeys       = "too_many_keys"
	CodeAlreadyDestroyed  = "already_destroyed"
	CodeCommandInFlight   = "command_in_flight"
	CodeNotRunning        = "not_running"
	CodeInvalidRequest    = "invalid_request"
	CodeBadEnrollToken    = "bad_enrollment_token"
	CodeAlreadyRegistered = "already_registered"
	CodeInvalidTransition = "invalid_transition"
	CodeHasActiveInst     = "has_active_instances"
	CodeSpendCapReached   = "spend_cap_reached"
	// PAY-1: card payments are unavailable (no Razorpay credentials, or a
	// misconfigured rate). Distinct from a declined card, which is a webhook
	// outcome, not a request error.
	CodePaymentsUnavailable = "payments_unavailable"
	CodeBillingRunBusy      = "billing_run_in_progress"
	CodeInternal            = "internal_error"
)

type errBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// WriteErr writes the binding error envelope {"error":{"code","message"}}.
func WriteErr(w http.ResponseWriter, status int, code, message string) {
	var b errBody
	b.Error.Code = code
	b.Error.Message = message
	WriteJSON(w, status, b)
}

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// DecodeJSON decodes a request body, rejecting unknown trailing garbage leniently.
func DecodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	return dec.Decode(v)
}

// Recover wraps a handler with panic recovery (500 + envelope, never a stack to the client).
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic %s %s: %v", r.Method, r.URL.Path, rec)
				WriteErr(w, http.StatusInternalServerError, CodeInternal, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// LogRequests logs method/path/duration. Authorization headers and token query
// params are never logged (§2.1: tokens never logged).
func LogRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		path := r.URL.Path
		if r.URL.Query().Has("token") {
			path += "?token=[REDACTED]"
		}
		log.Printf("%s %s %s", r.Method, path, time.Since(start).Round(time.Millisecond))
	})
}

// RateLimiter is an in-memory sliding-window limiter: 10/min/IP on /v1/auth/* -> 429.
type RateLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	limit  int
	window time.Duration
}

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{hits: map[string][]time.Time{}, limit: limit, window: window}
}

// Allow reports whether ip may proceed at time now.
func (rl *RateLimiter) Allow(ip string, now time.Time) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	cut := now.Add(-rl.window)
	kept := rl.hits[ip][:0]
	for _, t := range rl.hits[ip] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= rl.limit {
		rl.hits[ip] = kept
		return false
	}
	rl.hits[ip] = append(kept, now)
	return true
}

// Middleware applies the limiter to requests whose path has the given prefix.
func (rl *RateLimiter) Middleware(prefix string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, prefix) {
			ip := ClientIP(r)
			if !rl.Allow(ip, time.Now()) {
				WriteErr(w, http.StatusTooManyRequests, CodeRateLimited, "too many requests")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// trustProxy gates whether X-Forwarded-For is consulted at all. Default false:
// a bare :8080 (dev, direct exposure, any future LB path) must never take an
// IP from a header the caller controls, because the rate limiter keys on it.
var trustProxy bool

// SetTrustProxy declares that this process sits behind a reverse proxy that
// rewrites X-Forwarded-For (ops/deploy/Caddyfile pins it to {remote_host}).
// Set once at startup from NH_TRUST_PROXY, before serving.
func SetTrustProxy(v bool) { trustProxy = v }

// ClientIP extracts the caller IP for rate-limiting.
//
// A client can send any X-Forwarded-For it likes, and Caddy APPENDS the real
// peer rather than replacing the header, so the LEFTMOST entry is attacker-
// controlled. Taking it let anyone mint a fresh rate-limit bucket per request
// and brute-force /v1/auth/login without limit. We therefore read the
// RIGHTMOST entry — the one our own trusted proxy appended — and only when
// SetTrustProxy(true) says there is such a proxy.
func ClientIP(r *http.Request) string { return clientIP(r, trustProxy) }

// clientIP is the testable core; trust is threaded explicitly so tests need no
// global state.
func clientIP(r *http.Request, trust bool) string {
	if trust {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
