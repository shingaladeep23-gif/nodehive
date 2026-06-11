# Frontend Team — Code Plan (T19–T21, /dashboard)

Status: execution plan against the FROZEN architecture. Sources: UNIFIED_DESIGN §2.8 (dashboard), §2.1 (customer/admin API tables — the contract we consume), deliverables/dashboard.md (screen-by-screen field specs, adopted verbatim), IMPLEMENTATION_PLAN T19–T21 + §3/§4, PM_DECISIONS R-02/R-03/R-05/R-06/R-25/R-26/R-27/R-28/R-29. No design decisions are made here; ambiguities are filed under Questions.

Posture (locked): server-rendered HTML + minimal JS (copy buttons, polling), one CSS framework, no SPA. Served by the monolith on the single origin `api.nodehive.io` (R-29) with CSP header + template auto-escaping (§2.1, T13). We therefore build `/dashboard` as a Go package (templates + handlers + static assets) that `nodehive-api` mounts — see Q1/Q2 for the two seams needing a one-line CTO ruling.

## 1. File tree (/dashboard — Frontend-owned per ownership map)

```
/dashboard
  dashboard.go          // package entry: New(Config, APIDoer) http.Handler; route table; auth-redirect middleware
  config.go             // Config struct: feature flags (reboot, fingerprints), base URL, assets FS
  copy.go               // EVERY customer-visible string as a named constant w/ registry markers (R-26, T18 grep target)
  apiclient/client.go   // typed in-process client over the /v1 + /v1/admin JSON surface; cookie passthrough
  apiclient/types.go    // response structs mirroring §2.1 payloads verbatim; error-envelope decoder
  handlers/auth.go      // S1: /signup /signin /verify /logout pages
  handlers/instances.go // S2 list, S3 detail (flagged fingerprint block + Force-reboot)
  handlers/create.go    // S4 create form (one R-05/R-06 card, disclosure gate)
  handlers/keys.go      // S5 SSH keys (cap-5 error copy)
  handlers/token.go     // S6 API token (no prefix display, R-27)
  handlers/admin.go     // H1 hosts list, H2 host detail, onboarding wizard (is_admin-gated)
  templates/layout.tmpl                 // shell, nav, CSP-safe (zero inline script/style)
  templates/partials/*.tmpl             // state_badge, stepper, typed_confirm, banner, table, empty_state, mono_block, copy_button, skeleton
  templates/{signup,signin,verify,instances,instance_detail,create,keys,token}.tmpl
  templates/admin/{hosts,host_detail,wizard}.tmpl
  static/css/app.css    // vendored classless framework + overrides (self-hosted — CSP 'self'; Q3)
  static/js/app.js      // copy buttons, typed-confirm enablement, disclosure gate, private-key paste reject
  static/js/poller.js   // 5 s transitional / 60 s RUNNING / ×2 backoff to 60 s; swaps state regions from /v1 JSON
  testdata/*.json       // fixture payloads per §2.1 response shapes (incl. every error code we key copy on)
  acceptance/run.md + acceptance/script/  // T21 dashboard acceptance script (dashboard.md tests C1–C8, H1–H4), QA-reviewed
  ci-snippet.yml        // job snippet PR'd to Infrastructure (templates compile, unit tests, copy-grep local run)
```

## 2. Module specs

**`dashboard` (root) — implements §2.8 serving posture + R-29.**
- `func New(cfg Config, api APIDoer) http.Handler` — the only export the monolith needs; mounts `/signup /signin /verify /instances /instances/new /instances/{id} /keys /api-token /admin/hosts /assets/*`.
- `type Config struct { FlagReboot, FlagFingerprints bool; ... }` — T19 ships both flags default-off; T21 flips defaults (G1/G2 unflagging).
- `type APIDoer interface { Do(*http.Request) (*http.Response, error) }` — in-process round-tripper supplied by `nodehive-api`; the dashboard is a pure API client (every rendered field traces to a §2.1 endpoint, per dashboard.md charter). Pending Q2.
- Invariants: no inline `<script>`/`<style>` anywhere (CSP `script-src 'self'`); all dynamic values pass through `html/template` auto-escaping (customer `name` is rendered — R-37, §2.1); 401 from any API call → redirect `/signin`, never an error-banner loop (dashboard.md C8).

**`apiclient` — implements §2.1 customer + admin tables.**
- `ListInstances(ctx) ([]InstanceSummary, error)` — `InstanceSummary{ID, Name, State, InstanceType, SSHPort, HostReachable, CreatedAt}` exactly per §2.1 G3 row (line 123).
- `GetInstance(ctx, id) (InstanceDetail, error)` — detail fields per §2.1 line 124 incl. `SSHCommand`, `HostKeyFingerprints []string` (R-28), `ErrorMessage`, `ImageVersion`.
- `CreateInstance(ctx, CreateReq{SSHKeyID, InstanceType, Name})` — `instance_type` sent ALWAYS (R-03); `DeleteInstance` (202; 409 `already_destroyed` treated as success per dashboard.md S3); `RebootInstance` (R-02; surfaces 409 `command_in_flight`).
- `ListInstanceTypes() ([]InstanceType{ID, GPUModel, VCPUs, RAMMB, DiskGB, PriceUSDHour, AvailableCount})` — the single canonical availability source (R-03); the create form renders one card per row (works unchanged when a second class ships).
- SSH keys / API keys CRUD per §2.1 lines 118–121; signup/login/logout/verify per lines 115–117.
- Admin: `ListAdminHosts() ([]AdminHost)` with G4 fields per §2.1 line 135 (`GPUs[]{Model, PCIAddress, Status}`, `ActiveInstances`, `WGHandshakeAgeS`, `DiskFreeGB`, `DiskTotalGB`, `PreflightErrors`, `Drift`, `ImagesOK`, `AgentVersion`, `AgentSHA256`, `HostReachable`); `CreateHost` (→ `{HostID, EnrollmentToken}` shown once), `PatchHostStatus` (409 `invalid_transition` / `has_active_instances`), `RevokeToken` (R-18).
- `type APIError struct { Code, Message string }` decoded from the §2.1 error envelope. Invariant: copy is switched on `Code`, `Message` rendered as fallback; unknown codes render the generic banner. H2 detail is filtered client-side from the list response — no per-host endpoint exists and none is requested (dashboard.md H2).

**`copy.go` — implements R-25/R-26/R-27 mechanically.**
- All strings as constants with the Docs-Lead registry source-comment markers, so the T18 forbidden-words grep covers dashboard strings day one. Invariants enforced by a local unit test mirroring the CI grep: the word "automatically" never appears near credit copy ("credited on your weekly statement" — R-25); "uptime" never appears (created-at age only — R-27); enrollment copy says `nh_enroll_` / "valid 72 h" / "50 Mbps+" (R-26); allowlist marker on locked negations ("NOT backed up").

**`handlers/*` — implement dashboard.md S1–S6/H1–H2 field tables verbatim (§2.8).**
- Per-screen error-code→copy tables exactly as written in dashboard.md (e.g., `403 quota_exceeded`, `409 no_capacity` retry copy, `422 invalid_public_key` inline, `429` rate-limit copy). FAILED detail renders red banner with `error_message` + not-billed copy. Reboot success = inline banner, never toast (R-27).
- S4 invariants: disclosure checkbox blocks submit client-side AND the handler rejects POST without it (security checklist #18); `available_count == 0` → disabled card + SOLD-OUT mailto; empty key list disables Create.
- Admin invariants: every `/admin/*` route checks `is_admin` (server-side, via API response/401 — gating is Backend's; we never render admin chrome to non-admins); retire-blocked 409 renders the runbook copy + R-21 gateway-peer-removal reminder; FAULTY GPU rows render quarantine copy.

**`static/js` — implements §2.8 polling + display rules.**
- Poller contract: state ∈ {REQUESTED, SCHEDULED, PROVISIONING, DELETING} → 5 s; RUNNING → 60 s (picks up `host_reachable` flips inside the ≤120 s budget, R-27); terminal → stop; errors → ×2 backoff capped 60 s. Reads JSON from the same /v1 endpoints the page rendered from; updates badge/stepper/banner regions only.
- Client validators mirror server rules, never replace them: name `[a-z0-9-]{0,63}`, single-line public key (H8 shape), `PRIVATE KEY` substring reject before any request.

## 3. Interfaces

**Exposed:**
- `dashboard.New(cfg, api) http.Handler` — the one Go symbol Backend imports to mount the dashboard on `api.nodehive.io` (R-29, T13). Cross-directory mount line lives in `/controlplane`; we are listed reviewer.
- `/dashboard/copy.go` marker format — consumed by Landing Page's T18 CI grep (R-26).
- `acceptance/` script — consumed by the M1 exit demo and QA's T15 environment.
- `ci-snippet.yml` — PR'd to Infrastructure (CI YAML ownership rule).

**Consumed:**
- Customer /v1 surface per UNIFIED_DESIGN §2.1 (lines 111–128): auth, api-keys, ssh-keys, instances (+reboot R-02), instance-types (R-03). Frozen via contracts/wire-v1 extract at S1.0.
- Admin /v1/admin surface per §2.1 (lines 130–137): hosts CRUD, PATCH status, revoke-token.
- Error envelope `{"error":{"code","message"}}`, UUIDv7 IDs, UTC ISO-8601 — §2.1 conventions, no local variants.
- mockhived (QA, T14): drives every instance state + failure verb (`fail-create-once`, `report-drift`) and fake fingerprints for screen/state coverage without hardware.
- We touch no DB tables, no agent wire, no files on disk beyond our own assets.

## 4. Test plan

| Test | Type | Proves | Maps to |
|---|---|---|---|
| template_render_snapshots | unit | every screen renders from §2.1-shaped fixtures (incl. null `ssh_command` → stepper, FAILED banner) | T19 exit "screens render" |
| state_badge_matrix | unit | state × host_reachable → badge per UX mapping; UNREACHABLE only when RUNNING+false | dashboard.md C3 |
| error_code_copy_switch | unit | each documented error code renders its exact screen copy; unknown → generic | dashboard.md S1–S6 error rows |
| copy_constants_grep | unit | no "automatically"/"uptime"/3090 price; allowlisted negations pass | T19 exit, T18 CI, R-25/R-26/R-27 |
| flags_off_hide_blocks | unit | reboot button + fingerprint block absent when flags off | T19 "behind flags" |
| client_validators | unit | name regex, private-key paste reject, single-line pubkey | dashboard.md C6, H8 |
| poller_cadence | unit (fake timers) | 5 s/60 s/backoff/stop transitions | §2.8 polling rule |
| screens_vs_local_monolith | integration | all six customer screens against T08/T09 endpoints; create→detail redirect | T19 exit test |
| wizard_token_roundtrip | integration | wizard renders a real enrollment token once; waiting-for-register state flips on mockhived register | T20 exit test |
| admin_health_panel | integration | G4 fields render from mockhived heartbeat (drift, preflight, images_ok, sha) | T20 exit test |
| acceptance_C1–C8 | e2e | dashboard.md customer tests 1–8 vs monolith+mockhived (incl. reboot 409 copy, delete typed-confirm, session-expiry redirect) | T21 exit, M1 demo, S1.9 demo |
| acceptance_H1–H4 | e2e | DRAINING skip, RETIRED 409 copy, OFFLINE ≤60 s render, FAULTY flip | T21 exit |
| unreachable_flip_budget | e2e (measured) | badge flips ≤120 s after `host_reachable:false` | R-27, T21 exit |
| unflag_live_pass | e2e | reboot + fingerprints unflagged vs live API; fingerprints rendered from stored CREATE detail | T21 exit, R-28 launch row |

## 5. Task board

**T19 — Customer dashboard screens. Owner: Frontend. Sprint-1: YES (Lane B starts right after T05/S1.0; integration AC lands as S1.3–S1.6 endpoints appear).**
AC: (1) S1–S6 render against the local monolith; (2) fingerprint block + Force-reboot compiled in but flag-off; (3) created-at age shown, "uptime" absent; (4) disclosure checkbox blocks submit; (5) cap-5 / duplicate-key / invalid-key copy renders from real 422/409s; (6) token page shows no prefix; (7) T18 grep green over copy.go; (8) unit suite green in CI.
Deps: T05 (frozen spec — hard); T06 (repo/CI); T08/T09 (live-render AC only); T14 (state coverage).

**T20 — Founder admin screens. Owner: Frontend. Sprint-1: PARTIAL (templates + fixtures yes; round-trip AC needs the T13 admin slice landing S1.5).**
AC: (1) /admin/hosts is_admin-gated; (2) wizard prints `nh_enroll_` token once with "valid 72 h" + "50 Mbps+" copy; (3) G4 health panel renders mockhived heartbeat data; (4) DRAINING toggle PATCHes and re-renders; (5) retire flow renders 409 copy + R-21 gateway reminder; (6) revoke-token action wired (R-18).
Deps: T13 (hard for ACs 2–6), T19 (shared components), T14.

**T21 — Integration pass + unflag. Owner: Frontend. Sprint-1: NO (M1 exit).**
AC: (1) reboot + fingerprints unflagged vs live API; (2) polling 5 s/60 s verified; (3) UNREACHABLE flip measured ≤120 s; (4) reboot result inline banner; (5) "credited on your weekly statement" live; (6) acceptance script C1–C8 + H1–H4 green vs monolith+mockhived.
Deps: T09, T12, T19 (hard, per plan); T13/T14/T15 environment. No audit splits apply to T19–T21 (audit corrections touch T29/R1/runbooks only).

## 6. Parallel-safety

**Zero-coordination now (frozen-spec only):** templates + partials, copy.go, static CSS/JS, apiclient types + envelope decoder from §2.1, all unit tests on fixtures, acceptance-script skeleton, ci-snippet draft.
**Waits on Backend:** live-render ACs (T08/T09), admin round-trip (T13), unflagging (T21 — needs R-02 reboot + R-28 fingerprint storage live), the `New()` mount line + CSP header values (T13), in-process APIDoer wiring (Q2).
**Waits on QA:** mockhived (T14) for state/failure coverage; TE-0 (T15) for the shared e2e environment.
**Waits on Infrastructure:** T06 repo/CI + module layout (Q6); CI snippet merge.
**Waits on Landing Page:** T18 grep wiring over copy.go (we conform to their marker format).

## 7. Blockers

- None hard for starting T19 day 1 post-S1.0. Soft: T20 ACs 2–6 blocked until the T13 admin slice deploys locally (S1.5); T21 blocked on T09+T12 by plan. B1/B5 do not gate us (pricing renders from `GET /v1/instance-types`; screens are immune to copy sign-off).

## 8. Questions (for CTO ruling — we will not invent design)

1. **Handler ownership seam:** confirm `/dashboard` ships as a Go package exposing `New(cfg, api) http.Handler` that `/controlplane` mounts with one reviewed line — vs Backend writing page handlers against our templates. §2.8 "server-rendered" + T13 "template auto-escaping" imply monolith-side rendering; directory ownership needs the one-line ruling.
2. **Server-render data path:** dashboard handlers consume the /v1 JSON surface via an in-process round-tripper with cookie passthrough (pure API client — preserves dashboard.md's field-traceability charter), not direct DB/service calls. Confirm with Backend.
3. **CSS framework:** the design locks "one CSS framework" without naming it. We propose a vendored classless framework (Pico.css, self-hosted, CSP-'self'-compatible). Ratify or name another.
4. **Verify-email link target:** does the SES email link hit `GET /v1/auth/verify-email?token=` directly, or a dashboard `/verify?token=` page that calls it? T19 lists a "verify" screen; Backend T08 owns the email template — the URL must be agreed before T08 ships.
5. **Flag + CSP mechanics:** flags as monolith env config (`NH_DASH_FLAG_REBOOT/_FINGERPRINTS`) read into `dashboard.Config` at boot; CSP directive values (T13, Backend-owned) confirmed as `script-src 'self'` so our zero-inline-JS posture is sufficient.
6. **Go module layout:** single repo module vs per-directory modules — T06/Infrastructure call; needed before our first PR.
7. **S1.9 demo driver:** is the Sprint-1 demo (signup→…→DESTROYED) driven through the dashboard or curl? Decides whether T19's live-render AC is a hard Sprint-1 gate or parallel-safe stretch.
