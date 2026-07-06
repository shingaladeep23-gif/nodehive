// Dashboard (§2.8) page tests: auth redirects, rendered content, R-27/R-28
// display rules, admin-surface hiding, and the security headers (R-37).
package e2e

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// getPage fetches a dashboard page with the session jar, no redirect follow.
func (e *env) getPage(path string) (*http.Response, string) {
	e.t.Helper()
	cli := &http.Client{
		Jar:     e.cli.Jar,
		Timeout: e.cli.Timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := cli.Get(e.ts.URL + path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestDashboardAuthRedirects(t *testing.T) {
	e := startEnv(t)
	for _, path := range []string{"/", "/instances", "/instances/new", "/ssh-keys", "/api-keys"} {
		resp, _ := e.getPage(path)
		if resp.StatusCode != 303 || resp.Header.Get("Location") != "/signin" {
			t.Fatalf("%s anonymous: want 303 -> /signin, got %d -> %q", path, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
	// The admin surface is hidden, not advertised: anonymous gets the signin
	// redirect; a logged-in non-admin gets 404 (tested below).
	if resp, _ := e.getPage("/signin"); resp.StatusCode != 200 {
		t.Fatalf("/signin: %d", resp.StatusCode)
	}
}

func TestDashboardPagesRenderAndHeaders(t *testing.T) {
	e := startEnv(t)
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "dash@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatalf("signup: %d", s)
	}
	e.verifyLastEmail()

	resp, body := e.getPage("/instances")
	if resp.StatusCode != 200 {
		t.Fatalf("/instances: %d", resp.StatusCode)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("missing/weak CSP: %q", csp)
	}
	if !strings.Contains(body, "Create instance") {
		t.Fatal("instances page missing create link")
	}
	// R-27: age display, never "uptime"; R-25: never "automatically".
	for _, banned := range []string{"uptime", "automatically"} {
		if strings.Contains(strings.ToLower(body), banned) {
			t.Fatalf("banned word %q on /instances", banned)
		}
	}

	// Create form: disclosure checkbox is required (blocks submit) and the
	// class card renders from the seeded instance_types row.
	if s := e.do("POST", "/v1/ssh-keys", map[string]string{"name": "main", "public_key": validKey}, nil, ""); s != 201 {
		t.Fatalf("add key: %d", s)
	}
	_, body = e.getPage("/instances/new")
	if !strings.Contains(body, `name="_disclosure" required`) {
		t.Fatal("disclosure checkbox must be required")
	}
	if !strings.Contains(body, "rtx4090.1x") {
		t.Fatal("class card missing")
	}
	if !strings.Contains(body, "NOT backed up") {
		t.Fatal("durability negation (must-say) missing")
	}

	// Keys pages render; API keys page never shows a token or prefix (R-27).
	_, body = e.getPage("/ssh-keys")
	if !strings.Contains(body, "main") {
		t.Fatal("ssh key row missing")
	}
	var keyResp struct {
		Token string `json:"token"`
	}
	if s := e.do("POST", "/v1/api-keys", map[string]string{"name": "ci"}, &keyResp, ""); s != 201 {
		t.Fatalf("create api key: %d", s)
	}
	_, body = e.getPage("/api-keys")
	if strings.Contains(body, keyResp.Token) || strings.Contains(body, "nh_live_") {
		t.Fatal("api-keys page must never render tokens or prefixes (R-27)")
	}

	// Non-admin must not see the admin surface (404, not 403 — unadvertised).
	if resp, _ := e.getPage("/admin/hosts"); resp.StatusCode != 404 {
		t.Fatalf("/admin/hosts as customer: want 404, got %d", resp.StatusCode)
	}
}

// The full instance journey on the dashboard: create via API (as the JS form
// does), watch the detail page through RUNNING, assert §2.8 display rules.
func TestDashboardInstanceDetail(t *testing.T) {
	r := bringUp(t)
	e := r.e
	r.setOnline()
	id := r.launch("dash-vm", false)

	resp, body := e.getPage("/instances/" + id)
	if resp.StatusCode != 200 {
		t.Fatalf("detail: %d", resp.StatusCode)
	}
	for _, want := range []string{
		"RUNNING",
		"ssh ubuntu@gw.nodehive.io -p", // ssh_command
		"ServerAliveInterval",          // long-session tip
		"Force reboot",
		"sudo reboot",        // in-guest hint precedes the button (§3.3)
		"data-confirm-input", // typed-confirm delete
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("detail page missing %q", want)
		}
	}
	// Fingerprints block (R-28, launch-blocking).
	if !strings.Contains(body, "fingerprint") && !strings.Contains(body, "Fingerprint") {
		t.Fatal("fingerprint block missing (R-28)")
	}
	// RUNNING pages poll at 60 s.
	if !strings.Contains(body, `data-poll="60"`) {
		t.Fatal("RUNNING detail must poll at 60s")
	}

	// UNREACHABLE display rule: stale heartbeat + handshake flips the badge and
	// shows the weekly-statement credit copy (R-25 — no "automatically").
	e.sql(`UPDATE hosts SET last_heartbeat_at = now() - interval '10 minutes', wg_handshake_age_s = 900`)
	_, body = e.getPage("/instances/" + id)
	if !strings.Contains(body, "UNREACHABLE") {
		t.Fatal("UNREACHABLE badge missing")
	}
	if !strings.Contains(body, "credited on your weekly statement") {
		t.Fatal("credit copy missing")
	}
	if strings.Contains(strings.ToLower(body), "automatically") {
		t.Fatal("banned word 'automatically' (R-25)")
	}
}

func TestDashboardAdminHosts(t *testing.T) {
	e, hostID, _ := adminWithHost(t)
	_ = hostID
	resp, body := e.getPage("/admin/hosts")
	if resp.StatusCode != 200 {
		t.Fatalf("/admin/hosts as admin: %d", resp.StatusCode)
	}
	for _, want := range []string{"host-1", "ENROLLING", "Onboard a host", "valid 72 h", "50 Mbps+"} {
		if !strings.Contains(body, want) {
			t.Fatalf("admin hosts page missing %q", want)
		}
	}
}

// The verification email link lands on the HTML page and flips the account.
func TestDashboardVerifyEmailPage(t *testing.T) {
	e := startEnv(t)
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "verify@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatalf("signup: %d", s)
	}
	link := e.mail.LastLink()
	i := strings.Index(link, "/verify-email")
	if i < 0 {
		t.Fatalf("verification link must target the dashboard page, got %q", link)
	}
	resp, body := e.getPage(link[i:])
	if resp.StatusCode != 200 || !strings.Contains(body, "verified") {
		t.Fatalf("verify page: %d", resp.StatusCode)
	}
	// Token is single-use: the SSH-key gate must now be open.
	if s := e.do("POST", "/v1/ssh-keys", map[string]string{"name": "k", "public_key": validKey}, nil, ""); s != 201 {
		t.Fatalf("post-verify key add: %d", s)
	}
	// Reusing the link renders the invalid-token page, not a verified one.
	_, body = e.getPage(link[i:])
	if !strings.Contains(body, "invalid or has expired") {
		t.Fatal("reused token must render the failure page")
	}
}
