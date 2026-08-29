package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// AUDIT-1 finding 1 (CRITICAL): the auth rate limiter keyed on the LEFTMOST
// X-Forwarded-For entry, which the caller controls — Caddy appends the real
// peer rather than replacing the header. A fresh spoofed value per request
// therefore minted a fresh limiter bucket per request, defeating the only
// brute-force control in the codebase.
//
// Regression: the limiter must bucket on the real peer, so N spoofed requests
// from one machine still hit the cap.
func TestClientIPIgnoresSpoofedXFF(t *testing.T) {
	req := func(xff string) *http.Request {
		r := httptest.NewRequest("POST", "/v1/auth/login", nil)
		r.RemoteAddr = "203.0.113.9:54321" // the real peer
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return r
	}

	t.Run("untrusted_process_ignores_the_header_entirely", func(t *testing.T) {
		// Bare :8080 (dev, direct exposure, any future LB path): the header is
		// attacker-controlled and must not be consulted at all.
		for _, xff := range []string{"", "9.9.9.9", "9.9.9.9, 203.0.113.9", "evil"} {
			if got := clientIP(req(xff), false); got != "203.0.113.9" {
				t.Fatalf("xff=%q: got %q, want the real peer 203.0.113.9", xff, got)
			}
		}
	})

	t.Run("trusted_proxy_takes_the_rightmost_entry", func(t *testing.T) {
		// Behind Caddy: our proxy's appended value is last. A client-supplied
		// prefix must not win.
		if got := clientIP(req("9.9.9.9, 203.0.113.9"), true); got != "203.0.113.9" {
			t.Fatalf("got %q, want the proxy-appended 203.0.113.9", got)
		}
		// Caddyfile pins the header to {remote_host}, so the single-entry case
		// is the steady state.
		if got := clientIP(req("203.0.113.9"), true); got != "203.0.113.9" {
			t.Fatalf("got %q, want 203.0.113.9", got)
		}
		// Absent or empty header falls back to RemoteAddr.
		if got := clientIP(req(""), true); got != "203.0.113.9" {
			t.Fatalf("got %q, want 203.0.113.9", got)
		}
		if got := clientIP(req("9.9.9.9,  "), true); got != "203.0.113.9" {
			t.Fatalf("trailing-empty entry: got %q, want 203.0.113.9", got)
		}
	})

	// The end-to-end property that actually matters: one attacker, one machine,
	// a fresh spoofed XFF per request, still capped.
	t.Run("spoofing_cannot_mint_fresh_buckets", func(t *testing.T) {
		rl := NewRateLimiter(3, time.Minute)
		h := rl.Middleware("/v1/auth/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		codes := map[int]int{}
		for i := 0; i < 10; i++ {
			r := req("")
			// A different forged IP every single request.
			r.Header.Set("X-Forwarded-For", "10.0.0."+string(rune('0'+i)))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			codes[w.Code]++
		}
		if codes[http.StatusOK] != 3 {
			t.Fatalf("limit of 3 not enforced: %v (spoofed XFF is minting buckets)", codes)
		}
		if codes[http.StatusTooManyRequests] != 7 {
			t.Fatalf("want 7 rejections, got %v", codes)
		}
	})
}

// Non-/v1/auth/ paths stay unlimited (the agent long-poll must not be capped).
func TestRateLimiterOnlyGuardsItsPrefix(t *testing.T) {
	rl := NewRateLimiter(2, time.Minute)
	h := rl.Middleware("/v1/auth/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for i := 0; i < 20; i++ {
		r := httptest.NewRequest("GET", "/agent/commands", nil)
		r.RemoteAddr = "203.0.113.9:1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d: agent path must not be rate limited, got %d", i, w.Code)
		}
	}
}
