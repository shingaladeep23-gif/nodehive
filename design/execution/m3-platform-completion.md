# M3 — Platform Completion Sprint (BINDING)

Date: 2026-06-13. Owner: CTO / EM. Precedence: UNIFIED_DESIGN → PM_DECISIONS → IMPLEMENTATION_PLAN
→ this plan. Context: VM provisioning path accepted + validated (TE-1a software path proven in
WSL2; production hardening done). B3 (FX705DD GPU feasibility) is **founder-blocked** (no USB).

**Objective.** Advance NodeHive toward launch on work that reduces launch risk AND stays valuable
whether the FX705DD passes or fails B3. **Forbidden:** GPU-passthrough work that depends on B3,
Windows native host support, billing, marketplace, landing pages, growth.

**Guiding principle.** Everything except the in-guest `nvidia-smi` step is B3-independent: the
gateway, WireGuard, enrollment, scheduler, deploy, backups, reliability, and ops tooling are
identical whether the first GPU host is the laptop (TE-1b) or a curated RTX box (TE-2). Build all
of it now; the GPU step slots in last.

## Workstreams (parallelizable; one owner per directory)

### WS-2+3 — Gateway + WireGuard infrastructure  [P0, IN PROGRESS]
- **Objective:** `provision-gateway.sh` (T22) — a fresh Ubuntu VPS → working WG hub
  (10.77.0.1/24, :51820, MTU 1380) + static nft per §5.3 (`iif <pub>` accept 20000–59999, wg0
  new-conn drop, MSS clamp, masquerade, admin-allowlisted :22), ulogd2 30-day conn logging +
  dead-man timer; repo-mirrored config with `__FROM_OFFLINE_KEYSTORE__` (R-38). Plus `add-host.sh`
  to append a host `[Peer]` + ranged DNAT (repo-first, §3.4 step 6).
- **Dependencies:** none (B6 key custody is a placeholder). Validatable in WSL2 (host+gateway distros).
- **Acceptance:** fresh box → gateway < 30 min from repo; nft counters increment on a DNAT probe;
  customer SSH traverses gateway→WG→host→guest:22 (validated in WSL2 Phase 2, B3-independent).
- **Tests:** `gateway.nft` golden/structural test; WSL2 two-distro SSH-through-gateway e2e.
- **Deliverables:** `ops/gateway/{provision-gateway.sh, gateway.nft, wg0.conf.tmpl, add-host.sh, timers/*}`.

### WS-1 — Control-plane VPS deployment path  [P0]
- **Objective:** systemd unit for `nodehive-api`; `/opt/nodehive/releases/<sha>` + `current`
  symlink; <60 s rollback flip; Caddy single-origin TLS reverse proxy; `deploy.sh`.
- **Dependencies:** none. **Acceptance:** `GET https://.../healthz` 200; rollback flip < 60 s;
  staging mirrors prod layout. **Tests:** deploy.sh dry-run; rollback-flip timing check.
- **Deliverables:** `ops/deploy/{nodehive-api.service, deploy.sh, Caddyfile, README}`.

### WS-8 — Reliability improvements  [P1]
- **Objective:** B3-independent chaos/resilience tests: CP-7 (CP-outage / data-path independence),
  R1 stale-DB e2e, neighbor-survives-churn, sweeper clock-skew rows, command-lifecycle idempotency,
  alert-path (gated on the alerter, WS-5). **Dependencies:** mockhived + harness (exist); alerter (WS-5).
- **Acceptance:** each row binary-pass in CI; gaps closed vs the existing TE-0 suite.
- **Tests:** these ARE the tests. **Deliverables:** `qa/e2e/*_test.go`, `qa/chaos/*` specs.

### WS-9 — Operational tooling  [P1]
- **Objective:** backup pipeline (T25: pg_dump→integrity→age-encrypt→R2→prune) + D17 restore
  runbook; R-25 founder credit SQL; runbooks D11–D20 (onboarding/offboarding/incident/image-release/
  restore/credit/abuse-kill/password-reset). **Dependencies:** schema (exists); R2 (B4, scripts authorable now).
- **Acceptance:** one scratch restore by the runbook; credit SQL runs against seeded events with a
  forced unreachable window, output hand-verified. **Tests:** restore drill; credit-SQL fixture test.
- **Deliverables:** `ops/backup/*`, `ops/runbooks/*.md`, `ops/sql/credit.sql`.

### WS-5 — Scheduler completion + alerter  [P2]
- **Objective:** finish the deferred alerter (T12b: 1-min cycle, R3 triggers, SES seam, healthchecks
  dead-man); confirm `available_count` formula (Backend Q3). **Dependencies:** sweeper/scheduler (exist).
- **Acceptance:** injected drift → outbound email artifact (feeds WS-8 alert-path); dead-man pings.
- **Tests:** alerter unit + alert-path e2e. **Deliverables:** `controlplane/internal/alerter/*`.

### WS-6 — Release-gate completion (non-GPU)  [P2]
- **Objective:** scripted Go-Live Gate non-GPU rows (J01 golden path, J05 reboot, J08 fingerprints,
  J10 power-cycle) + image TESTING→CURRENT founder flow; GPU rows (J09 isolation, GPU-reset, burn-in)
  explicitly **B3/TE-2-gated, excluded**. **Dependencies:** TE-0 harness. **Acceptance:** gate script
  runs the non-GPU rows green in check mode. **Deliverables:** `qa/gate/go-live-gate.sh` (+ docs).

### WS-4 — Host enrollment hardening  [P2]
- **Objective:** harden the §3.4 enrollment edges: wg_pubkey echo vs installer output (R-21),
  72 h token TTL + single-use burn, 401-halt pairing, preflight surfacing, re-enroll path. Mostly
  verification + small fixes. **Acceptance:** enrollment journey rows green (mockhived + real agent).
- **Tests:** register/enroll e2e cases. **Deliverables:** test additions + any small agent/CP fixes.

### WS-7 — TE-2 preparation (GPU-host-independent)  [P3]
- **Objective:** curated-host onboarding runbook (curation → admin/hosts → acceptance email →
  installer → DRAINING → gateway peer → smoke → gate → ONLINE), qualification checklist tooling
  (non-GPU rows). GPU rows marked B3/TE-2-gated. **Deliverables:** `ops/runbooks/host-onboarding.md`.

## Priority / order
P0: WS-2+3 gateway (in progress) → WS-1 CP deploy. P1: WS-8 reliability, WS-9 backup/credit/runbooks.
P2: WS-5 alerter (unblocks WS-8 alert-path), WS-6 gate scripts, WS-4 enrollment. P3: WS-7 TE-2 docs.

Rationale: the gateway+WG path is the single largest *unproven* launch-risk surface that needs no
GPU; CP deploy + backups are launch gates; reliability + alerter convert "works once" into "safe to
run." All land value regardless of B3.

## Execution state
- [ ] WS-2+3 gateway artifacts + WSL2 SSH-through-gateway validation  ← STARTING
- [ ] WS-1 CP deploy  · [ ] WS-8 reliability  · [ ] WS-9 ops  · [ ] WS-5 alerter  · [ ] WS-6 gate
- [ ] WS-4 enrollment  · [ ] WS-7 TE-2 docs
