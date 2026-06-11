# Infrastructure Team — Code Plan (T06, T22–T26, runbooks D11–D20, R-25 SQL)

Status: execution plan against FROZEN architecture. Sources: UNIFIED_DESIGN §2.5/§2.7/§2.11/§2.12/§5.3/§5.6/§6, IMPLEMENTATION_PLAN T06/T22–T26 + §3/§4 Lane F, EXECUTION_CONTEXT audit corrections #4/#5, PM rulings R-21/R-25/R-26/R-29/R-35/R-36/R-37/R-38.
Owned directories: `/ops`, `/.github` (CI YAML is Infrastructure-owned; other teams contribute job snippets via PR to us — EXECUTION_CONTEXT shared-surface rules).

## 1. File tree

```
/.github/
  CODEOWNERS                          # directory→team review map per ownership table
  pull_request_template.md            # checklist incl. same-PR docs-sync + wire-change tax (content from Docs/T17, file owned here)
  workflows/
    pr.yml                            # PR gate: fmt/vet/unit, secret grep, migrations-on-scratch-PG, forbidden-words, Tier-A mockhived RUNNING (§2.11)
    merge.yml                         # main merge: versioned artifacts (git describe) + sha256 publish + staging auto-deploy + smoke (§2.11)
    prod-deploy.yml                   # workflow_dispatch, protected env "production", required reviewer (R-36/R-37)
    staging-nightly.yml               # nightly full-path check; pings healthchecks (silence>3d alert lives there, R-36)
/ops/
  README.md                           # D11 runbook index (internal only — never on docs site, audit #6)
  secrets.md                          # R-38 secrets-home table mirror (0600 box / offline keystore / GH Actions secrets)
  ci/
    secret-patterns.txt               # secret-grep patterns consumed by pr.yml
    check-secrets.sh                  # grep wrapper, exits non-zero on hit
  provision/
    provision-gateway.sh              # T22: fresh CX22 → working gateway < 30 min (§2.5)
    provision-controlplane.sh         # T23: CX32 — Caddy/TLS/HSTS→unix socket, PG16 localhost, systemd units
    provision-staging.sh              # T23: staging CX22, CP+gateway co-resident (§2.11)
    dns-records.md                    # api/gw/images/docs + apex records of record
  gateway/
    nftables.conf                     # §5.3 ruleset verbatim, repo-mirrored
    wg0.conf.tmpl                     # PrivateKey = __FROM_OFFLINE_KEYSTORE__ placeholder (R-38)
    ulogd2.conf                       # new-conn logging on 20000–59999
    nodehive-gwlog-retention.{service,timer}   # daily 30-day delete (§2.5)
    nodehive-gwping.{service,timer}            # 5-min healthchecks dead-man, outbound curl only
    add-host-peer.sh                  # repo-first [Peer]+ranged-DNAT append + wg syncconf/nft reload (consumed by T41/T35)
    remove-host-peer.sh               # R-21 retirement removal
  controlplane/
    Caddyfile                         # 443/TLS/HSTS → unix socket, single origin api.nodehive.io (R-29)
    nodehive-api.service              # systemd unit, WorkingDirectory=/opt/nodehive/current
  deploy/
    deploy.sh                         # releases/<sha> layout + current symlink + restart
    rollback.sh                       # symlink flip + restart < 60 s
    verify-artifact.sh                # sha256 sidecar verification (shared logic with agent installer's check, R-37)
    smoke.sh                          # staging smoke: healthz, mockhived RUNNING loop, signup-verification-email row (audit #5)
  backup/
    nodehive-backup.sh                # pg_dump -Fc → pg_restore --list gate → age → rclone → hc ping → prune (§2.7)
    nodehive-backup.{service,timer}   # hourly
    restore-scratch.sh                # scripted half of D17 (DB-only restore; journal replay is runbook-manual)
  monitoring/
    checks.md                         # UptimeRobot + healthchecks.io inventory w/ budgets + $/mo table (§2.12, ≤$35)
    verify-alerts.sh                  # forced-test driver: stop timer / wedge alerter / kill healthz, assert founder delivery
  runbooks/
    D12-incident-response.md … D20-curation-burnin.md   # D12,D13,D14,D15,D16,D17,D18,D19,D20 (D11 = README.md)
    credit-query.sql                  # R-25 founder credit SQL (documented, no endpoint, no automation)
```

## 2. Module specs

**ci/pr.yml + merge.yml + prod-deploy.yml (§2.11, R-36/R-37).** Jobs (names are contract): `fmt-vet-unit` (Go, /controlplane + /agent + /mockhived), `migrations-scratch-pg` (postgres:16 service container — tooling, allowed per R-36e; applies /migrations in order, runs Backend's constraint tests), `secret-grep`, `forbidden-words` (invokes Docs-owned script with allowlist marker, R-26/R-39; skeleton job lands with T06 per audit #7, before any copy exists), `tier-a-mockhived` (TE-0 RUNNING row, merge-blocking, added when T15 lands). merge.yml: `build-artifacts` emits `nodehive-api_<gitdescribe>.tar.gz`, `nodehived_<gitdescribe>` + `.sha256` sidecars as the published artifact format (Host Agent installer verifies, R-37); `deploy-staging` (forced-command SSH key) then `smoke`. prod-deploy.yml: environment `production` with required reviewer; no other path to the prod key. Invariants: prod deploy impossible without approval; red PR check blocks merge (branch protection); sha256 published for every artifact. Errors: any job failure = red; smoke failure does NOT auto-rollback (founder decision, runbook D12).

**provision-gateway.sh (§2.5, §5.3, R-21/R-38).** Bash, idempotent, args: `<public-if> <admin-allowlist-cidr>`. Installs WG (10.77.0.1/24), writes §5.3 nftables.conf (input policy drop, `iif <pub-if>` qualifier on 20000–59999 accept, wg0 new-conn drop, MSS clamp, masquerade, ulogd2 logging), enables both timers, MTU 1380. Reads private key from stdin/local 0600 file only — never echoed, never in repo (R-38). Invariant: rebuild from repo < 30 min (T22 exit drill). Change rule encoded in D16: repo first, box second; monthly drift diff (`nft list ruleset` vs repo).

**add-host-peer.sh / remove-host-peer.sh (§5.6, R-21).** CLI: `add-host-peer.sh <host-n> <wg-pubkey> <port_block_start>`; derives WG IP `10.77.0.(9+n)` from `port_block_start` per §5.1 (never stored separately), appends `[Peer]` (AllowedIPs that /32 only) + one ranged DNAT rule to the repo copies, then `wg syncconf` + nft reload on the box. Refuses if block not `%1000==0` or outside 20000–59000. remove deletes both at retirement.

**deploy.sh / rollback.sh (§2.11).** `deploy.sh <artifact.tar.gz> <sha>`: verify sidecar → unpack to `/opt/nodehive/releases/<sha>` → run migrations (additive-only; failure aborts before symlink) → flip `current` → restart unit. `rollback.sh <sha>`: flip + restart, no migration reversal (additive-only makes old code safe), measured < 60 s. Invariant: `current` always points at a fully-unpacked release (flip is last).

**backup/nodehive-backup.sh (§2.7).** Pipeline with hard gates: `pg_dump -Fc` → `pg_restore --list` (integrity; abort on fail) → `age -r <founder-pubkey>` → `rclone copyto` R2 `nodehive-backups` (private bucket, separate token) → healthchecks ping → prune 48h/30d/12mo. RPO 1 h. Invariants: age private key never on any VPS (R-38); ping fires only after successful upload (missed ping = real failure). D17 documents the load-bearing restore order: restore DB → do NOT start API → journal-replay from agents (full CREATE payloads, R-35) → verify journal live set == restored non-terminal set → start API → watch reconcile for zero `orphan-cleaned`.

**deploy/smoke.sh (§2.11 + audit #5).** Rows: `GET /healthz` 200 `{status,db}`; mockhived-driven REQUESTED→RUNNING on staging; **staging signup-verification-email row** — scripted signup with a test mailbox, assert the real SES verification mail arrives < 5 min (closes audit TD-1; SES production access from T26/B4).

**monitoring/checks.md + verify-alerts.sh (§2.12, R-36).** Inventory: UptimeRobot paid 1-min — `/healthz` (PAGE on 2 consecutive fails), TLS expiry; healthchecks.io — backup ping, gateway dead-man (PAGE > 10 min), gw log-retention, **alerter dead-man**, staging-nightly (silence > 3 days alerts), drill reminders. verify-alerts.sh forces each: stop backup timer, pause alerter loop (wedge), drop healthz; asserts founder email/phone delivery within the stated detection budget. Budget table proves ≤ $35/mo (≈ $28.50).

**runbooks/credit-query.sql (R-25).** One documented SQL file over `events` + `instances` (§6): computes per-host unreachable windows intersected with instance lifetimes (`instance.running` → `instance.deleting`/`destroyed_at`), output = account, instance, unreachable hours for the statement week. No endpoint, no automation; the word "automatically" never appears in any surface (T18 grep enforces). **Data-source question raised below** (heartbeat history).

**Runbooks D11–D20 (audit #4; sources per docs-lead.md table).** D11 index; D12 incident response; D13 onboarding (D9 link + `nh_enroll_`/72 h copy, R-26); D14 offboarding (incl. remove-host-peer + R-21 reminder); D15 image release (canary → CURRENT-flip-LAST, §2.7); D16 gateway rebuild (verbatim from networking runbook); D17 backup/restore + drill log; D18 token/secrets (enroll reissue, revoke, manual password reset checklist for Backend's flow); D19 launch security checklist (verbatim from security.md); D20 curation call + burn-in. Plus account-disable/abuse-kill procedure (`disabled_at`, audit M-1) — filed under D12.

## 3. Interfaces

**Exposed:**
- CI job names/statuses above (consumed by every team via branch protection); teams add job snippets by PR to `.github/` with us as reviewer.
- Artifact format: `<name>_<git-describe>.tar.gz|binary` + `.sha256` sidecar in GitHub release/artifact store — consumed by Host Agent installer (R-37) and deploy.sh.
- Deploy layout `/opt/nodehive/releases/<sha>` + `current` symlink — consumed by Backend's unit expectations and D12.
- Gateway peer/DNAT append contract (`add-host-peer.sh` CLI) — consumed by founder T41, QA T35.
- R2: `nodehive-images` public at `images.nodehive.io` (consumed by Host Agent imagesync T32 and golden-image publish T34); `nodehive-backups` private, separate token.
- DNS records (api/gw/images/docs/apex), staging base URL, healthchecks ping URLs (Backend's alerter pings the alerter-dead-man URL every cycle, R-36 — delivered as config/env to /controlplane).
- Runbooks D11–D20 + credit-query.sql in /ops (founder-facing; never on the public docs site, audit #6).

**Consumed:**
- `GET /healthz` `{status,db}` contract from Backend (§2.1/T13) — UptimeRobot + smoke target.
- /migrations (Backend, append-only numbering) — CI scratch-PG job applies them.
- mockhived + TE-0 Tier-A suite (QA, T14/T15) — merge gate and staging smoke driver (R-31/R-36).
- Agent journal published stable file format (Host Agent, R-35/T28) — D17 journal-replay section.
- Forbidden-words script + allowlist (Docs/Landing, T18) — invoked by our pr.yml job.
- contracts/wire-v1.md frozen at S1.0 — no Infrastructure wire surface, but smoke.sh asserts against it.

## 4. Test plan

| Test | Type | Proves | Maps to |
|---|---|---|---|
| seeded-red PR (fmt error, secret string, bad migration) blocked | integration (CI) | branch protection + all PR jobs gate | T06 exit |
| forbidden-words seeded violation fails, allowlisted "NOT backed up" passes | integration (CI) | grep + allowlist live before copy exists | T18 exit / audit #7 |
| gateway rebuild drill: fresh VPS → working gateway, timed | e2e (drill) | < 30 min rebuild = the V1 HA story | T22 exit, §2.5 |
| DNAT probe increments nft counters; wg0-sourced conn to 20000–59999 dropped | integration | §5.3 ruleset incl. R-21 `iif` hardening | T22 exit |
| retention + gwping timers fire (log age check, hc ping seen) | integration | 30-day retention + dead-man wiring | T22 exit |
| `https://api.nodehive.io/healthz` 200 from internet | e2e | Caddy/TLS/DNS/unit chain | T23 exit |
| rollback flip timed < 60 s | integration (drill) | rollback contract | T23 exit |
| merge → staging redeploys; prod dispatch w/o approval fails | e2e (CI) | protected-environment control | T24 exit, R-36 |
| tampered artifact (bit-flipped) refused by verify-artifact.sh | unit | sha256 supply-chain gate | T24 exit, R-37 |
| staging signup → real SES verification mail < 5 min | e2e (smoke) | signup email works pre-launch | audit #5 / TD-1 |
| full scratch restore via D17 procedure | e2e (drill) | backup pipeline + runbook executable | T25 exit |
| stopped backup timer → missed-ping alert | integration | dead-man on backups | T25 exit |
| verify-alerts.sh: each forced alert reaches founder; wedged alerter pages in budget | e2e | every §2.12 check real, not configured-only | T26 exit |
| monthly gateway config drift diff clean | drill (recurring) | repo-first rule holds | D16 / T44 calendar |

## 5. Task board (owner = Infrastructure for all)

| # | Task | Acceptance criteria | Sprint-1 | Deps |
|---|---|---|---|---|
| T06 | Monorepo scaffold + base CI (2FA, branch protection, fmt/vet/unit, secret grep, scratch-PG migrations job, forbidden-words skeleton job) | First PR runs all checks and is blocked on red; CODEOWNERS enforces ownership map | **YES (S1.1)** | T05, B4 |
| T22 | Gateway VPS + provision-gateway.sh + timers + repo-mirrored config | Rebuild drill < 30 min; counters increment on DNAT probe; both timers fire | no | T05, B4, B6 |
| T23 | CP + staging VPS, DNS, R2 buckets, Caddy, systemd, deploy/rollback scripts | healthz 200 from internet; rollback < 60 s; staging mirrors prod layout | no | T06, B4 |
| T24 | CI/CD completion: artifacts+sha256, staging auto-deploy, smoke (incl. signup-email row), protected prod dispatch, nightly+silence alert | Staging redeploys on merge; unapproved prod deploy impossible; tampered hash fails; signup mail observed | no | T15 (QA), T23 |
| T25 | Backup pipeline + D17 restore runbook | Scratch restore executed by the runbook; missed-ping alert fires | no | T07 (Backend), T23, B6; D17 journal section draft-until-T28 (TD-4, see Q3) |
| T26 | External monitoring + SES production access + budget proof (incl. staging signup-email forced test ownership) | Every forced alert reaches founder; wedged alerter pages; ≤ $35/mo shown | no | T12 (Backend), T22, T23, B4, B7 |
| T26a* | Runbook completion D11–D16, D18–D20 + abuse-kill procedure, each walked once vs staging/TE-1 | Walk log per runbook; D9-link/token copy matches R-26 | no | T22–T26, T41 inputs for D13/D14 walk; sources per docs-lead table |
| T26b* | R-25 founder credit SQL authored + executed against staging data | Query returns correct windows on a seeded fixture (known OFFLINE gaps × instance lifetimes); shipped in /ops | no | T07, T12 (events emission), Q1 ruling |

*T26a/T26b are the audit-added unnumbered tasks (corrections #4); CTO to assign canonical numbers.

## 6. Parallel-safety

**Zero coordination (start immediately after T05/B4):** T06 entirely; T22 and T23 provisioning scripts + gateway config (depend only on B4 purchases + B6 for key custody — buy VPSes week 1 per §3); secret-patterns, CODEOWNERS, deploy.sh/rollback.sh, backup script skeleton, checks.md, D11/D16/D19 drafting.
**Waits on other teams:** T24's Tier-A merge-gate row and smoke RUNNING loop → QA T15; smoke signup-email row → Backend T08 deployed to staging; T25's D17 journal-replay section → Host Agent T28 format (R-35); T26 forced alerter tests → Backend T12; T26b → Backend events emission + Q1; D13/D14 walk → T41 reality; forbidden-words script content → Docs T18 (our job slot stands up empty-listed at T06).
**Sprint-1 reality:** only T06 is in-sprint; we additionally serve as CI reviewer for other teams' job snippets during S1.1–S1.8 (merge gate is our surface).

## 7. Blockers

- **B4 (founder accounts)** gates T06 (GitHub org), T22/T23 (Hetzner, Cloudflare/R2), T26 (SES, UptimeRobot paid, healthchecks). Nothing Infrastructure ships to a box before B4.
- **B6 (offline keystore)** gates T22 (WG private key custody) and T25 (age keypair; private half must never exist on a VPS).
- **B7 (founder-as-pager)** gates T26 acceptance (forced tests must reach a human).
- **T15 (QA)** gates T24's merge-blocking Tier-A row — staging auto-deploy can land earlier with the row stubbed pending.

## 8. Questions (for CTO ruling — not resolved locally)

1. **R-25 credit SQL data source:** §6 `hosts` stores latest-heartbeat health only; there is no heartbeat-history table. The ruling says the query runs "over heartbeats/events." Does Backend's 60-s OFFLINE-flip sweeper (T12) emit `host.offline`/`host.online` events the SQL can reconstruct windows from, and is that the intended source? If not, what persists per-heartbeat history? We will not invent a table.
2. **TE-1 gateway identity (audit O-6, unresolved in the binding corrections):** does T35 append the laptop peer to the production gateway (T22's gw.nodehive.io, repo-first) or to the staging co-resident gateway (§2.11)? Determines whether provision-staging.sh ships a full §5.3 gateway or a stub, and whose config T35 touches.
3. **D17 draft-until-T28:** audit TD-4 recommends adding T28 to T25's deps but it is absent from the binding corrections list. We plan D17 with the journal-replay section marked DRAFT until T28 publishes the format. Confirm.
4. **Task numbering:** assign canonical T-numbers for T26a (runbooks walk) and T26b (credit SQL).
5. **Monitoring config-as-code:** UptimeRobot/healthchecks checks — scripted via their APIs in /ops/monitoring, or documented-manual setup + verify-alerts.sh as the only code? We plan documented-manual (cheaper, founder-auditable); flag if config-as-code is preferred.
