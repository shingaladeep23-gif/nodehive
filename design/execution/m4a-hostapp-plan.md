# M4A — NodeHive Host Compatibility desktop app (`nodehive-hostapp`)

## Goal (founder directive, 2026-07-04)

A **desktop Windows app** that a prospective GPU host downloads and runs. It must:
1. Run on **any** machine regardless of configuration (no install, no runtime deps).
2. **Auto-detect the hardware** (GPUs, iGPU, CPU virtualization).
3. **Auto-detect the dependencies** — Hyper-V capable/enabled, virtualization firmware,
   IOMMU/DDA — and report *ready or not* with exactly how to fix each gap.

This is the GUI on top of the already-built `gpudetect` engine (`Collect` + `Evaluate`) and
the `nodehive-hostcheck` CLI. Nothing in the control plane / wire protocol changes.

## Architecture decision — why a pure-Go local web app

| Option | Runs on any Windows? | Build cost | Verdict |
|---|---|---|---|
| Fyne (native) | runtime OK, but OpenGL can fail on RDP/VM/old drivers | needs cgo + MinGW + OpenGL | rejected |
| Wails / webview | **only** if WebView2 present (Win11 yes, Win10 not guaranteed) | needs WebView2 SDK/runtime | rejected |
| **Pure-Go local web app** | **yes** — uses whatever browser exists | plain `go build`, no cgo | **chosen** |

The binary embeds an SPA (`//go:embed`), starts `http://127.0.0.1:<free-port>`, opens it in an
**app-mode window** (`msedge --app=` / `chrome --app=`, present on ~every Windows box) and
**falls back to the default browser** if neither is found. It matches the repo's pure-Go/no-cgo
ethos and builds cleanly here with `go build`.

## Deliverables

1. `agent/cmd/nodehive-hostapp/main.go`
   - Modes: default = serve UI + open window; `--json` = run check, print JSON, exit (headless,
     testable, scriptable); `--no-open` = serve without opening (for curl/dev); `--port N`.
   - `GET /api/check` → runs `gpudetect.Collect(ctx)` + `Evaluate`, returns a shaped JSON
     view-model (verdict, host facts, adapters, blockers with human fix labels, notes,
     elevation hint). `gpudetect` stays pure/untouched.
   - Cross-platform build: on non-Windows, `Collect` returns its stub error and the endpoint
     reports it cleanly, so `go build ./...` keeps working everywhere.
   - `openWindow` uses `runtime.GOOS` (no build tags): Windows → try Edge/Chrome `--app`, else
     `cmd /c start`; else browser fallback.
   - Elevation: if the Hyper-V feature probe failed for lack of admin, surface a
     "re-run as administrator for a definitive Hyper-V/IOMMU read" note rather than a false negative.
2. `agent/cmd/nodehive-hostapp/ui/index.html` — single self-contained page (inline CSS/JS, no CDN):
   header, a big **READY / NEEDS SETUP / REJECT** verdict banner (green/amber/red), host-facts
   grid, per-GPU cards, a blocker list each with its fix and a plain-English "what to do", a notes
   section, and **Copy report** / **Save report** buttons. Auto-fetches `/api/check` on load with a
   spinner; re-run button.
3. `Makefile` target `hostapp` → `GOOS=windows go build -o bin/nodehive-hostapp.exe ./agent/cmd/nodehive-hostapp`.
4. Validation + memory update.

## Self-review of the first cut → revisions applied
- *First cut:* Fyne for a "real" native window. **Revised:** rejected — cgo/OpenGL breaks the
  "runs on any device" guarantee and the no-cgo repo rule. Web-UI instead.
- *First cut:* only `--app` window. **Revised:** `--app` can silently open a tab under Edge
  Startup-Boost/shared-profile; added a dedicated `--user-data-dir` temp profile **and** a
  default-browser fallback so a window always appears.
- *First cut:* GUI only. **Revised:** added headless `--json` so the app is unit/CI-testable and
  I can validate it on this very machine without driving a browser.
- *First cut:* assume elevation. **Revised:** unelevated Hyper-V probe fails silently today;
  added an explicit elevation note so we never show a false "not capable".
- *First cut:* marshal `gpudetect` structs raw. **Revised:** a thin view-model in `main.go` gives
  stable JSON + human fix labels, keeping `gpudetect` pure.

## Verification
- `gofmt -l` + `go vet` clean on the new package.
- `go build ./...` (default) **and** `GOOS=windows go build ./...` succeed.
- Build `nodehive-hostapp.exe`, run `--json` on this real Windows box → expect **REJECT**
  (Win 11 Home → `edition_no_hyperv`; GeForce GTX 1050 → `no_dda_capable_gpu`; Vega 8 iGPU note).
- Run without `--json`, confirm the window opens and renders the verdict; `curl /api/check` returns
  the same JSON.
- `go test ./agent/...` → no regression.

## Robustness / "do no harm on any PC" hardening (r3, 2026-07-04)

Founder directive: the app must not cause problems on any machine. Web-researched fixes:

1. **No orphaned process** — heartbeat lifecycle. Page pings `/api/ping` every 2s and
   `navigator.sendBeacon('/api/quit')` on `pagehide`/hide. Server self-shuts-down 6s after the
   last ping, and after a 90s startup grace if the browser never connects. (beforeunload alone is
   unreliable; heartbeat is the robust pattern.)
2. **DNS-rebinding / localhost-scan defense** — localhost is not a security boundary. Middleware:
   Host header must be 127.0.0.1/localhost/[::1]; all `/api/*` require a random per-session token
   (header `X-NH-Token`, or `?t=` for sendBeacon); strict CSP with a per-load script **nonce**;
   no CORS headers. Defeats a malicious website reading the host's hardware inventory.
3. **No console-window flash** — build `-H windowsgui`; `--json` uses redirect-safe
   `AttachConsole(ATTACH_PARENT_PROCESS)` (fixconsole pattern) so diagnostics still print/pipe.
4. **Never demands admin** — embed RT_MANIFEST (asInvoker, DPI per-monitor-v2, supportedOS GUIDs
   Win7–11, longPathAware) via the pure-Go `.syso` generator. Also avoids the installer heuristic.
5. **Minimal footprint** — one read-only PowerShell spawn (was ~6) + nvidia-smi; per-call timeout;
   writes nothing to disk/registry (report save is a user-initiated browser download).
6. **Honest distribution** — README: read-only, no install, loopback-only (no firewall prompt),
   auto-exits, unsigned → SmartScreen "More info → Run anyway" + SHA256; Win11 Smart App Control may
   hard-block unsigned. The ONLY real SmartScreen fix is code-signing (a cert purchase) — flagged as
   a founder/business decision, out of scope for this package.

## Out of scope (later)
Hyper-V VM lifecycle (hvshim), WireGuardNT, Windows NAT, the service shell, the self-serve
enrollment endpoints, code-signing/installer packaging. This package is detection + the app shell only.
