# NodeHive web — frontend workspace

npm workspace holding all three UI surfaces. **Node is a build-time-only
dependency**: every app compiles to static files that are either committed
into the deploy path or embedded in a Go binary via `go:embed`, so `go build`
and production deploys never need this directory.

| App | Output goes to | Served by |
|---|---|---|
| `apps/landing` | `site/` (committed) | Cloudflare Pages |
| `apps/dashboard` | `controlplane/internal/server/webdist/` (committed) | `nodehive-api` (same origin as `/v1`) |
| `apps/hostapp` | `agent/cmd/nodehive-hostapp/ui/dist/` (committed) | `nodehive-hostapp.exe` on 127.0.0.1 |

`packages/ui` is the shared design system: dark-first tokens (`theme.css`),
self-hosted Inter + JetBrains Mono, and the React component set (Button, Card,
StatePill, CodeBlock, TypedConfirmModal, Table, …).

## Workflow

```sh
cd web
npm install
npm run build            # builds every app

# then sync the outputs:
cp -r apps/landing/dist/*   ../site/
cp -r apps/dashboard/dist/* ../controlplane/internal/server/webdist/
cp -r apps/hostapp/dist/*   ../agent/cmd/nodehive-hostapp/ui/dist/
```

Dev servers (`npm run dev:dashboard` proxies `/v1` to a local `nodehive-api`
on :8080; `dev:hostapp` proxies `/api` to a `nodehive-hostapp --no-open
--port 8793`).

## Constraints (do not regress)

- **CSP `script-src 'self'`** on every surface — no inline `<script>`; Vite is
  configured with `modulePreload.polyfill: false`.
- **Locked copy**: landing pages carry PM-ratified wording verbatim, with the
  `copy-ok:*` / `gated:*` HTML comments preserved through the build.
  `site/tools/check-links.sh` + `check-gates.sh` still gate deploys.
- **R-25/R-27**: no "automatically", no "uptime" in dashboard copy — enforced
  by `qa/e2e/dashboard_test.go` (bundle must-says + source banned-word scan).
- **Hostapp contract**: the Go server injects the per-session token into the
  shell's `<meta name="nh-token">`; `/api/check|ping|quit` and the heartbeat
  lifecycle are unchanged.
