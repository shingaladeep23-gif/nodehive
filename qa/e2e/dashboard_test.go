// Console SPA tests (§2.8 successor): the embedded bundle serves on every
// non-API path with the security headers (R-37), /v1/me drives client-side
// auth, and the must-say copy + display rules (R-25/R-27/R-28) are enforced
// against the shipped bundle and the SPA source.
package e2e

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// getPage fetches a console path with the session jar, no redirect follow.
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

// TestConsoleShellAndHeaders: every client-routed path serves the SPA shell
// with the strict CSP; unknown API paths stay JSON-side 404s (no HTML to curl).
func TestConsoleShellAndHeaders(t *testing.T) {
	e := startEnv(t)
	for _, path := range []string{"/", "/instances", "/instances/new", "/ssh-keys", "/api-keys", "/signin", "/billing", "/hosts", "/admin/hosts"} {
		resp, body := e.getPage(path)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: want 200 shell, got %d", path, resp.StatusCode)
		}
		if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") ||
			!strings.Contains(csp, "script-src 'self'") {
			t.Fatalf("%s: missing/weak CSP: %q", path, csp)
		}
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: missing nosniff", path)
		}
		if !strings.Contains(body, `id="root"`) {
			t.Fatalf("%s: not the SPA shell", path)
		}
		// R-37: the shell must not carry inline scripts the CSP would then need
		// to allow.
		if strings.Contains(body, "<script>") {
			t.Fatalf("%s: inline script in shell", path)
		}
	}
	// API prefixes never fall through to HTML.
	for _, path := range []string{"/v1/definitely-not-a-route", "/agent/nope", "/gateway/nope"} {
		resp, body := e.getPage(path)
		if resp.StatusCode != 404 || strings.Contains(body, "<html") {
			t.Fatalf("%s: want plain 404, got %d (html=%v)", path, resp.StatusCode, strings.Contains(body, "<html"))
		}
	}
	// Hashed assets are served immutable.
	_, shell := e.getPage("/")
	m := regexp.MustCompile(`/assets/[^"]+\.js`).FindString(shell)
	if m == "" {
		t.Fatal("shell references no JS bundle")
	}
	resp, _ := e.getPage(m)
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("bundle %s: %d cache=%q", m, resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
}

// TestConsoleMe: /v1/me is the SPA's auth probe — quiet false for anonymous,
// full principal for a session, email_verified flips with the token.
func TestConsoleMe(t *testing.T) {
	e := startEnv(t)
	var me struct {
		Authenticated bool   `json:"authenticated"`
		Email         string `json:"email"`
		IsAdmin       bool   `json:"is_admin"`
		EmailVerified bool   `json:"email_verified"`
	}
	if s := e.do("GET", "/v1/me", nil, &me, ""); s != 200 || me.Authenticated {
		t.Fatalf("anonymous /v1/me: %d authenticated=%v", s, me.Authenticated)
	}
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "me@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatalf("signup: %d", s)
	}
	if s := e.do("GET", "/v1/me", nil, &me, ""); s != 200 || !me.Authenticated || me.Email != "me@e2e.test" || me.EmailVerified {
		t.Fatalf("pre-verify /v1/me: %d %+v", s, me)
	}
	e.verifyLastEmail()
	if s := e.do("GET", "/v1/me", nil, &me, ""); s != 200 || !me.EmailVerified || me.IsAdmin {
		t.Fatalf("post-verify /v1/me: %d %+v", s, me)
	}
}

// TestConsoleBundleMustSays: the copy rules that used to be asserted on
// server-rendered HTML now ship inside the JS bundle — assert they're there
// (launch-gated must-says), and that tokens/prefixes never render (R-27 is a
// runtime rule; here we keep the prefix out of UI copy entirely).
func TestConsoleBundleMustSays(t *testing.T) {
	e := startEnv(t)
	_, shell := e.getPage("/")
	js := regexp.MustCompile(`/assets/[^"]+\.js`).FindString(shell)
	if js == "" {
		t.Fatal("shell references no JS bundle")
	}
	_, bundle := e.getPage(js)
	for _, want := range []string{
		"NOT backed up",                     // durability must-say on the create form
		"credited on your weekly statement", // interruption credit copy (R-25 wording)
		"ServerAliveInterval",               // long-session tip (§3.3)
		"Force reboot",                      // D5 ruling control
		"sudo reboot",                       // in-guest hint precedes the button (§3.3)
		"identity-verified",                 // host-visibility disclosure
		"fingerprint",                       // R-28 fingerprint display
		"valid 72 h",                        // admin onboarding token TTL copy
		"50 Mbps",                           // host qualification line
	} {
		if !strings.Contains(bundle, want) {
			t.Fatalf("bundle missing must-say %q", want)
		}
	}
	if strings.Contains(bundle, "nh_live_") {
		t.Fatal("bundle must never mention the API-key prefix (R-27)")
	}
}

// TestConsoleSourceBannedWords: R-27 (never "uptime") and R-25 (never
// "automatically") on our own copy — scanned at the SPA source so vendored
// library strings can't false-positive.
func TestConsoleSourceBannedWords(t *testing.T) {
	root := filepath.Join("..", "..", "web", "apps", "dashboard", "src")
	if _, err := os.Stat(root); err != nil {
		t.Skipf("SPA source not present: %v", err)
	}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".tsx") && !strings.HasSuffix(path, ".ts") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "*") || strings.HasPrefix(trimmed, "/*") {
				continue // code comments may cite the rules by name
			}
			lower := strings.ToLower(line)
			for _, banned := range []string{"uptime", "automatically"} {
				if strings.Contains(lower, banned) {
					t.Errorf("%s:%d: banned word %q: %s", path, i+1, banned, trimmed)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The instance journey the console rides on: /v1 detail carries everything the
// detail page renders (ssh_command, fingerprints per R-28, host_reachable for
// the UNREACHABLE badge).
func TestConsoleInstanceDetailPayload(t *testing.T) {
	r := bringUp(t)
	e := r.e
	r.setOnline()
	id := r.launch("dash-vm", false)

	var det struct {
		State         string   `json:"state"`
		SSHCommand    *string  `json:"ssh_command"`
		Fingerprints  []string `json:"host_key_fingerprints"`
		HostReachable bool     `json:"host_reachable"`
	}
	if s := e.do("GET", "/v1/instances/"+id, nil, &det, ""); s != 200 {
		t.Fatalf("detail: %d", s)
	}
	if det.State != "RUNNING" {
		t.Fatalf("state: %s", det.State)
	}
	if det.SSHCommand == nil || !strings.Contains(*det.SSHCommand, "ssh ubuntu@gw.nodehive.io -p") {
		t.Fatalf("ssh_command: %v", det.SSHCommand)
	}
	if len(det.Fingerprints) == 0 {
		t.Fatal("fingerprints missing (R-28)")
	}
	if !det.HostReachable {
		t.Fatal("fresh host must be reachable")
	}
	// Stale heartbeat + handshake flips host_reachable — the SPA's badge input.
	e.sql(`UPDATE hosts SET last_heartbeat_at = now() - interval '10 minutes', wg_handshake_age_s = 900`)
	if s := e.do("GET", "/v1/instances/"+id, nil, &det, ""); s != 200 || det.HostReachable {
		t.Fatalf("want host_reachable=false after stale heartbeat, got %+v", det)
	}
}

// The verification email link lands on the SPA route; the token is consumed
// via /v1 (single-use), and the SSH-key gate opens.
func TestConsoleVerifyEmailFlow(t *testing.T) {
	e := startEnv(t)
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "verify@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatalf("signup: %d", s)
	}
	link := e.mail.LastLink()
	i := strings.Index(link, "/verify-email")
	if i < 0 {
		t.Fatalf("verification link must target the console route, got %q", link)
	}
	// The SPA route serves the shell…
	if resp, _ := e.getPage(link[i:]); resp.StatusCode != 200 {
		t.Fatalf("verify shell: %d", resp.StatusCode)
	}
	// …and consumes the token through the API, exactly as the page's JS does.
	token := link[strings.Index(link, "token=")+len("token="):]
	if s := e.do("GET", "/v1/auth/verify-email?token="+token, nil, nil, ""); s != 200 {
		t.Fatalf("verify token: %d", s)
	}
	if s := e.do("POST", "/v1/ssh-keys", map[string]string{"name": "k", "public_key": validKey}, nil, ""); s != 201 {
		t.Fatalf("post-verify key add: %d", s)
	}
	// Single-use: reuse fails.
	if s := e.do("GET", "/v1/auth/verify-email?token="+token, nil, nil, ""); s == 200 {
		t.Fatal("reused token must fail")
	}
}
