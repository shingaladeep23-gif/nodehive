# NodeHive — Goals, Progress, Distance to Production

Date: 2026-07-29 · Owner: founder · Sources: PRD_V2 (RATIFIED), UNIFIED_DESIGN (BINDING),
design/execution/master-plan-market-ready.md, fresh repo state at commit `5ce3539` (main).
This is a status snapshot, not a spec — where it disagrees with the truth chain, the truth chain wins.

**Last verified: 2026-08-26** (Creed, DOC-2, against `hive/agents/kelly-mt8zgjou/state-of-nodehive.md`
RECON-1). HEAD is `f6b9467`, 4 weeks past this file's 2026-07-29 date and its cited `5ce3539` —
treat every %/status cell below as a July number unless a correction below overrides it. Four
corrections applied 2026-08-26; everything else in this file was spot-checked and still holds.

---

## 1. The goal

A **real-time distributed GPU marketplace** with two sides:

- **Hosts** — people with gaming **desktops and laptops** (Linux *and* Windows) dedicate a
  GPU machine and earn money from it. Supply starts curated (invited, identity-verified),
  and becomes self-serve enrollment as the platform matures.
- **Renters** — customers rent whole-GPU VM instances (SSH, Ubuntu, full RTX 4090-class
  card, no timeslicing) and pay by the hour.
- **NodeHive's cut** — the ratified split is **65% to the host / 35% to NodeHive** of billed
  GPU-hours (R-04; the exact number stays founder-gated until pricing sign-off, gate B1).

The locked product posture (product vision lock, 2026-07): honest best-effort security —
encrypted disks + periodic checkpoints + resume-on-another-host + host attestation, with an
honestly stated ceiling (a skilled host can inspect a running VM; we say so everywhere).

**"Production" has two distinct finish lines:**

- **P1 — First paying customer** (V1 launch): one curated Linux host, manual billing allowed.
- **P2 — Market-ready GA** (the full vision): a stranger with a qualifying Windows or Linux
  machine self-enrolls and gets paid; renters are billed automatically; encrypted/checkpointed/
  resumable/attested instances; pen-tested; scale-drilled.

---

## 2. Software requirements → where each one stands

### A. Core platform (the spine)

| Requirement | Status |
|---|---|
| Control-plane monolith: auth (argon2id, sessions, API keys, email verify), instance FSM, scheduler with placement/quota/disk budget, command queue, sweepers, event seam | ✅ **DONE** — tested vs real Postgres per merge |
| Host agent (Linux): enroll, heartbeat, CREATE/DELETE/REBOOT pipelines, journal + crash recovery, orphan reconciler with mass-orphan cap, nftables isolation (2-table, H4/H5/H6), WireGuard watch, image sync, installer | ✅ **DONE** |
| Gateway (WireGuard VPS, static DNAT port blocks 20000–59999): auto-peering, session accounting (conntrack-based hours/join/disconnect), generation-gated `/gateway/peers` | ✅ **software COMPLETE + live-proven** 2026-07-12/14 — only needs a gateway VPS provisioned (Hetzner account, 1B.1) to run in production |
| VM stack: domain XML, cloud-init, golden-image **build script** | ✅ done / ⚠️ **no published image artifact yet** (needs build host + R2) |
| Wire contract frozen + mockhived protocol fixture + TE-0 e2e suite in CI | ✅ **DONE** — CI green on main |
| Alerter (edge-triggered events → email, dead-man switch) | ✅ **DONE** |
| Ops: deploy/backup/restore scripts, credit SQL (R-25), runbooks D11–D20 | ✅ **DONE** (unexecuted against real infra) |

### B. Customer-facing surfaces

| Requirement | Status |
|---|---|
| Customer dashboard (§2.8): auth, instances, create+disclosure, SSH/API keys, fingerprints, reboot, typed-confirm delete, admin fleet view, Telemetry KPI panel (sparklines/gauges/animated counts, real data) | ✅ **DONE** — rebuilt 2026-07-28/29 on "The Living Hive" design system (commit `5ce3539`) |
| Marketing site nodehive.io (landing/pricing/hosts/start-hosting/terms, locked honesty copy, publish gates) | ✅ **BUILT** — rebuilt on Living Hive + shared WebGL2 shader layer (`glField`) and native scroll-driven motion, 2026-07-28 — publish blocked on B1/B5 sign-off + Cloudflare account |
| Host app (compatibility-checker SPA, embedded in `nodehive-hostapp`) | ✅ **BUILT** — rebuilt on Living Hive, same design pass |
| Docs site (quickstart, SSH/fingerprints, lifecycle, durability, customer /v1 reference) | ✅ **BUILT** (1A.2) — same deploy gate |
| Copy honesty machinery (banned-claims grep, verbatim locks, /v1 docs-sync) — all in CI | ✅ **DONE** — doc-sync gap (`GET /v1/me` missing from api.md/openapi.yaml) found + fixed 2026-07-29 |

**Frontend design history**: the visual system has iterated several times since 1A.1/1A.2
(blue → "Night Hive" black+amber, rejected as "vibe-coded" → storytelling landing → current
**"The Living Hive" — Clinical Light + amber**, a light theme with one amber accent, plus a
shared hand-rolled WebGL2 shader field and CSS `animation-timeline` scroll motion, applied
across all 3 apps). Contracts (CSP `script-src 'self'`, locked copy, banned-word gates,
hostapp's `<meta name="nh-token">`) held through every iteration. **CORRECTED 2026-08-26**:
`script-src 'self'` held with no exceptions, but `style-src` did not — `site/_headers:5` now
carries `style-src 'self' 'unsafe-inline'`, a deliberate Phase-0 loosening (2026-07-29) so
three.js/GSAP/Lenis can mutate inline styles for the landing flagship's motion stack. Recorded
in the `nh-webgl-graphics`/`nh-scroll-motion` skills, not previously reflected here.

### C. Proof on real substrate (the existential risks)

| Requirement | Status |
|---|---|
| TE-1a: real KVM VM boots + authenticated SSH through the real stack | ✅ **PROVEN** (2026-06-24, WSL2 nh-dev) |
| TE-1b: **GPU passthrough on bare metal** (in-guest `nvidia-smi`) | ❌ **NOT PROVEN** — B3 preflight passed conditionally; needs bare-metal run. Fallback: first curated host does double duty |
| M4A-0: **GeForce DDA on Windows/Hyper-V** — the make-or-break for laptop supply | ❌ **NOT PROVEN** — hardware-gated. Fail ⇒ Windows supply narrows to desktop/pro cards, copy adjusts honestly |

### D. Windows host platform (M4A — required for "gaming laptops and desktops")

| Requirement | Status |
|---|---|
| GPU detection + host qualification tooling (gpudetect, hostcheck) — cross-compiles for Windows in CI | ✅ **DONE** |
| Desktop host app shell (nodehive-hostapp, pure-Go local-web) | ✅ **built + ran live** 2026-07-04 (shell only) |
| M4A-1 Windows agent core (service shell, DPAPI store, wire-identical enroll/heartbeat) | ✅ **DONE + live-proven** 2026-07-10 (real laptop enrolled: DRAINING, heartbeats, GTX 1050 registered, honest preflight blockers, DPAPI resume across restart) |
| M4A-2 VM lifecycle on Hyper-V (hvshim, winnet, wgwin) | 🟡 **exec layer built + fixture-tested, not hardware-proven** — `hvshim.Exec`/`winnet.Exec` (`//go:build windows`) now implement `pipeline.Virt`/`reconciler.Virt` and `pipeline.Net`/`reconciler.NetManager` for real (New-VM/Set-VMProcessor/New-VHD differencing disks, IMAPI2FS-built cloud-init seed ISOs, portproxy DNAT with WG-IP resolution + diff-based reconcile), wired into `agent_windows.go` in place of the old `winVirtStub`/`winNetStub`; `stubs_windows.go` now only stubs `winProbeStub` (SSH-ready wait). All fixture-tested against a fake `run.Runner` (15 new tests, all green) — no live Hyper-V run yet, still blocked on M4A-0 hardware |
| M4A-3 self-serve host backend (`/v1/hosts`, device auth, review queue) — shared with Linux self-serve | ✅ **DONE** 2026-07-10 (self-serve enroll + quota + structural approval gate + RFC-8628 device auth + /activate; e2e-proven incl. serving a real instance) |
| M4A-4 full onboarding/monitor desktop app · M4A-5 signed self-update + Windows go-live gate | 🟡 **M4A-4 substantially BUILT, unproven/unshipped** — `desktop/nodehive-host/` is committed (39 tracked files, `4c73f66`): onboarding flow, thermal auto-shutoff with hysteresis, tray icon, agent supervisor, auto-updater, `electron-builder.yml` with signing hooks + R2 publish. Builds; never signed or shipped (blocked on the code-signing cert, §G). **CORRECTED 2026-08-26** — this row previously read "❌ NOT BUILT", which was wrong; see `hive/agents/kelly-mt8zgjou/state-of-nodehive.md` D3. M4A-5 (signed self-update + Windows go-live gate) is still genuinely not built. |

### E. Security & resilience completion (Track S — the "honest best-effort security" promise)

| Requirement | Status |
|---|---|
| Guest-disk encryption (renter-key) | ✅ **built + default-ON** 2026-07-10 (100 GB data volume; budget-accounted per instance; dashboard copy; escrow tier designed in escrow-tier.md) |
| Resume placement (PlaceResume/CompatClass in scheduler) | ✅ **built** |
| Encrypted checkpoint shuttle (guest → R2 on cadence) | ✅ **built** 2026-07-09 (`nodehive-checkpoint`: tar→age→rclone, keep-last-K; save/prune/restore container-proven; live R2 waits on creds) |
| Resume orchestration (host-loss → re-place → restore → notify) | ✅ **built** 2026-07-09 (`NH_RESUME_AFTER_S` flag, default off; TE-0 e2e green: host dies → re-placed on compat host → RUNNING, renter mailed) |
| Host attestation + reputation + quarantine/payout-hold | ✅ **built** 2026-07-09 (measured-config heartbeat report, approved_agents allowlist, alerter quarantine + payout-hold + reputation; e2e-proven wire hop) |
| Trusted tier (attested-host scheduling constraint, premium row) | ✅ **built** 2026-07-09 (`trusted` create option + scheduler constraint; premium pricing row stays founder-gated B1) |

### F. Money (the marketplace actually moving money)

| Requirement | Status |
|---|---|
| Billing events seam + manual credit SQL | ✅ **DONE** (every state change emits an event in-tx) |
| Automated metering → invoices, prepaid credits, spend caps, shadow-billing | ✅ **BUILT** 2026-07-11 (weekly usage_lines + invoices + prepaid credits + spend-cap enforcement, all from the events ledger; NH_BILLING_SHADOW). **CORRECTED 2026-08-26**: metering/invoicing math is real and produces a number, but "charge integration is the only remainder" understated the gap — **there is no inbound payment code at all**. A repo-wide grep for a payment processor returns exactly two hits, both a label-only string enum (`"razorpayx"\|"wise"\|"mor"\|"manual"` at `billingapi.go:143`) on a *payout* account, not a charge path. No card capture, no charge endpoint, no top-up flow, no webhook. Customer credits today are granted only by the founder running SQL by hand (`ops/sql/credit.sql`). Blocked on the India entity + a rail decision (`hive/agents/kelly-mt8zgjou/state-of-nodehive.md` §3a, §5.1-2) before this can even start. |
| Host payouts: rails selection (RazorpayX / Wise / MoR — India entity, R-42), KYC, weekly payout job | 🟡 **payout backend BUILT** 2026-07-11 (weekly payout records from host_earnings, 65% split, attestation HELD, payout_accounts rails-agnostic, admin mark-paid); **rails processor integration + KYC still open** (R-42) |
| Earnings surface, availability windows, dynamic multi-class catalog, trust & safety tooling | 🟡 **earnings + availability windows + dynamic catalog BUILT** 2026-07-11; T&S self-serve approval-queue/quota done (M4A-3), abuse tooling + Stripe Radar remain |

### G. Non-software gates (founder-ops — not code, but production blocks on them)

| Item | Status |
|---|---|
| Accounts: Hetzner, Cloudflare/R2, SES production, UptimeRobot, offline keystore | ❌ open (1B.1) |
| Real deploy: gateway + control-plane VPS, staging then prod | ❌ open (1B.2) |
| Golden image published to R2 + smoke-boot | ❌ open (1B.3) |
| First curated host recruited + through the Host Go-Live Gate | ❌ open (1B.5) |
| Pricing sign-off (B1) + final ToS/AUP (B5) — publish gates are already mechanized in the repo | ❌ open (1B.6) |
| India entity registration (prerequisite for payment rails) | ❌ open |
| Hardware for TE-1b (bare-metal Linux box) and M4A-0 (Windows box with a passable GPU) | ❌ open |
| Code-signing certificate for the Electron host app (`desktop/nodehive-host`) — unsigned installers trip SmartScreen | ❌ open |

---

## 3. How far are we?

### Distance to P1 — first paying customer

**Software: ~95% done.** Everything a paying customer touches exists and is CI-tested:
API, scheduler, agent, dashboard, site, docs, honesty gates. Remaining software is one small
item — **1A.3 Go-Live Gate polish [S]** (run the non-GPU gate rows in staging, alert-path green).

**The critical path is no longer code.** It is founder-ops 1B, in order: accounts → real
deploy → golden image on R2 → TE-1b attempt → first curated host through the gate → pricing/ToS
sign-off → flip the publish gates. That is roughly **2–4 weeks of founder time plus host
recruitment**, and one hardware proof (TE-1b, with the curated host as the sanctioned fallback).

### Distance to P2 — the full locked vision (market-ready GA)

Remaining phases and their ratified effort keys ([S] ≤1wk · [M] 1–3wk · [L] 3–6wk, one
founder + agents, tracks run in parallel):

| Phase | Content | Remaining effort |
|---|---|---|
| 2 — Track S | **COMPLETE 2026-07-10** — shuttle, resume, attestation, Trusted tier, encryption-ON, e2e proof (TE-0 control-plane loop + datapath-drill.sh on real LUKS/age) | 0 — full-KVM drill re-run rides 1B.3 |
| 3 — Windows supply | M4A-1 core [M] (start now) → M4A-2 lifecycle [L] → self-serve backend [M] → desktop app [L] → updates/gate [M]; M4A-0 spike gates only the GPU half | 2×[L] + 3×[M] + hardware spike |
| 4 — Marketplace | billing automation [L], payouts [M] (rails decision first), earnings [M], availability [M], dynamic catalog [M], T&S [M] | 1×[L] + 5×[M] |
| 5 — GA hardening | pen test, status page, roles, scale drills, Linux auto-update, OpenAPI | 2×[M] + 4×[S] |

**CORRECTED 2026-08-26**: Phase 4 previously also listed "Linux self-serve [S]" as remaining
effort (+1×[S] on top of the row above) — it already shipped in commit `08afa12`
(`agent/installer/selfserve-install.sh`) and is removed from the remaining-work row above.

Reading that honestly: **the platform spine and the entire Linux V1 surface are built (~40–50%
of the total software by effort); the remaining half is Windows supply, the security-promise
completion, and money automation** — realistically **4–6 months of parallel-track work** after
launch, with two hardware verdicts (TE-1b, GeForce-DDA) able to reshape but not kill the plan
(both have ratified fallbacks).

### The three things that most move the needle right now

1. **Founder-ops 1B.1–1B.3** (accounts, deploy, image) — nothing else can reach production
   without them, and none of it is code.
2. **Hardware for the two spikes** — TE-1b (Linux GPU passthrough) and M4A-0 (GeForce DDA);
   both verdicts gate copy and supply claims, so earlier is cheaper.
3. **Parallel agent tracks that need no hardware:** 1A.3, Track S 2.1–2.2, and M4A-1 — all
   startable today.
