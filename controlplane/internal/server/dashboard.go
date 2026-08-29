// Console SPA (§2.8 successor): a prebuilt React bundle (web/apps/dashboard)
// embedded in the binary and served on the same origin as /v1 (R-29) with the
// same strict CSP (R-37: no inline scripts). Auth gating is client-side — the
// SPA calls GET /v1/me and routes to /signin — while every read and mutation
// still goes through the /v1 JSON handlers, so FSM/validation logic stays
// single-sourced. webdist is committed so `go build` needs no Node toolchain.
package server

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed all:webdist
var webFS embed.FS

// spaHandler serves the console: real files from the bundle (hashed assets are
// immutable), and the index.html shell for every client-routed path. API-ish
// prefixes 404 instead of returning HTML to a JSON client.
func spaHandler() http.Handler {
	sub, err := fs.Sub(webFS, "webdist")
	if err != nil {
		panic(err)
	}
	files := http.FileServerFS(sub)
	index, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		panic("webdist/index.html missing — run `npm run build` in web/ and copy dist")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		for _, apiPrefix := range []string{"v1/", "agent/", "gateway/"} {
			if strings.HasPrefix(p, apiPrefix) {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if p != "" && p != "index.html" {
			if st, err := fs.Stat(sub, p); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					// Vite content-hashed filenames: immutable per binary.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "public, max-age=3600")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		_, _ = w.Write(index)
	})
}
