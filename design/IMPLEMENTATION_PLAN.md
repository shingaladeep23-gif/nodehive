# NodeHive — IMPLEMENTATION PLAN (V1)

Author: Staff Engineer. Date: 2026-06-10. Status: BINDING execution plan.

Sources of truth, in precedence order: UNIFIED_DESIGN.md (binding build reference) →
PM_DECISIONS.md (R-01..R-39 + execution order §3) → PROJECT_STATE.md (locks) → individual
deliverables (rationale/detail only). This plan converts the approved design into ordered,
testable work. It contains NO application code and adds NO design decisions — where a task
names a behavior, the cited spec section defines it.

External founder blockers (tracked, not tasks — they gate the tasks that cite them):
B1 pricing sign-off ($0.60/hr, 65% split — only candidate numbers, R-04) · B2 first curated
GPU host (THE launch critical path; recruiting starts day 1) · B3 FX705DD live-Linux
IOMMU/ACS verification · B4 founder accounts (Hetzner, Cloudflare/R2, SES prod access,
UptimeRobot paid, healthchecks.io, GitHub org w/ 2FA, smart plugs) · B5 ToS/AUP legal text ·
B6 founder offline keystore (age keypair, WG key custody) · B7 founder-as-pager acceptance ·
B8 drill calendar commitments.

---

## 1. Milestones

### M0 — Spec freeze (PM Phase 0; days 1–3; blocks ALL build)
**Goal.** Every PM ruling amendment applied to the named deliverables; the wire protocol is
verbatim-identical between control-plane.md and host-agent.md; PROJECT_STATE carries the
D5-V1 / D7-V1 ruling lines. Nothing is coded before this lands.
**Definition of done.** Tasks T01–T05 complete; cross-reference sweep (R-22) signed off with
zero remaining wire-field disagreements; frozen agent field tables published as the mockhived
conformance contract; Appendix A of UNIFIED_DESIGN traceable into every amended doc.
**Demo.** Side-by-side diff walk: every heartbeat/register/command field identical in both
core docs; PROJECT_STATE shows the two new ruling lines; a grep for withdrawn artifacts
(`/v1/capacity`, `/v1/classes`, `hostname` in CREATE_VM, `rules.nft`, `$0.35`) returns zero
hits across design/.

### M1 — Control plane proves RUNNING with zero hardware (PM Phase 1; weeks 1–3)
**Goal.** Track A: the monolith feature-complete (schema, auth, scheduler, merged heartbeat,
reboot, sweepers/alerter, healthz, fingerprints, static serving) with mockhived and TE-0 CI
green on every merge. Track B: landing + docs scaffold built, publish-gated. Track C:
dashboard screens built with reboot/fingerprints behind flags.
**Definition of done.** TE-0 suite green per merge (Tier-A journeys J03/J04/J06/J07/J11p/J12
+ scheduler/state-machine/auth integration tests + alert-path test); mockhived reaches
RUNNING as the per-merge gate (R-36 compensating control); forbidden-words CI grep live with
allowlist; dashboard renders every screen against the local monolith.
**Demo.** On a laptop with no GPU anywhere: sign up on the dashboard, verify email, add an
SSH key, create an instance against mockhived, watch REQUESTED→SCHEDULED→PROVISIONING→RUNNING
with stored fake fingerprints, hit reboot and get the 409 command_in_flight semantics, delete
to DESTROYED. Then flip a mockhived failure mode (`fail-create-once`) and show the retry path.

### M2 — Host side + production ops exist (PM Phase 2; weeks 2–5, overlaps M1)
**Goal.** nodehived agent + installer complete per the amended host-agent spec (two-table
nft R-20, R1 cap R-16, autostart R-34, journal promises R-35, sha verify R-37); gateway and
control-plane/staging VPSes provisioned with DNS, TLS, backups, and monitoring incl. R-36
fixes; golden image non-GPU build steps done (GPU release gate waits on B3 or first host).
**Definition of done.** Agent passes its unit/pipeline tests and enrolls against staging
(lands DRAINING per R-12); staging auto-deploys on merge with smoke suite; prod deploy path
is a protected workflow_dispatch with forced-command SSH key; hourly encrypted backups flow
to R2 and one scratch restore has been executed; UptimeRobot/healthchecks/SES alerts fire in
a forced test; golden image published to R2 with `images` row TESTING.
**Demo.** Merge a PR → staging redeploys itself and the smoke suite passes; run the installer
on a throwaway Linux box → sha256-verified agent enrolls, host appears DRAINING in
/admin/hosts with live heartbeat-health fields; pull the backup from R2 and restore it on a
scratch Postgres following the runbook order.

### M3 — First SSH-able instance: TE-1 end-to-end on the dev laptop (PM Phase 3; weeks 4–6)
**Goal.** Full stack — real agent, libvirt, real gateway VPS, off-box control plane (R-33) —
on the FX705DD under live Linux with the sanctioned `gpu.dev0` shape. Plus the R-32
resilience set, security hardening verification, and laptop-runnable chaos rows CP-2/3/6/7/8.
**Definition of done.** T35–T39 pass: CREATE→SSH→hard-reboot→DELETE within scaled R-33
budgets through `gw.nodehive.io`; neighbor-survives-churn green; R1 stale-DB test shows zero
deletions + `mass-orphan-blocked`; alert path emits real founder email; H4/H5/H6 isolation
probes and two-table nft audit pass; CP-2/3/6/7/8 chaos rows recorded in the ops journal.
**Demo.** From a clean machine: signup → create → `ssh ubuntu@gw.nodehive.io -p <port>` lands
on a VM running on the laptop, fingerprint matching the dashboard. Then `pkill -9 nodehived`
mid-create and power-cycle the laptop: domains autostart, the nft table rebuilds from
`expected_instances`, SSH returns ≤ 5 min, drift settles empty.

### M4 — First curated host through the Go-Live Gate → launch (PM Phases 4–5; calendar-blocked on B2)
**Goal.** Host #1: curation call → installer → register lands DRAINING → gateway peer +
smoke test → Host Go-Live Gate (R-31: Gate-2 journeys + 24 h burn-in + chaos subset incl.
smart-plug power loss) → founder PATCHes ONLINE → Tier B journeys. Then the launch gate:
full chaos suite once, witnessed security checklist, pricing sign-off → publish, quickstart
walked against a real instance, first paying customer.
**Definition of done.** The V1 acceptance gate in §5 of this plan — in full.
**Demo.** A paying customer (not the founder) SSHes into an `rtx4090.1x` instance and runs
`nvidia-smi`; the dashboard shows the honest state, fingerprints, and the disclosure they
accepted; the founder's phone pages if `/healthz` dies.

---

## 2. Task list

45 tasks. Components: `control-plane` (monolith + CP infra/ops it owns) · `agent` (nodehived,
installer, VM/image stack) · `gateway` (gateway VPS + WG/DNAT path) · `web` (dashboard +
marketing site) · `docs` (spec amendments, docs site, copy registry) · `qa` (mockhived, test
tiers, gates, chaos). Every task lists an exit test — a task without a passing exit test is
not done. Dependencies are task numbers; external blockers cited as B1–B8.

### M0 — Spec freeze (T01–T05)

| # | Comp | Task | Exit test | Deps |
|---|---|---|---|---|
| T01 | docs | Amend **control-plane.md** per rulings: R-02 reboot (endpoint, CHECK, 409/DELETE-waits), R-08 merged heartbeat + mandatory `expected_instances[]`, R-09 field drops, R-10 images-table repoint, R-11 port cursor + `port_block_start <= 59000` CHECK, R-12 register→DRAINING, R-13 admin pin, R-14 CREATE max_attempts=3, R-15 disk clause, R-16 R2/R3, R-17 host_reachable, R-18 revoke endpoint, R-19 key cap, R-25 credit SQL in ops runbook, R-28 fingerprints, R-29 static serving, R-37 agent_sha256 | Doc diff maps 1:1 to UNIFIED_DESIGN §2.1/§4/§6; no withdrawn endpoint remains | — |
| T02 | docs | Amend **host-agent.md**: R-09 hostname-derivation contract text, R-16 R1 mass-orphan cap, R-18 401-halt pairing, R-20 delete `rules.nft` (reconcile = persistence; audit asserts `nodehive_base`, F-HA-2), R-21 installer wg0 input drop, R-22 fix stale vm-infra citations, R-23 domifaddr reject, R-34 `virsh autostart`, R-35 journal/imagesync promises, R-37 installer sha verify | Field tables match UNIFIED_DESIGN §2.1 agent API verbatim | — |
| T03 | docs | Amend **networking.md / vm-infra.md / security.md / storage.md**: R-20 two-table ownership + H4/H5/H6 as binding invariants, R-21 gateway `iif` hardening + RETIRE peer removal, R-22 conflict-register rewrite, R-23 nwfilter clean-traffic, R-24 sshd keepalive + enospc + disk formula, R-26 token TTL/prefix + 50 Mbps corrections, R-36/R-37 threat rows, R-38 secrets custody ratification, R-10 rider, R-15 measurement note | Each ruling's "Amend:" line in PM_DECISIONS §1 checked off for these four docs | — |
| T04 | docs | Amend **product-manager / ux-designer / landing-page / dashboard / docs-lead / qa-lead / integration-testing / failure-injection**: R-03..R-07 (one class, gpu.c1 shape, rtx4090.1x naming, $0.35 purge), R-25..R-28 copy + dashboard substitutions, R-31..R-33 gate/fixture merge + test additions + budgets, R-39 docs scope; **Coordinator adds D5-V1 and D7-V1 ruling lines to PROJECT_STATE.md** | PROJECT_STATE shows both ruling lines; every "Amend:" owner row in PM_DECISIONS §1 checked off | — |
| T05 | qa | **Phase-0 exit: cross-reference sweep** (R-22 mandate) of the five core docs (control-plane, host-agent, networking, vm-infra, security) until control-plane.md and host-agent.md agree **verbatim on every wire field**; freeze the agent field tables as the mockhived conformance contract; record sign-off | Zero wire-field diffs in the sweep report; grep for withdrawn artifacts across design/ returns nothing | T01–T04 |

### M1 — Control plane + frontends, zero hardware (T06–T21)

| # | Comp | Task | Exit test | Deps |
|---|---|---|---|---|
| T06 | control-plane | Monorepo scaffold (`/controlplane /agent /dashboard /migrations /ops`) on the GitHub org with 2FA + branch protection; base CI: fmt/vet/unit, secret-pattern grep, migrations-on-scratch-Postgres job (CI containers allowed, R-36) | First PR runs all checks and is blocked on red | T05, B4 |
| T07 | control-plane | Schema migrations (numbered, additive-only): all §6 tables — accounts, email_verifications, sessions, api_keys, ssh_keys, instance_types (one `rtx4090.1x` seed row), images (one-CURRENT partial unique), hosts (port-block CHECKs, health columns, agent_sha256), gpus, instances (state CHECK, port partial unique), commands (one-in-flight partial unique, per-type max_attempts), events (append-only grants) | Migrations apply on scratch Postgres in CI; constraint tests prove double-allocation and two-in-flight commands are constraint violations | T06 |
| T08 | control-plane | Auth + account surface: signup (+verification email via SES seam), verify-email, login/logout, argon2id params, hashed sessions w/ password-change invalidation, api-keys (session-only create, shown once), ssh-keys (cap 5 → 422 R-19; H8 regex at API), 10/min/IP rate limit on /v1/auth/*, token redaction in logs, quota=1 default | TE-0 auth cases pass: weak password 422, 6th key 422, key→key escalation blocked, invalid-key corpus rejected (AC-2 API side) | T07 |
| T09 | control-plane | Instance + types API and state machine: POST/GET(list+detail)/DELETE /v1/instances (delete semantics per §3.2 incl. `delete_requested` + DELETE-waits-for-reboot), POST /v1/instances/:id/reboot (RUNNING-only, 409 command_in_flight, R-02), GET /v1/instance-types w/ `available_count` (R-03), error envelope, events emission (`instance.running`/`instance.deleting` billing seams) | Transition-table tests cover every §4.1 row incl. the reboot and delete-during-reboot rows | T08 |
| T10 | control-plane | Agent protocol: POST /agent/register (→**DRAINING** R-12, token burn, wg_pubkey event print R-21), POST /agent/heartbeat — merged contract w/ **mandatory full `expected_instances[]`** (R-08) + health-column upsert + disk_budget auto-correct (R-15), GET /agent/commands long-poll (ACK-on-fetch, attempts+1), POST result (first-result-wins), fingerprint storage on CREATE detail (R-28), agent_sha256 recording (R-37) | Protocol tests against the frozen field tables pass; heartbeat response is never `{}`; duplicate result returns `{recorded:true}` no-op | T09 |
| T11 | control-plane | Scheduler (one goroutine, serialized): eligibility filter (ONLINE + heartbeat <60 s + GPU AVAILABLE + free port + R-15 disk clause), spread-first rank, admin host-pin honoring DRAINING (R-13), per-host port cursor (R-11), image_version stamped from images.CURRENT (R-10), single allocation tx w/ CREATE_VM max_attempts=3 (R-14) | Concurrency test: N parallel creates on one host never double-allocate; pinned create lands on a DRAINING host; cursor skips active ports and wraps | T10 |
| T12 | control-plane | Sweepers + alerter: place-REQUESTED, 10-min no_capacity FAILED, 10-min ACKED requeue, 60-s OFFLINE flip, session/token purges, R2 dead-host exits (30 min PROVISIONING / 24 h DELETING → FAILED + GPU FAULTY, keyed to heartbeat staleness so DRAINING is covered) (R-16); alerter 1-min cycle w/ R3 triggers (tunnel_down >300 s, preflight_errors, any drift, FAILED entry, disk watermarks, OFFLINE >5 min, CP disk >80%) + SES email + **healthchecks dead-man ping every cycle** (R-36) | Clock-skewed fixtures drive every sweeper row; injected drift produces an outbound email artifact (consumed by T15 alert-path test) | T11 |
| T13 | control-plane | Admin API + serving: POST/GET /v1/admin/hosts (G4 fleet fields), PATCH status w/ 409 guards, POST revoke-token (R-18 immediate null), GET /healthz `{status,db}`, dashboard static serving on the single origin api.nodehive.io w/ CSP header + template auto-escaping (R-29/R-37), `host_reachable` derivation = heartbeat fresh AND `wg_handshake_age_s < 300` (R-17) | Revoked agent token 401s on next poll; healthz flips on a stopped DB; host_reachable flips on stale handshake with fresh heartbeats | T10 |
| T14 | qa | **mockhived** (IT-owned, the ONE protocol fixture R-31): speaks the frozen T05 field tables end-to-end (register→DRAINING, heartbeats, long-poll, results, fake fingerprints in CREATE detail); control-file failure vocabulary `fail-create-once`, `fail-create-always`, `ack-then-die`, `duplicate-result`, `slow-create:<s>`, `report-drift:<kind>`; same-PR update rule on protocol change | mockhived drives a local monolith REQUESTED→RUNNING; every vocabulary verb produces its specced effect | T05 |
| T15 | qa | **TE-0 CI suite** (per-merge gate): Tier-A journeys J03/J04/J06/J07/J11-partial/J12 vs mockhived; scheduler/state-machine/auth/command-lifecycle integration tests on real Postgres; **alert-path test** (injected drift → alerter emits email, R-32); mockhived-to-RUNNING as the merge-blocking row (R-36 compensating control) | CI red on any journey/transition regression; merge blocked without RUNNING proof | T11, T12, T13, T14 |
| T16 | web | Landing site built, **publish-gated** (B1/B5): landing + /pricing (R-05 shape card, $0.60 placeholder behind the gate marker) + /hosts (50 Mbps, disk formula, earnings gated) + /terms stub; nav `NodeHive · Pricing · Docs · Hosts · [Sign in]` (status link cut, R-26); hero `nh-<short8>` terminal; trust box + interruption semantics verbatim; hello@nodehive.io only | Builds on Cloudflare Pages preview; zero banned-claims grep hits; no 3090 number anywhere (R-04) | T05 |
| T17 | docs | Docs scaffold (MkDocs+Material, docs.nodehive.io): D1 quickstart, D2 SSH/fingerprints (+ degraded R-28 variant held), D3 lifecycle/states, D4 durability, D5 API reference (**customer /v1 only**, R-39, sourced from amended control-plane tables, "matches spec rev" line), D6 FAQ; D9 host runbook behind unindexed link; D11–D20 internal runbook stubs indexed; **same-PR docs-sync rule** wired into PR template/review checklist | Site builds; D5 endpoints diff clean against T01's tables; D9 unreachable from nav/sitemap | T05 |
| T18 | docs | Copy registry of record (Docs Lead, R-26) + **forbidden-words / banned-claims CI grep with allowlist marker** covering ALL public surfaces — site, dashboard strings, docs (R-39 day-one) | Seeded violation ("automatically credited", "uptime", a 3090 price) fails CI; allowlisted negation ("NOT backed up") passes | T06, T16, T17 |
| T19 | web | Customer dashboard screens (server-rendered, minimal JS): signup/signin/verify, instances list (G3 fields), instance detail (SSH command + copy button, **fingerprint block and Force-reboot behind flags**, `ServerAliveInterval 30` tip, typed-confirm delete), create form (one R-05/R-06 card, live `available_count`, disclosure checkbox blocks submit), SSH keys (cap-5 errors), API token page (no prefix display, R-27) | Screens render against the local monolith; created-at age shown, never "uptime"; "automatically" absent (T18 grep) | T05 |
| T20 | web | Founder admin screens: /admin/hosts (is_admin-gated) — onboarding wizard (`nh_enroll_` copy, "valid 72 h", "50 Mbps+" R-26), G4 heartbeat-health panel (drift, preflight, images_ok, handshake age, disk, agent sha), DRAINING toggle, retire flow w/ R-21 gateway-removal reminder, revoke-token action | Wizard round-trips a real enrollment token; health panel renders mockhived heartbeat data | T13, T19 |
| T21 | web | Dashboard integration pass: unflag reboot + fingerprints against the live API; 5 s transitional / 60 s RUNNING polling; UNREACHABLE badge from `host_reachable` with **≤ 120 s flip budget** (R-27); reboot result as inline banner; "credited on your weekly statement" copy (R-25) | Dashboard acceptance script (ux screen/state tables) passes vs monolith+mockhived; UNREACHABLE flip measured ≤ 120 s | T09, T12, T19 |

### M2 — Host side + ops (T22–T34; overlaps M1 from week 2)

| # | Comp | Task | Exit test | Deps |
|---|---|---|---|---|
| T22 | gateway | Gateway VPS (CX22, static IPv4, gw.nodehive.io): `provision-gateway.sh` scripted verbatim from the networking runbook — WG hub 10.77.0.1/24, static nft per §5.3 (**`iif <pub-if>`** on the 20000–59999 accept, wg0 new-conn drop, MSS clamp, masquerade, R-21), ulogd2 conn logging + 30-day retention timer, gwping dead-man timer, MTU 1380; config repo-mirrored w/ `__FROM_OFFLINE_KEYSTORE__` placeholder (R-38) | Rebuild drill: fresh VPS to working gateway < 30 min from repo; nft counters increment on a test DNAT probe; retention + dead-man timers fire | T05, B4, B6 |
| T23 | control-plane | Control-plane VPS (CX32) + staging VPS: Caddy 443/TLS/HSTS → unix socket, Postgres 16 localhost-only, DNS records (api/gw/images/docs + apex), R2 buckets (`nodehive-images` public via images.nodehive.io, `nodehive-backups` private separate token), systemd units, deploy script with `/opt/nodehive/releases/<sha>` + `current` symlink + <60 s rollback flip | `GET https://api.nodehive.io/healthz` returns 200 from the internet; rollback flip measured < 60 s; staging mirrors prod layout | T06, B4 |
| T24 | control-plane | CI/CD completion: merge → versioned artifacts (`git describe`) + **published sha256** (R-37) → auto-deploy staging → smoke suite; prod = founder `workflow_dispatch` via protected environment w/ required reviewer + **forced-command-restricted deploy SSH key**; staging-nightly full-path check with **silence >3 days alert** (R-36) | Staging redeploys on merge; prod deploy impossible without the protected-environment approval; tampered artifact hash fails install | T15, T23 |
| T25 | control-plane | Backup pipeline: hourly `pg_dump -Fc` → `pg_restore --list` integrity gate → age-encrypt (founder pubkey; private key offline only) → rclone to R2 → healthchecks ping → prune (48 h/30 d/12 mo); write D17 restore runbook with the load-bearing order (restore → do NOT start API → journal-replay → verify live set → start API → watch reconcile) | One full scratch restore executed by the runbook; missed-ping alert fires when the timer is stopped | T07, T23, B6 |
| T26 | control-plane | External monitoring: UptimeRobot **paid 1-min** /healthz (PAGE on 2 fails) + TLS expiry; healthchecks.io checks — backup, gateway dead-man (PAGE >10 min), gw log retention, **alerter dead-man** (R-36), drill reminders; SES production access + domain verification; total ≤ $35/mo verified | Forced test of each alert reaches founder email/phone; alerter wedge (paused loop) pages within budget | T12, T22, T23, B4, B7 |
| T27 | agent | VM stack templates (vm-infra owns content, agent renders): domain.xml per §2.6 (q35/OVMF, per-VM NVRAM, host-passthrough, both GPU functions managed='no' multifunction, rom bar off, video none, **nwfilter clean-traffic** R-23, **error_policy='enospc'** R-24, serial pty, destroy/restart/destroy), cloud-init user-data/meta-data with exactly 3 template variables + H8 regex; define `gpu.dev0` TE-1 fixture (2 vCPU/3 GB/20 GB, R-33) | Rendered XML validates with `virsh define --validate` on a libvirt box; templates contain no variables beyond the 3 | T05 |
| T28 | agent | Agent skeleton (`nodehived`, one Go binary, root, systemd Restart=always): config load (`agent.yaml`, no shape block), enroller (401 → token-rejected exit), heartbeater (15 s, all R-08 fields), poller, executor (strictly serial), resultq (retry until 2xx), **journal** — append-only, written at `received` before first side effect, full CREATE payloads, 90-day retention, published stable file format (R-35); steady-state 401 → `AUTH REVOKED` halt + 5-min retry | Agent enrolls against staging CP and lands DRAINING; journal files match the published format doc; kill -9 at any point loses no journal entry | T05, T10, T23 |
| T29 | agent | CREATE_VM pipeline (§3.1 step 4, 11 steps): preconditions (incl. H8 re-check, image sha, disk headroom, port-in-block, idempotency probe), workspace, qcow2 overlay (D4), seed ISO, NVRAM copy, deterministic-MAC DHCP **static reservation**, define + **`virsh autostart`** (R-34) + start, atomic DNAT add w/ PORT_CONFLICT guard, SSH-banner probe w/ **domifaddr-mismatch reject** (R-23, 180 s), keyscan fingerprints, report w/ detail — ANY failure ⇒ journal + full DELETE body + error w/ step + stderr tail | TE-1-bound integration test on any libvirt box (non-GPU domain): success path + injected failure at each step leaves zero residue (no domain, dir, rule, reservation) | T27, T28 |
| T30 | agent | DELETE_VM + REBOOT_VM pipelines + idempotency: tolerant DELETE order (dnat → destroy → undefine --nvram → dhcp-unreserve → rm -rf → ok), REBOOT (`virsh reset` / start-if-shut-off / vm-missing; re-probe 180 s; **probe failure = error, NO cleanup**), journal `command_id` dedupe, redelivered-CREATE probe-or-rebuild (never patch a half-built VM) | Double-delivery tests: re-run DELETE on absent VM → ok; redelivered CREATE on healthy VM → journaled ok without rebuild; failed reboot leaves the domain untouched | T29 |
| T31 | agent | netshim + reconciler + wgwatch: atomic `nft -f` rebuild of `inet nodehive` from `expected_instances` at start + 5-min audit which **also asserts `inet nodehive_base`** (F-HA-2); PORT_CONFLICT hard error; **R1 mass-orphan cap = 1/pass** + `mass-orphan-blocked` drift riding every heartbeat (R-16); vm-shut-off restart, vm-missing drift (never self-recreate); wgwatch 60 s read / >180 s bounce / exports `wg_handshake_age_s` | Seeded-state tests: stale-expectation fixture with 2 orphans deletes ZERO and emits the drift; flushed base table detected within 5 min; handshake stall triggers exactly one bounce | T29 |
| T32 | agent | imagesync: download to `<filename>.partial` w/ HTTP Range resume → fsync → sha256 vs config → atomic rename → `chattr +i`; stale `.partial` >24 h GC; never delete an image referenced by any overlay backing chain (`qemu-img info --backing-chain`); reports `images_ok[]` | Kill mid-download → resume completes; corrupted file rejected pre-rename; delete attempt on a referenced image refused | T28 |
| T33 | agent | Host installer: hard gates (IOMMU groups clean — shared group disqualifies, no ACS override; GPUs vfio-bound; virt-host-validate), **CI sha256 verify before install** (R-37), WG keypair + wg0.conf (PersistentKeepalive 25, AllowedIPs 10.77.0.1/32) + pubkey printout, `/etc/nodehive/base.nft` (H4/H5/H6 + R-21 wg0 input drop) enabled at boot, libvirt default network w/ `<port isolated='yes'/>`, agent.yaml + founder-entered gpus[] block | Installer on a clean Ubuntu 24.04 box: all gates enforced (tampered binary refused), base.nft survives reboot, isolation probes H4/H5 pass from a scratch guest | T28 |
| T34 | agent | Golden image **non-GPU** build steps (D2): noble cloud image → 30 G qcow2 → nvidia-driver-550-server held + headers, unattended-upgrades off in guest, nouveau blacklist → sshd drop-in (no password/root, **ClientAliveInterval 60 / CountMax 10**, R-24) → headless smoke-boot gate → virt-sysprep → sparsify → sha256 sidecar → publish to R2 → `images` row TESTING. **GPU release gate (in-guest nvidia-smi on a real instance) explicitly deferred to T42 / B3** | Image boots headless with cloud-init key injection on any KVM box; sha256 sidecar verifies; row present as TESTING, never CURRENT yet | T23, T27 |

### M3 — TE-1 end-to-end on the dev laptop (T35–T39; weeks 4–6)

| # | Comp | Task | Exit test | Deps |
|---|---|---|---|---|
| T35 | qa | TE-1 bring-up: FX705DD on live Linux; **IOMMU/ACS verification (resolves B3** — if the GPU group is dirty, TE-1 proceeds non-passthrough and GPU rows wait for TE-2); run the real installer on the laptop; control plane = **off-box staging** (R-33); WG peer + DNAT block appended to the **test gateway** path repo-first; seed `gpu.dev0` type + images.CURRENT flip for the test image | Laptop enrolls DRAINING via the real installer; gateway smoke test (handshake + port-counter probe) passes; B3 verdict recorded in PROJECT_STATE | T22, T23, T33, T34 |
| T36 | qa | **TE-1 end-to-end — FIRST SSH-ABLE INSTANCE:** dashboard signup → create on `gpu.dev0` → `ssh ubuntu@gw.nodehive.io -p <port>` → hard reboot → delete; AC-3..AC-6, AC-8 (scaled), AC-9..AC-12 at R-33 budgets; HA pipeline rows vs real virsh/nft; zero-residue check (AC-11) | All listed ACs green at the scaled shape; fingerprint on dashboard equals server fingerprint from clean known_hosts | T29, T30, T31, T32, T35 |
| T37 | qa | Resilience set (R-32): **neighbor-survives-churn** (two RUNNING on one host; churn one; survivor SSH live through atomic nft rebuilds), **R1 stale-DB** (agent vs seeded stale DB → zero deletions + `mass-orphan-blocked`), wedged-guest reboot variant (sysrq-c → virsh reset; terminal failure = error-no-cleanup), live alert-path (drift → real founder email) | Each row binary-pass in the ops journal; survivor SSH session never drops during churn | T36 |
| T38 | qa | Security hardening verification (launch-checklist laptop-runnable rows): H4/H5/H6 in-guest isolation probes per §5.5, two-table nft audit live, `aa-status` qemu confinement, `sshd -T` in guest, token redaction in CP logs, IOMMU evidence archived | Every probe's pass condition from §5.5 met and archived as evidence | T36 |
| T39 | qa | Laptop-runnable chaos rows **CP-2/3/6/7/8**: agent crash per pipeline step, WG tunnel drop, disk full (watermark stop + ENOSPC pause/resume w/ intact guest fs), 15-min CP outage (data-path independence + late convergence), **DB-restore game-day** w/ R1 trip (co-owned w/ storage; scratch agent vs deliberately stale restore) | Each CP row's pass column from failure-injection.md met; CP-8 shows zero customer-VM deletions | T25, T36, T37 |

### M4 — First curated host + launch (T40–T45; calendar-blocked on B2)

| # | Comp | Task | Exit test | Deps |
|---|---|---|---|---|
| T40 | qa | **Host Go-Live Gate package** (R-31, QA-owned, THE single gate): scripted J09 (enrollment incl. isolation probes + GPU-reset ×3) + J01 + J05 + J08 + J10; 24 h burn-in script (AC loop + gpu_burn + hourly SSH probe) folded in as a mandatory row; chaos subset (smart-plug power-loss idle, agent crash, WG drop, disk full); per-host security rows (IOMMU evidence, `nodehive_base` active, aa-status); documented as the precondition for DRAINING→ONLINE | Dry-run of the full gate on TE-1 (GPU rows marked pending) executes end-to-end from the script | T15, T37, B4 (smart plugs) |
| T41 | agent | Host #1 onboarding (founder + runbooks D13/D20): curation call w/ §2.6 qualification checklist (incl. 50 Mbps + disk formula + Turing reject) → `POST /v1/admin/hosts` → acceptance email w/ D9 link + token out-of-band → VFIO prep → installer over SSH → **register lands DRAINING** (R-12) → gateway `[Peer]` + ranged DNAT appended repo-first + `wg syncconf`/nftables reload → smoke test → **wg_pubkey comparison** vs enrollment event (R-21) | Host DRAINING in /admin/hosts with clean preflight, fresh handshake, `images_ok` populated; smoke probe increments the host's gateway counter | T13, T22, T24, T33, B2 |
| T42 | qa | **Run the Host Go-Live Gate on host #1** + golden-image **GPU release gate** (admin-pinned canary R-13: in-guest nvidia-smi correct → image flipped CURRENT) → founder PATCHes DRAINING→ONLINE | Every gate row green incl. 24 h burn-in (zero FAILED states, zero drift, ≤1 wgwatch bounce/day) and smart-plug power loss; ONLINE PATCH recorded | T34, T40, T41 |
| T43 | qa | Tier-B journeys + full acceptance at the real shape on TE-2: J01, J02, J05, J08, J10, J11-full + AC-1..AC-14 (incl. AC-7 GPU, AC-13 reset soundness, AC-14 signup-to-SSH ≤ 10 min); F3 split-brain and F7 CP-outage Gate-launch rows | All 14 ACs binary-pass at `rtx4090.1x` within R-33 budgets | T42 |
| T44 | qa | **Launch gate:** full F1–F10 chaos suite once (incl. REBOOT_VM rows, DRAINING-host-dies, smart-plug rows); security launch checklist (all rows) executed end-to-end **witnessed by QA**; drill calendar committed (monthly restore, quarterly game-day, monthly config-drift audit, B8) | Chaos matrix pass column complete in the ops journal; signed witnessed checklist; calendar entries exist | T26, T39, T43 |
| T45 | web | Publish + first customer: founder pricing sign-off (B1) + ToS/AUP live (B5) → un-gate and publish landing/pricing/hosts + docs; D1–D6 + D9 spot-checked by **walking the quickstart against a real instance**; first paying customer onboarded (quota raised after contact) | Public site live with signed-off numbers only; quickstart walk recorded; first non-founder payment received | T16, T17, T18, T44, B1, B5 |

---

## 3. Critical path (chain gating the first SSH-able instance)

The first SSH-able instance is **T36** — TE-1 on the dev laptop, through the real gateway,
with the control plane off-box. The longest serial chain gating it:

```
T05 spec freeze ─► T06 repo+CI ─► T07 schema ─► T08 auth ─► T09 instance API
  ─► T10 agent protocol ─► T11 scheduler ─► T28 agent skeleton ─► T29 CREATE pipeline
  ─► T33 installer ─► T35 TE-1 bring-up ─► T36 CREATE→SSH (first SSH-able instance)
```

Converging gates that must land before T35/T36 but sit OFF the serial chain (build them in
parallel or they become the chain): **T22** gateway VPS, **T23** CP/staging VPS + R2,
**T27** VM templates (feeds T29), **T34** golden image non-GPU build, **T30/T31/T32**
(delete/reboot, reconcile, imagesync — required for the full T36 loop, parallel to T33).

Chain-protection rules:
- T05 is a hard barrier: nothing on this list starts before it (PM Phase 0 lock). It is
  3 days of doc edits — staff it with parallel doc agents (T01–T04 are independent).
- T10 is the highest-leverage single task: the agent skeleton (T28), mockhived conformance
  (T14), and TE-0 (T15) all key on its wire surface. Freeze it early; any later change pays
  the same-PR mock+tests+docs tax by design.
- T22/T23 depend only on T05 + founder accounts (B4) — buy the VPSes in week 1, not week 3.
- B3 (laptop IOMMU verification) gates only the GPU rows of TE-1, not T36 itself: a
  non-passthrough domain still proves CREATE→SSH end-to-end. Do not let B3 stall the chain.
- The **launch** critical path is different and external: B2 (first curated host) → T41 →
  T42 → T43 → T44 → T45. Founder recruiting for B2 starts on day 1, in parallel with M1.

---

## 4. Parallelization guide (1 founder + AI agents)

Maximum useful concurrency per phase, with the synchronization barriers that make it safe.

**M0 (days 1–3) — 4 doc agents + 1 sweep agent.**
T01, T02, T03, T04 are disjoint document sets — one agent each, simultaneously. T05 (sweep)
is serial after all four and is the only barrier. Founder in parallel: B4 account creation,
B2 host-recruiting outreach, B6 keystore.

**M1 (weeks 1–3) — three tracks per PM Phase 1, plus the test lane.**
- **Lane A (control-plane agent, the critical lane):** T06→T07→T08→T09→T10→T11→T12, with
  T13 forkable after T10 to a second agent. Keep this lane staffed continuously; everything
  keys on it.
- **Lane B (web agent):** T16 and T19 immediately after T05 — they build against the frozen
  spec with flags, needing nothing from Lane A until integration (T20, T21).
- **Lane C (docs agent):** T17 then T18, fully parallel to A and B.
- **Lane D (qa/IT agent):** T14 immediately after T05 (mockhived needs only the frozen
  tables, not Lane A's code); T15 assembles once T11–T13 land.
- **Barriers:** T15 green = M1 exit; T20/T21 wait on Lane A endpoints (flags bridge the gap).

**M2 (weeks 2–5, overlapping M1) — two new lanes, no waiting on M1 completion.**
- **Lane E (host-agent agent):** T27 and T28 start right after T05/T10 (wire spec, not the
  running monolith — staging integration comes later); then T29→T30/T31/T32 (T30, T31, T32
  are mutually parallel after T29) and T33 (parallel to T29 after T28).
- **Lane F (ops agent + founder hands for purchases):** T22 and T23 as soon as B4 clears;
  then T24, T25, T26 (mutually parallel; T24 waits on T15).
- **Barriers:** T28's staging integration needs T10+T23 deployed; T34 needs T23 (R2) and
  T27. Nothing in Lane E waits on the dashboard or docs lanes.

**M3 (weeks 4–6) — hardware serializes.**
The laptop is one machine: T35→T36 are serial, then T37/T38/T39 mostly serial on the same
box (T38 evidence collection can interleave with T37). Useful parallel work elsewhere:
T40 gate scripting (qa agent), D12–D20 runbook completion (docs agent), dashboard polish
from T21 findings (web agent), B2 recruiting (founder).

**M4 — calendar-blocked, mostly founder + one qa agent.**
T41 is founder-driven; T42/T43/T44 serialize on host #1 (burn-in is 24 h wall-clock; chaos
and Tier-B rows interleave around it per the gate script). T45's publish work (un-gating,
final copy) is prepared in parallel during burn-in so launch waits only on B1/B5 signatures.

**Standing rules.** (1) Wire-protocol changes after T05 touch mockhived + tests + D5 docs in
the same PR — this is what keeps four lanes safe to run concurrently. (2) The same-PR
docs-sync rule (R-39) and copy CI grep (T18) replace human coordination for Lane B/C drift.
(3) No agent edits another lane's component without the owning lane's review — mirrors the
deliverable ownership map in PM_DECISIONS §2/§4.

---

## 5. Definition of done for V1 (acceptance gate)

V1 is DONE — and the first paying customer may be onboarded — only when ALL of the following
hold. This is the union of the QA acceptance criteria, the ratified launch gates
(UNIFIED_DESIGN §7), and the PM Phase-5 gate; each line is binary.

1. **QA acceptance criteria:** AC-1 through AC-14 (qa-lead.md §V1 acceptance criteria) pass
   end-to-end on TE-2 (first curated host, real `rtx4090.1x` shape) within the ratified R-33
   timing budgets — create API < 2 s; SCHEDULED ≤ 20 s; RUNNING p50 ≤ 5 min / hard fail
   8 min; SSH connect ≤ 10 s; hard-reboot SSH-back ≤ 4 min; DESTROYED ≤ 2 min; no-capacity
   FAILED at 10 min ± 20 s; signup-to-SSH ≤ 10 min (AC-14 = PM metric 1).
2. **Per-merge proof stands:** TE-0 green on the latest main — Tier-A journeys + mockhived
   reaches RUNNING + alert-path test (R-32/R-36).
3. **TE-1 suite green** at `gpu.dev0` (T36–T39), including neighbor-survives-churn, the R1
   stale-DB test (zero deletions + `mass-orphan-blocked`), and chaos rows CP-2/3/6/7/8.
4. **Host Go-Live Gate (R-31) passed on every ONLINE host** — J09+J01+J05+J08+J10 green on
   that host, 24 h GPU burn-in (zero FAILED states, zero drift, ≤ 1 watchdog bounce/day),
   chaos subset incl. smart-plug power loss, per-host security rows — and the founder's
   DRAINING→ONLINE PATCH exists for no host without a recorded gate pass.
5. **Full chaos suite executed once** (F1–F10 incl. REBOOT_VM rows and DRAINING-host-dies),
   every pass criterion met, recorded in the ops journal (T44).
6. **Security launch checklist** executed end-to-end and **witnessed by QA** (T44), including
   the R-28 row: host-key fingerprints stored and surfaced on `GET /v1/instances/:id` and the
   dashboard — launch-blocking; the degraded-copy fallback was NOT needed.
7. **Honesty surfaces live and mechanically enforced:** disclosure checkbox gates Create;
   interruption semantics on the pricing page; "credited on your weekly statement" (never
   "automatically"); the founder credit SQL ships in the ops runbook (R-25); forbidden-words
   CI grep green across site, dashboard, and docs (R-26/R-39).
8. **Founder sign-offs landed:** pricing ($0.60/hr, 65% split — the closed R-04 set) signed
   and published; ToS/AUP live; no unpublished placeholder or 3090 number anywhere.
9. **Docs walked, not just written:** D1–D6 and D9 published; quickstart executed against a
   real instance start-to-finish (docs-or-it-didn't-ship row); D5 spot-check row green.
10. **Ops is real:** monitoring per R-36 live (paid 1-min checks, alerter + gateway + backup
    dead-men) with a forced-test alert received on the founder's phone; one backup restore
    drill completed by the runbook; drill calendar (B8) committed; infra spend ≤ $35/mo.
11. **First paying customer** has created an instance, verified the fingerprint, and run
    `nvidia-smi` over SSH on hardware the company does not own.

Anything not on this list that blocks launch is a new PM decision, not an engineering call —
flag it under Conflicts per PROJECT_STATE working rule 6.
