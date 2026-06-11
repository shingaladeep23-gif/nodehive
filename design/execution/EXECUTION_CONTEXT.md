# NodeHive — EXECUTION CONTEXT (shared state for all execution agents)
Status: BINDING. Architecture is FROZEN. Date: 2026-06-10.

## Precedence of truth
UNIFIED_DESIGN.md (build reference) → PM_DECISIONS.md (R-01..R-39) → IMPLEMENTATION_PLAN.md (T01–T45, lanes, DoD) → PROJECT_STATE.md → deliverables (rationale only).
NO agent redesigns architecture. A blocking issue = flag under "Blockers" for the CTO agent; never silently change the design.

## Mission
Ship NodeHive V1 fast with correctness. Optimize for the working prototype. The first build increment is Sprint 1 (below). Teams plan their FULL component (M1+M2 scope) but mark Sprint-1 scope explicitly.

## Stack locks (from the frozen design — not revisitable)
- Control plane: ONE Go process (`nodehive-api`), Postgres 16, Caddy TLS, single origin api.nodehive.io, serves dashboard static files (R-29).
- Host agent: `nodehived`, one Go binary, root, systemd; shells out to virsh/qemu-img/cloud-localds/nft/wg.
- mockhived: Go, the ONE protocol fixture (R-31), qa-owned.
- Dashboard: server-rendered pages + minimal JS, no SPA framework. Docs: MkDocs Material. Marketing: static, Cloudflare Pages.
- Monorepo layout: /controlplane /agent /dashboard /migrations /ops /contracts /mockhived /qa /site /docs.

## Sprint 1 (already planned — days 1–5, the first code increment)
S1.0 M0-lite freeze (contracts/wire-v1.md extract; hosts.port_cursor decision recorded; D5-V1/D7-V1 lines) → S1.1 monorepo+CI+healthz (T06) → S1.2 migrations 0001–0003, all §6 tables + 3 partial uniques + port_cursor (T07) → S1.3 auth surface (T08) → S1.4 instance API + state machine + types (T09) → S1.5 agent protocol + minimal admin (T10 + T13 slice) → S1.6 scheduler + core sweepers (T11 + T12 subset, alerter deferred) → S1.7 mockhived (T14) → S1.8 TE-0 e2e merge gate (T15 core) → S1.9 demo script.
Sprint-1 demo: signup→verify→key→create→RUNNING(w/ fake fingerprints)→reboot(409 then ok)→delete→DESTROYED + fail-create-once retry, zero hardware, `make demo` < 5 min.

## Team ownership map (Phase C assignment — EM may refine, not contradict)
| Team | Owns tasks | Directories |
|---|---|---|
| Backend | T07–T13 monolith (schema, auth, instance API, agent protocol, scheduler, sweepers/alerter, admin, healthz, static serving) | /controlplane /migrations |
| Host Agent | T27–T34: nodehived (skeleton, CREATE split T29a/T29b, DELETE/REBOOT, netshim+reconciler(R1)+wgwatch as SEPARATE modules per audit, imagesync, preflight module), installer, VM templates, golden image (non-GPU) | /agent |
| Infrastructure | T06 repo+CI, T22 gateway, T23 VPSes/DNS/R2, T24 CI/CD+deploy, T25 backups, T26 monitoring; owns ops runbooks incl. R-25 credit SQL authoring task (audit fix) | /ops .github/ |
| Frontend | T19–T21 dashboard (customer + founder admin screens, flags for reboot/fingerprints) | /dashboard |
| Landing Page | T16 site, T17 docs scaffold, T18 copy registry + forbidden-words CI grep (grep skeleton stands up right after T06 per audit) | /site /docs |
| Test Engineering | T14 mockhived, T15 TE-0 suite, constraint tests, journey automation | /mockhived /qa |
| Reliability | T37–T39 prep: chaos scripts for CP-2/3/6/7/8, R1 stale-DB test, neighbor-survives-churn, failure-matrix test specs (F1–F10) | /qa/chaos |

## Audit corrections (BINDING, already ruled — do not re-litigate)
1. hosts.port_cursor column stores the R-11 cursor (resolved in S1.0/S1.2).
2. T29 splits into T29a (happy path + libvirt test rig) and T29b (per-step failure/cleanup contract).
3. R1 mass-orphan reconciler is its own module + own task + own review (safety-critical).
4. Missing tasks now owned: runbooks D11–D20 (Infrastructure/docs), R-25 founder credit SQL (Infrastructure), password-reset founder-manual flow (Backend), agent preflight module (Host Agent), Host Agreement text (external B5 — not engineering).
5. Staging signup-email test row added to monitoring scope (T24/T26).
6. T41 gains dependency on T34. T17 keeps internal runbooks OUT of the public docs site (/ops only).
7. Forbidden-words grep skeleton stands up immediately after T06, before any copy exists.

## Shared-surface rules (merge-conflict prevention)
- /contracts/wire-v1.md is FROZEN after S1.0. Any wire change = same-PR update to contracts + mockhived + TE-0 + D5 docs (the tax is the design).
- One team writes per directory (table above). Cross-directory changes require the owning team listed as reviewer.
- /migrations is append-only, numbered; Backend owns numbering.
- CI YAML: Infrastructure owns; teams contribute job snippets via PR to Infrastructure.
- Error envelope, ID format (UUIDv7), timestamps (UTC ISO-8601): per UNIFIED_DESIGN §2.1 conventions — no local variants.

## External blockers (founder-owned, gate but don't block planning)
B1 pricing sign-off · B2 first curated host (recruiting day 1) · B3 laptop IOMMU live-USB check (zero-dep afternoon; needs a USB stick) · B4 accounts (Hetzner/Cloudflare/R2/SES/UptimeRobot/healthchecks/GitHub org) · B5 ToS/AUP · B6 offline keystore · B7 founder-as-pager · B8 drill calendar.

## Rules of engagement (all 10 binding)
1 artifacts not reports · 2 maximize safe parallelism · 3 explicit dependencies · 4 challenge unclear requirements (in "Questions", CTO rules) · 5 no duplicated work (ownership map) · 6 every deliverable has acceptance criteria · 7 every feature has tests · 8 every task has an owner · 9 surface blockers immediately · 10 working prototype over perfection.
