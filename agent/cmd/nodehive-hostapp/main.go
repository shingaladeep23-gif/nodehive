// nodehive-hostapp is the NodeHive Host Compatibility desktop app: a prospective
// GPU host downloads one .exe, runs it, and sees — in a browser window — whether
// their machine can serve NodeHive (a whole dedicated GPU via Hyper-V DDA) and
// exactly what to fix if not. It is pure Go, no cgo, no runtime dependency: it
// embeds a single-page UI, serves it on 127.0.0.1, and opens it in the system
// browser (Edge/Chrome app-mode window, else the default browser).
//
// It is built to do no harm on any PC: read-only detection (writes nothing to
// disk or registry), binds loopback only (no firewall prompt), never requests
// admin (asInvoker manifest), auto-exits when the window closes (heartbeat), and
// rejects cross-origin/DNS-rebinding access to the local server (Host allowlist
// + per-session token + strict CSP).
//
// Modes:
//
//	(default)     serve the UI and open a window; exits when the window closes
//	--json        run the check, print JSON, exit (headless / CI / scripting)
//	--no-open     serve the UI but do not open a browser (dev / curl); stays up
//	--port N      bind a fixed port (default: an OS-chosen free port)
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"nodehive/agent/internal/gpudetect"
)

// The UI is a prebuilt React bundle (web/apps/hostapp) committed under
// ui/dist, so `go build` needs no Node toolchain. The shell carries a
// __NH_TOKEN__ placeholder in a <meta> tag; assets are static.
//
//go:embed all:ui/dist
var uiFS embed.FS

func main() {
	attachParentConsole() // Windows: route output to the launching console if any; no-op elsewhere.

	jsonOut := flag.Bool("json", false, "run the compatibility check, print JSON, and exit")
	noOpen := flag.Bool("no-open", false, "serve the UI but do not open a browser window")
	port := flag.Int("port", 0, "TCP port to bind on 127.0.0.1 (0 = OS-chosen free port)")
	flag.Parse()

	if *jsonOut {
		vm := runCheck(context.Background())
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(vm)
		os.Exit(exitCodeFor(vm.Verdict))
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		fmt.Fprintln(os.Stderr, "hostapp: cannot bind loopback:", err)
		os.Exit(1)
	}
	url := "http://" + ln.Addr().String() + "/"
	token := randomHex(16)
	lc := &lifecycle{started: time.Now()}

	srv := &http.Server{Handler: newRouter(token, lc)}
	go func() { _ = srv.Serve(ln) }()

	fmt.Println("NodeHive Host Compatibility app running at", url)
	if *noOpen {
		fmt.Println("(--no-open) server stays up; Ctrl-C to stop.")
		select {} // dev mode: no auto-shutdown
	}
	openWindow(url)
	go lc.watch() // exit when the window stops pinging (or never connects)
	<-lc.done

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func exitCodeFor(v gpudetect.Verdict) int {
	switch v {
	case gpudetect.Ready:
		return 0
	case gpudetect.NeedsSetup:
		return 2
	default:
		return 3
	}
}

// ---- lifecycle: self-terminate when the UI is gone (no orphaned server) ----

type lifecycle struct {
	mu       sync.Mutex
	started  time.Time
	lastPing time.Time
	pinged   bool
	done     chan struct{}
	once     sync.Once
}

func (l *lifecycle) ping() {
	l.mu.Lock()
	l.lastPing = time.Now()
	l.pinged = true
	l.mu.Unlock()
}

func (l *lifecycle) stop() { l.once.Do(func() { close(l.done) }) }

func (l *lifecycle) watch() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for range t.C {
		l.mu.Lock()
		pinged, last, started := l.pinged, l.lastPing, l.started
		l.mu.Unlock()
		now := time.Now()
		switch {
		// Prompt close is handled by sendBeacon('/api/quit') on window close. This
		// heartbeat is the crash/hard-kill safety net; the threshold is comfortably
		// above browser background-timer throttling (~60s) so a merely minimized
		// window is never mistaken for a closed one.
		case pinged && now.Sub(last) > 90*time.Second:
			l.stop()
			return
		case !pinged && now.Sub(started) > 120*time.Second: // browser never connected
			l.stop()
			return
		}
	}
}

// ---- router + security middleware (DNS-rebinding / cross-origin defense) ----

func newRouter(token string, lc *lifecycle) http.Handler {
	// done must exist before watch() sets it, so requests before watch can select safely.
	lc.done = make(chan struct{})
	mux := http.NewServeMux()

	dist, err := fs.Sub(uiFS, "ui/dist")
	if err != nil {
		panic(err)
	}
	indexHTML, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		panic("ui/dist/index.html missing — run `npm run build` in web/ and copy dist")
	}
	assets := http.FileServerFS(dist)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !loopbackHost(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		// Bundle assets (JS/CSS/fonts) are static and carry no secrets; the
		// per-session token rides only in the shell's <meta> tag.
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
			assets.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		page := strings.ReplaceAll(string(indexHTML), "__NH_TOKEN__", token)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy",
			"default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(page))
	})

	apiJSON := func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		vm := runCheck(ctx)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(vm)
	}

	mux.HandleFunc("/api/check", secured(token, apiJSON))
	mux.HandleFunc("/api/ping", secured(token, func(w http.ResponseWriter, r *http.Request) {
		lc.ping()
		w.WriteHeader(http.StatusNoContent)
	}))
	// quit accepts the token via query too (sendBeacon can't set headers). Host-checked;
	// worst case a page stops our own throwaway server — no data is exposed.
	mux.HandleFunc("/api/quit", secured(token, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		lc.stop()
	}))
	return mux
}

// secured enforces the loopback Host allowlist + the per-session token.
func secured(token string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !loopbackHost(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		got := r.Header.Get("X-NH-Token")
		if got == "" {
			got = r.URL.Query().Get("t")
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

// loopbackHost rejects any Host that isn't literal loopback — this is what defeats
// DNS rebinding (the attacker's page keeps its own domain in the Host header).
func loopbackHost(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	switch host {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand should never fail; fall back to a time-seeded value.
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// ---- open the UI as an app-style window, else the default browser ----

func openWindow(url string) {
	switch runtime.GOOS {
	case "windows":
		profile := filepath.Join(os.TempDir(), "nodehive-hostapp-profile")
		for _, exe := range browserExes() {
			cmd := exec.Command(exe,
				"--app="+url,
				"--user-data-dir="+profile,
				"--no-first-run",
				"--no-default-browser-check",
			)
			if err := cmd.Start(); err == nil {
				return
			}
		}
		_ = exec.Command("cmd", "/c", "start", "", url).Start()
	case "darwin":
		_ = exec.Command("open", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}

func browserExes() []string {
	var c []string
	pf := os.Getenv("ProgramFiles")
	pfx86 := os.Getenv("ProgramFiles(x86)")
	local := os.Getenv("LOCALAPPDATA")
	add := func(base, rel string) {
		if base != "" {
			c = append(c, filepath.Join(base, rel))
		}
	}
	add(pfx86, `Microsoft\Edge\Application\msedge.exe`)
	add(pf, `Microsoft\Edge\Application\msedge.exe`)
	add(pf, `Google\Chrome\Application\chrome.exe`)
	add(pfx86, `Google\Chrome\Application\chrome.exe`)
	add(local, `Google\Chrome\Application\chrome.exe`)
	return c
}
