# NodeHive — PRD v2 (Market-Ready Product Requirements)

Date: 2026-07-06. Owner: CTO. Status: **RATIFIED (founder, 2026-07-06 — PM_DECISIONS R-40..R-44)**.
Δ1–Δ10 binding for GA; Q1–Q4 confirmed as recommended; Q5 = India entity (Stripe Connect
withdrawn, see HOST-5); Q6 = parallel tracks, Phase-1 priority.

**Precedence.** Truth chain: `UNIFIED_DESIGN.md` (frozen V1 spine: wire contract, FSM, two-nft-table
isolation, honesty posture) → `PM_DECISIONS.md` → `execution/marketplace-security-resilience.md`
(founder-locked 2026-07-06 marketplace direction) → **this document** → execution plans. This PRD
does NOT change the instance FSM, the `/agent/*` contract, or the isolation model. Every place it
extends or supersedes prior text carries an explicit **Δ-number** so nothing changes silently.
Where a Δ conflicts with a prior V1 "OUT" ruling, the Δ wins *for the market-ready product*; the V1
launch scope (§9 Phase 1) still honors the original OUT list.

---

## 1. Product vision (locked 2026-07-06, restated)

NodeHive is a **two-sided consumer GPU marketplace**:

- **Supply (hosts):** ordinary people with a decent GPU — desktops *and* gaming laptops, Linux *and*
  Windows — run an app that carves their GPU into a fully isolated VM and rents it out for money.
- **Demand (renters):** individuals and startups rent that VM over SSH, like a barebones EC2 GPU
  box, at consumer-hardware prices.

**Positioning:** the honest, safe way to rent a stranger's GPU. Differentiators, in order:
1. **Honest security** — genuine best-effort defense in depth (encrypted disks with keys the host
   can't read, attestation, KYC) with one printed ceiling: live-memory introspection by a
   determined host is possible on consumer hardware; the Trusted tier is the answer for workloads
   that can't accept that.
2. **Resilience on flaky hardware** — periodic encrypted checkpoints + resume-on-equivalent-host,
   so consumer host churn costs a renter at most one interval, not their job.
3. **Radically low friction for supply** — a desktop app, one guided firmware toggle at most, and
   money shows up.

## 2. Users and jobs-to-be-done

| User | Job | Success looks like |
|---|---|---|
| **Renter — ML hobbyist / indie researcher** | fine-tune / batch-train on a 4090-class GPU without cloud pricing | signup→SSH ≤ 10 min; job survives host loss via checkpoint resume; bill is predictable |
| **Renter — small startup** | burst capacity for experiments; some data sensitivity | Trusted-tier routing; API + keys; usable invoices |
| **Host — gamer with idle hours** | passive income from an existing rig | install app → qualify → earn; payouts arrive; machine stays usable and safe |
| **Host — small rig owner (1–4 GPUs)** | monetize dedicated hardware | multi-GPU enrollment, uptime-based reputation → better fill rate |
| **Operator (us)** | run the exchange without being able to read customer data | zero-knowledge default; alerting; abuse tooling; unit economics positive per instance-hour |

## 3. Requirements — renter side

R-numbered requirements are MUST for market-ready (GA) unless marked (SHOULD)/(LATER).

- **REN-1** Instance lifecycle CREATE / DELETE / hard-REBOOT with the frozen FSM and honest
  timing budgets (unchanged from V1).
- **REN-2 (Δ1 — dashboard is a product surface, not an afterthought).** Web dashboard per
  UNIFIED §2.8 (server-rendered, same-origin) **plus**: checkpoint status/cadence panel, data-volume
  (encryption) status, resume history, and a billing page (current usage, next invoice). The V1 cut
  list dropped earnings/billing UI; a marketplace cannot.
- **REN-3 (Δ2 — encryption is the default sell).** Encrypted data volume ON by default at GA
  (renter-supplied passphrase, zero-knowledge; the current default-off flag is a rollout gate, not
  the end state). Opt-in **escrow tier** for unattended auto-resume (platform can decrypt at rest —
  printed tradeoff; answers addendum Q1 as *tiered, escrow default for resume-enabled instances,
  zero-knowledge default otherwise*).
- **REN-4** Encrypted checkpoint shuttle: guest-side agent encrypts a designated volume and ships
  to R2 on a tunable cadence (default **30 min**; renter-adjustable 10–120; snapshot storage billed
  at cost + margin — answers Q2). Retain last **K=5**. Batch-only honesty copy verbatim from the
  addendum §4.3.
- **REN-5** Resume orchestration: on host loss, re-place via `PlaceResume` (built) on a
  CompatClass-matched host, restore last snapshot, re-issue SSH; renter notified by email +
  dashboard banner. Target: resume offer ≤ 10 min after host declared lost, when compatible
  capacity exists (never promised as guaranteed).
- **REN-6 (Δ3 — instance catalog generalizes).** Dynamic instance-type catalog derived from
  qualified hardware classes (`gpudetect` verdicts feed class assignment), replacing the single
  hard-coded `rtx4090.1x` row. Classes remain platform-defined and coarse (e.g. `rtx4090.1x`,
  `rtx4080.1x`, `rtx4070m.1x`); hosts never invent shapes. Pricing per class, platform-set (see §5).
- **REN-7** Trusted tier: scheduler constraint routing to attested + high-reputation hosts;
  priced at a premium; the printed answer to the honest ceiling.
- **REN-8 (SHOULD)** Prometheus-style per-instance basic metrics (GPU util/RAM) surfaced read-only
  on the dashboard — sourced host-side, clearly labeled "reported by host."
- **REN-9** API parity for everything the dashboard can do (already the pattern); OpenAPI spec at
  GA (reverses the V1 "no OpenAPI" cut — Δ4).

## 4. Requirements — host side

- **HOST-1** Self-serve enrollment on **both OSes**: Windows desktop app (M4A-4) and a Linux
  CLI/one-line installer flow, both driving the same new account-scoped control-plane endpoints
  (`hosts.account_id`, `POST/GET/DELETE /v1/hosts`, device-auth) per M4A §1c. Admin-created hosts
  remain for curated onboarding.
- **HOST-2** Qualification is per-device and software-checked: `gpudetect`/`winpreflight` (Windows)
  and the preflight/installer gates (Linux) produce **READY / NEEDS_SETUP (with the exact guided
  fix) / REJECT (with the honest reason)**. At most one guided firmware toggle (M4A Option B).
- **HOST-3 (Δ5 — availability windows are a core requirement, not an edge case).** Hosts declare
  availability (always-on, scheduled hours, or manual toggle). The scheduler treats a host outside
  its window as DRAINING-equivalent; renters see expected availability before placement;
  checkpoint cadence auto-tightens ahead of a scheduled window close. Laptops-as-supply is locked;
  laptops sleep — the product must model it rather than treat every disappearance as an incident.
- **HOST-4** Earnings: dashboard/app shows accrued earnings per instance-hour, pending payout,
  payout history. (Reverses the V1 "no earnings endpoint" cut — Δ6.)
- **HOST-5 (amended per R-42, India entity)** Payouts: rails selection is an open Phase-4 task —
  candidates RazorpayX payouts (domestic hosts), Wise Business (international hosts), and a
  merchant-of-record (e.g. Paddle) for renter billing; Stripe Connect Express is withdrawn (India
  is not a supported Connect platform country). Host KYC therefore needs its own mechanism (rail
  KYC where available, else document-verification service). Weekly payout cycle; payout hold on
  attestation failure or abuse investigation (Q3: **quarantine + payout hold first, de-list on
  confirmation** — confirmed R-41).
- **HOST-6** Attestation + reputation: agent signs a measured config (binary sha, nft tables
  present, isolation flags) in the heartbeat; control plane scores uptime, churn, gate results,
  attestation continuity. Reputation gates Trusted-tier membership and placement ranking.
- **HOST-7** Host protections restated as product copy: locked VM, no LAN/file access, no spam
  from their IP (H4/H5/H6 + port-25 block, built), and **renter abuse lands on us, not them**
  (gateway attribution + our AUP enforcement).
- **HOST-8 (SHOULD)** Agent auto-update (Windows: signed shadow-swap per M4A; Linux: same
  manifest mechanism) — a consumer fleet cannot be hand-updated. (Reverses V1 "no agent
  auto-update" — Δ7.)

## 5. Requirements — platform / business

- **BIZ-1 (Δ8 — billing automation is IN for GA).** Metered billing from the existing events seam
  (`instance.running` → `instance.deleting`), Stripe subscriptions/invoices, prepaid credit
  option, spend caps. Unreachable-host windows auto-credited **by code** at GA (the R-25 manual
  SQL remains the audit source; "credited on your weekly statement" copy stays until the code
  path is proven, then may say "automatically").
- **BIZ-2** Unit economics: per-class price − host split (candidate 65%) − checkpoint storage −
  gateway egress ≥ target margin; a pricing worksheet is a launch artifact. Platform sets prices;
  no host-set pricing / no auctions at GA (LATER).
- **BIZ-3** Trust & safety: AUP + automated abuse intake (abuse@ + gateway attribution runbook),
  kill-switch runbook (exists), payment-fraud controls (Stripe Radar, quota ramp: new accounts
  quota 1 → raised by payment history), DMCA/illegal-content response process.
- **BIZ-4** Legal at GA: ToS, AUP, Privacy (GDPR deletion path: account delete → instance purge +
  30-day log expiry already bounded), Host Agreement (electronic acceptance in-app), tax handling
  via Stripe Tax.
- **BIZ-5** Support: shared inbox + a public status page (reverses V1 status-page cut — Δ9) +
  documented SLOs (detection budgets already honest in UNIFIED §2.12).
- **BIZ-6** Observability beyond founder-email: alert routing (email → paging service), fleet
  dashboard (the admin surface grows fleet health graphs), weekly ops report query pack.
- **BIZ-7 (Δ10)** Multi-admin: at least role-split admin accounts (support-read vs ops-write)
  before GA; single-founder-as-pager is a V1 acceptance, not a GA posture.

## 6. Security requirements (consolidated from the addendum — unchanged, now normative)

The six layers L1–L6 of `marketplace-security-resilience.md` §2 are the security requirements of
record. GA gate: L1–L5 shipped; L6 (Trusted tier) shipped at least as an allowlist implementation.
The honest ceiling (§2.1) appears verbatim on the pricing page and in the disclosure checkbox.
Threats T1–T7 map to layers as tabled there. Additional GA items:

- **SEC-1** Third-party penetration test of gateway + control plane + one host profile before GA.
- **SEC-2** Secrets custody: offline keystore drill executed (exists as design; must be drilled).
- **SEC-3** Supply chain: signed agent binaries both OSes (sha256 exists; add Authenticode/cosign).

## 7. Non-goals (unchanged unless Δ-numbered above)

Live migration/zero-loss failover · confidential-computing promises on consumer GPUs ·
host-set pricing & auctions · multi-GPU single instances · distributed block storage ·
Windows *guests* · permissionless supply (KYC always) · GPU sharing/slicing (whole-GPU only).

## 8. Success metrics (new — the PRD previously had none)

| Metric | Target at GA+90d |
|---|---|
| Supply funnel: app installs → READY verdicts → enrolled → first-earning | ≥ 25% install→enrolled on READY hardware |
| Demand: signup → first SSH ≤ 10 min (existing budget) | p75 compliance ≥ 95% |
| Reliability: instance-hours lost to host churn, net of resume | ≤ 1% of billed hours |
| Resume: % of host-loss events with successful resume ≤ 10 min (when capacity exists) | ≥ 80% |
| Trust: attestation-passing heartbeats fleet-wide | ≥ 99% |
| Business: gross margin per instance-hour after host split + infra | ≥ 20% |
| Ops: pages per week reaching a human | ≤ 3 sustained |

## 9. Release train (summary — full plan in `execution/master-plan-market-ready.md`)

- **Phase 1 — V1 Linux launch (curated).** Original UNIFIED scope, original OUT list intact.
  Exit: first paying customer on a curated Linux host.
- **Phase 2 — Resilience & security completion.** Track S #2/#4/#5/#6 (checkpoints, resume,
  attestation, Trusted tier); encryption default-on.
- **Phase 3 — Windows supply.** M4A-0→5 to a Windows host serving real whole-GPU instances.
- **Phase 4 — Marketplace productization.** Self-serve both OSes, billing + payouts, earnings,
  availability windows, dynamic catalog, trust & safety.
- **Phase 5 — GA hardening.** Pen test, auto-update, status page, multi-admin, scale drills.

## 10. Founder questions — RESOLVED 2026-07-06 (PM_DECISIONS R-40..R-44)

- **Q1–Q4: confirmed as recommended** (R-41): tiered escrow; 30-min default cadence, tunable
  10–120, storage billed; quarantine + payout hold; Trusted tier = attested consumer hosts.
- **Q5: India entity** (R-42): Stripe Connect withdrawn; payout/billing rails are an open Phase-4
  selection (RazorpayX / Wise / merchant-of-record candidates); entity registration joins the
  founder blocker list.
- **Q6: parallel tracks, Phase-1 priority on founder time** (R-43).
- **New open item (R-44):** GitHub branch protection needs a paid plan on the private repo;
  compensating control = CI on push-to-main until resolved.

## Δ register (every deviation from the prior chain, one line each)

| Δ | Changes | Prior ruling |
|---|---|---|
| Δ1 | Dashboard grows billing/checkpoint/resume panels | §2.8 minimal scope |
| Δ2 | Encryption default-ON at GA; escrow tier for auto-resume | addendum default-off |
| Δ3 | Dynamic instance catalog from qualified classes | R-06 single seed row |
| Δ4 | OpenAPI at GA | V1 cut |
| Δ5 | Host availability windows are first-class | 24/7 power commitment assumption |
| Δ6 | Earnings endpoint + UI | R-27 seam-only |
| Δ7 | Agent auto-update both OSes | V1 cut |
| Δ8 | Automated billing, credits-by-code | R-25 manual posture |
| Δ9 | Public status page | R-26 cut |
| Δ10 | Multi-admin roles | single-admin acceptance |
