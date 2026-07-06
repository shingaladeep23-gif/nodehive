# NodeHive — Master Plan to Market-Ready (step-by-step)

Date: 2026-07-06. Owner: CTO. Precedence: UNIFIED_DESIGN → PM_DECISIONS →
marketplace-security-resilience → PRD_V2 → **this plan** (supersedes m3-platform-completion's
execution state and sequences m4a-windows-host-platform + Track S into one train).

**Ground truth at time of writing (verified by fresh codebase audit, 2026-07-06):**
built & tested — full control-plane API/scheduler/sweeper/alerter, full Linux agent (pipelines,
journal, R1 reconciler, netshim, wgwatch, imagesync, installer+base.nft), mockhived+TE-0 e2e, CI,
gateway/deploy/backup ops scripts, runbooks, credit SQL, gpudetect+hostcheck+hostapp, guest-disk
encryption (default-off), PlaceResume/CompatClass. Proven on real substrate: TE-1a (KVM VM +
authenticated SSH). **Not built:** dashboard, marketing site, docs site, golden-image artifact,
checkpoint shuttle, resume orchestration, attestation, Trusted tier, self-serve host backend,
Windows VM backends, billing/payouts. **Not proven:** GPU passthrough on real hardware (TE-1b),
GeForce-DDA on Windows (M4A-0).

**Two standing rules.**
1. **Hardware-gated work never blocks software work.** Every phase below separates the two.
2. **Frozen spine stays frozen.** New subsystems land behind seams; normal paths byte-identical
   (the pattern already proven by data-volume-off and PlaceResume).

Effort keys: [S] ≤ 1 week · [M] 1–3 weeks · [L] 3–6 weeks, one-founder+agents velocity.

---

## Phase 0 — Hygiene (do immediately, ~days)

- **0.1 [S] Commit the working tree.** ~73 dirty/untracked paths (all M3/M4A/encryption work since
  the M2 commit) are one disk failure from gone. Split into reviewable commits: M3 ops, alerter,
  gpudetect+hostapp, encryption/data-volume, resume scheduling, design docs. Push to the private
  remote; enable branch protection if not already.
- **0.2 [S] CI must run what exists:** add `agent/...` Windows-target build check alongside the
  linux cross-compile; wire `qa/e2e` DATABASE_URL service in pr.yml if not green in CI today.
- **0.3 [S] Ratify PRD_V2** (founder pass over the Δ register + Q1–Q6) and log outcomes in
  PM_DECISIONS.

**Exit:** clean `git status`, green CI on main, PRD_V2 status flipped to RATIFIED.

## Phase 1 — V1 Linux launch (curated) — the revenue proof

Goal: first paying customer on one curated Linux host. Original UNIFIED scope; no Δ features.

**1A — software (no hardware dependency):**
- **1A.1 [L] Customer dashboard** (§2.8): server-rendered templates in the monolith, same-origin.
  Screens: auth, instances list/detail (fingerprints R-28, reboot, typed-confirm delete), create
  form + disclosure checkbox, SSH keys, API keys, founder `/admin/hosts` + wizard. This is the
  single biggest launch-blocking software gap.
- **1A.2 [M] Marketing site + docs**: nodehive.io (landing, /pricing with locked trust-box copy,
  /hosts, /terms) on CF Pages; docs.nodehive.io (quickstart, SSH/fingerprints, lifecycle,
  durability, customer /v1 reference). Wire the existing banned-claims grep to these surfaces.
- **1A.3 [S] Go-Live Gate polish**: run the non-GPU gate rows end-to-end in staging; alert-path
  test green.

**1B — founder-ops (the true critical path; accounts + hardware):**
- **1B.1** Accounts: Hetzner (CP+gateway VPS), Cloudflare/R2, SES production, UptimeRobot paid,
  healthchecks.io, GitHub org 2FA. Offline keystore created + drill run.
- **1B.2** Deploy for real: provision gateway (`provision-gateway.sh`) + CP VPS (`deploy.sh`,
  Caddy, backups timer to R2). Staging first, then prod. Rollback flip timed < 60 s.
- **1B.3** Golden image: run `build-golden.sh` on a build host, publish to R2 + registry row
  (TESTING), smoke-boot gate.
- **1B.4** Hardware: **TE-1b** — bare-metal FX705DD, rom-file passthrough per b3-procedure →
  in-guest `nvidia-smi`. Pass ⇒ the Linux GPU story is proven end-to-end. Fail ⇒ launch on the
  first curated RTX host instead (TE-2 does double duty); TE-1b is *desirable*, TE-2 is *required*.
- **1B.5** First curated host: recruit → curation call → onboard per runbook → **Host Go-Live
  Gate** (now including GPU rows: J09 isolation probes, GPU-reset ×3, 24 h burn-in) → ONLINE.
- **1B.6** Legal + pricing: ToS/AUP live, founder pricing sign-off ($0.60/hr, 65%).

**Exit (launch gates, unchanged from UNIFIED §7):** TE-0 green per merge · gate-passed curated
host ONLINE · chaos subset + 20-row security checklist witnessed · docs walked against a real
instance · **first paying customer** (manual Stripe link is fine here).

## Phase 2 — Resilience & security completion (Track S; parallel with 1B, needs no GPU)

Order = addendum §7 dependency order; all backend-agnostic (Windows hosts inherit them).

- **2.1 [M] Encrypted checkpoint shuttle (Track S #2).** Guest-side agent in the golden image:
  tar+age-encrypt designated volume → R2 versioned upload on cadence; local-store mode until R2
  creds exist. Config via instance metadata; keys renter-side (REN-3/Q1 tiering).
- **2.2 [M] Resume orchestration (Track S #4).** Control-plane verb: host-loss detection (existing
  signals) → re-REQUEST with `PlaceResume` (built) → new RESTORE step in CREATE payload (snapshot
  ref) → notify renter. e2e-testable with mockhived today; FSM/first-result-wins/R1 reused.
- **2.3 [M] Attestation + reputation (Track S #5).** Agent signs measured config (binary sha,
  `nodehive_base` present, isolation flags) per heartbeat; CP verifies, scores, quarantines +
  payout-holds on failure (Q3). Rides existing heartbeat fields + events + alerter.
- **2.4 [S] Trusted tier (Track S #6).** Scheduler constraint on attestation/reputation threshold;
  surfaced as an instance-create option; premium price row.
- **2.5 [S] Encryption default-ON** (Δ2): flip `NH_DATA_DISK_GB` default, dashboard/data-volume
  copy, escrow-tier design doc for unattended resume.
- **2.6 [S] E2E proof in dev substrate:** full loop — create with encrypted volume → checkpoint →
  kill host → resume on second (mock or WSL2) host → data intact.

**Exit:** the §6 renter promise is demonstrably true in e2e: encrypted at rest, checkpointed,
resumed, attested; normal create path still byte-identical when features off.

## Phase 3 — Windows supply (M4A; risk-first)

- **3.1 M4A-0 spikes [hardware-gated — start as soon as a qualified Windows box exists].**
  (a) Hyper-V DDA whole-GPU → SSH into Ubuntu guest with working `nvidia-smi` — **the make-or-break**;
  (b) WireGuardNT-as-service data path; (c) VM lifecycle from a Session-0 LocalSystem service.
  **Gate:** GeForce-DDA verdict decides the laptop-supply claim. Fail on GeForce ⇒ Windows supply
  narrows to pro-card/desktop profiles; PRD supply copy updates honestly; plan proceeds.
- **3.2 [M] M4A-1 agent core (software, start now in parallel).** Windows service shell + reused
  Go core + winstore(DPAPI) + winmetrics + winlog + winpreflight(gpudetect). A Windows node
  enrolls/heartbeats wire-identically; Virt stubbed as preflight error.
- **3.3 [L] M4A-2 VM lifecycle.** hvshim (HCS/WMI, honoring `ErrDomainMissing` + state-string
  contract) + winnet (vSwitch/NetNat/portproxy, `ErrPortConflict`) + wgwin. Non-GPU guest → SSH
  first; DDA GPU second (needs 3.1a).
- **3.4 [M] M4A-3 self-serve backend.** `hosts.account_id`; `POST/GET/DELETE /v1/hosts` with
  server-side curation, quota, PENDING_REVIEW gate; device-auth endpoints + `/activate` page.
  *(This is also HOST-1 for Linux self-serve — same endpoints.)*
- **3.5 [L] M4A-4 desktop app.** Grow the existing `nodehive-hostapp` (pure-Go local-web, running
  today) into the onboarding/monitor app: device-auth login, enroll handoff (named pipe), service
  install, readiness wizard (NEEDS_SETUP guided fix), earnings placeholder. Revisit Electron only
  if auto-update/UX demands it — prefer the shipped Go app + `winupdate` (3.6).
- **3.6 [M] M4A-5 updates + hardening + Windows go-live gate.** Signed shadow-swap self-update,
  Authenticode signing, SDDL pipe, Windows D19-equivalent checklist, Windows Host Go-Live Gate.

**Exit:** a self-enrolled Windows host serves a real whole-GPU instance through the unchanged
gateway, passes its gate, and survives the chaos subset.

## Phase 4 — Marketplace productization

- **4.1 [L] Billing automation (BIZ-1).** Metering job over the events seam → Stripe invoices +
  prepaid credits + spend caps; unreachable-window credits computed by code (R-25 SQL as audit);
  dashboard billing page. Feature-flagged shadow-billing first (compute, don't charge) for ≥ 2
  weeks against manual invoices.
- **4.2 [M] Payouts (HOST-5, amended R-42).** Rails selection first (RazorpayX / Wise /
  merchant-of-record — India entity; Stripe Connect withdrawn), then in-app onboarding + host KYC
  mechanism, weekly payout job from the same metering, payout hold wired to attestation/abuse states.
- **4.3 [M] Earnings surface (HOST-4/Δ6).** `/v1/hosts/:id/earnings` + app/dashboard panels.
- **4.4 [M] Availability windows (HOST-3/Δ5).** Schema (`hosts.availability`), scheduler filter
  (outside-window = DRAINING-equivalent), app toggle/schedule UI, checkpoint-cadence tightening
  before window close, renter-visible availability class.
- **4.5 [M] Dynamic catalog (REN-6/Δ3).** Class-assignment rules from gpudetect/preflight facts →
  `instance_types` rows per qualified class; per-class pricing table + worksheet (BIZ-2);
  per-class CURRENT image (the rider already reserved in UNIFIED §2.7).
- **4.6 [M] Trust & safety (BIZ-3/4).** Self-serve host approval queue + quota ramp; abuse intake
  runbook→tooling; Stripe Radar; Host Agreement click-through; Privacy/GDPR deletion path.
- **4.7 [S] Linux self-serve installer** flow reusing 3.4 endpoints (one-line curl → hostcheck →
  enroll).

**Exit:** a stranger with a qualifying machine (either OS) can enroll without founder involvement,
earn, and get paid; a renter is billed automatically; both sides see money numbers that reconcile.

## Phase 5 — GA hardening

- **5.1 [M]** Third-party pen test (SEC-1) + fix window.
- **5.2 [S]** Status page (Δ9) + paging service routing (BIZ-6) + support inbox/process (BIZ-5).
- **5.3 [S]** Multi-admin roles (Δ10).
- **5.4 [M]** Scale drills: 20-host mock fleet soak, restore drill, journal-replay game-day,
  gateway rebuild < 30 min timed, load smoke on CP.
- **5.5 [S]** Agent auto-update on Linux (Δ7; Windows done in 3.6).
- **5.6 [S]** OpenAPI (Δ4) + docs refresh; KPI dashboard for §8 metrics.

**Exit = market-ready definition:** PRD_V2 §8 metrics instrumented; all MUST requirements shipped;
pen-test criticals closed; two consecutive weeks of GA-candidate operation with pages ≤ 3/week and
zero unexplained instance losses.

---

## Sequencing at a glance

```
Phase 0 ──► Phase 1A (dashboard/site) ──────────────┐
        └─► Phase 1B (founder-ops/hardware) ──► LAUNCH (paying customer)
        └─► Phase 2 (Track S, parallel, no GPU) ────┤
        └─► Phase 3.2 (M4A-1, parallel) ─► 3.3–3.6 ─┤   (3.1 spike gates 3.3-GPU only)
                                                     └─► Phase 4 ──► Phase 5 ──► GA
```

Critical path to **revenue**: 0.1 → 1A.1 dashboard → 1B accounts/deploy/image → curated host gate.
Critical path to **the locked vision**: GeForce-DDA spike (3.1) + Track S e2e proof (2.6) — start
both the moment hardware exists; everything else is buildable now.

## Top risks and their planned outs

| Risk | Out |
|---|---|
| GeForce-DDA fails (laptop supply) | narrow Windows supply to desktop/pro profiles; laptops become Linux-dual-boot docs play; copy stays honest |
| TE-1b fails on FX705DD | launch via TE-2 curated host (1B.5 already required) |
| Founder-time starvation (1B is all founder) | 1A/2/3.2 are agent-parallelizable; hold weekly founder-ops batch |
| Payment rails for India entity (Q5 RESOLVED — R-42: Stripe Connect withdrawn) | Phase-4 rails selection: RazorpayX / Wise / merchant-of-record; shadow-billing metering is rails-agnostic; manual payouts until selected (caps fleet size, not launch) |
| Checkpoint egress cost on home uplinks | cadence pricing (Q2) + per-class caps; measured in 2.6 before promising |
| Consumer-fleet updates break hosts | staged rollout + shadow-swap rollback (3.6/5.5); `images_ok`-style version gating exists |
