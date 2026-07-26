# NodeHive Host — tests

Everything here runs against a **real** control plane (the `nodehive-api` monolith
built from this repo + a `postgres:16` container) and the **real** built Electron
app driving the **real** Go engine. Nothing is mocked.

## Prerequisites

- Docker (for postgres:16) — the harness starts/reuses a `nodehive-e2e-pg` container.
- Go on PATH (builds `nodehive-api` + the agent/hostcheck engine binaries).
- The Electron binary (installed with `npm install`; if it was skipped, run
  `node node_modules/electron/install.js`).
- k6 on PATH for the load test.

## End-to-end (Playwright + Electron)  →  `npm run test:e2e`

Rebuilds the app, then `playwright test`. `tests/e2e/global-setup.ts` boots the
orchestrator (postgres + `nodehive-api`, auth rate limit lifted, mail captured to
a temp file) and tears it down after.

What the specs prove, all through the real UI + IPC + backend:

| Spec | Proves |
| --- | --- |
| boots to onboarding + real compat check | the bundled Go `hostcheck` runs and its verdict + real GPU are shown |
| device-auth sign-in is real | app `device/start` → shows `user_code` → CP approval → app polls `device/token`, mints a real `nh_live_` key → signed in |
| earnings from the real control plane | earnings panel reflects `GET /v1/hosts/{id}/earnings` |
| enroll creates a REAL host | `POST /v1/hosts` mints an enrollment token, app writes `agent.yaml`, the host appears |
| thermal settings persist | `setThermal` writes `settings.json`; survives an app restart |
| out-of-band host appears | a host created via API shows up on the app's periodic refresh |

Two **test-only** env hooks (main process) inject what a CI box can't provide —
they change no button and no product logic:
`NODEHIVE_LOAD_DIST=1` (load the built renderer instead of the Vite dev server)
and `NODEHIVE_E2E_READY=1` (treat the compat verdict as READY so the dashboard
renders on a box without Hyper-V; the real check still runs and is shown).

Debug a spec with `E2E_DEBUG=1 npx playwright test -g "<name>"` to stream the
app's main-process + renderer console.

## Load (k6)  →  `npm run test:load`

`tests/load/run.mjs` boots the same orchestrator, mints a real API key + host via
the real device-auth flow, then runs `tests/load/api-load.js` against the two hot
paths the app uses:

- **onboarding** (unauthenticated): `POST /v1/auth/device/start` + `device/token` poll.
- **refresh** (authenticated): `GET /v1/hosts` + `GET /v1/hosts/{id}/earnings`.

Thresholds enforce `http_req_failed < 1%`, `checks > 99%`, and per-endpoint p95
latency budgets. Last local run: 100% checks over 3.1k requests, 0% errors,
p95 ≈ 9ms overall.

## Cleanup

The postgres container is left running for fast re-runs. Remove it with:

```
docker rm -f nodehive-e2e-pg
```
