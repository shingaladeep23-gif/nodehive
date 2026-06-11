# DevOps — Deployment Architecture & Environments (V1)

Role: DevOps Lead. Status: V1 design. Conforms to PROJECT_STATE.md (2026-06-10). Aligned with control-plane.md, networking.md, security.md, host-agent.md, storage.md, product-manager.md.

## Charter

Own how NodeHive's two boxes (control-plane VPS, gateway VPS) get provisioned, deployed,
secured at the OS layer, monitored, and rebuilt. Define dev/staging/prod, the deploy +
rollback procedure, the operational home of every secret, the minimal monitoring stack and
its 8 alerts, the CI pipeline, and the monthly cost budget.
Not mine: application code, agent pipelines (host-agent), gateway packet rules (networking
authored the runbook — I script and execute it), backup *procedure* content (storage — I own the timer).

---

## Environments

Three environments. Hosts are never shared across environments.

| | **dev** | **staging** | **prod** |
|---|---|---|---|
| Purpose | code loop, Phase-0 | rehearse every deploy + the full SSH path | customers |
| Control plane | founder machine: monolith binary + local Postgres 16 (Docker OK off-prod); SQLite acceptable per D8 Phase 0 | **one CX22 VPS runs monolith + Postgres + Caddy + WG hub + nftables** (gateway co-resident — saves a VPS; isolation is irrelevant pre-customer) | CX32 VPS: monolith + Postgres + Caddy only |
| Gateway | none (direct `virsh console`/local SSH) | co-resident on staging VPS, `gw.staging.nodehive.io` | dedicated CX22, `gw.nodehive.io` (networking runbook) |
| Host(s) | FX705DD laptop on live Ubuntu (learning vehicle) | same laptop, enrolled as the one staging host — capacity is intermittent by design (laptop off = 0 capacity; acceptable) | curated prosumer hosts only |
| DNS | none / `localhost` | `api.staging.nodehive.io`, `gw.staging.nodehive.io` | `api.nodehive.io`, `gw.nodehive.io`, `images.nodehive.io`, `nodehive.io` |
| Data | throwaway | synthetic accounts only; wiped at will | real; backed up hourly (storage.md) |

**What staging SHARES with prod:** Ubuntu 24.04, identical systemd units, the same provision scripts and Caddyfile template (different vars), the same deploy script, the same R2 `nodehive-images` bucket (public, immutable — safe to share), the same monitoring accounts (checks tagged `staging` are email-only, never page), the same GitHub repo + CI.
**What staging NEVER shares:** secrets (separate WG keypairs, agent tokens, Postgres credentials, R2 backup token), the database, the backups bucket, customer data, hosts.

DNS plan (Cloudflare, free plan): `nodehive.io` → Cloudflare Pages (landing/pricing/docs, static, proxied). `images.nodehive.io` → R2 custom domain (proxied; storage.md). `api.*` and `gw.*` → **DNS-only (grey cloud)**, A records, TTL 300 — Cloudflare's proxy buffers/timeouts fight the 30 s agent long-poll and hides client IPs; nothing on these hosts needs a CDN.

**Dashboard origin (decision):** the monolith serves the dashboard's static files at `https://api.nodehive.io/` with the API under `/v1/` and `/agent/` on the same origin. One origin = no CORS, `SameSite=Lax` cookie just works (control-plane auth design), one TLS cert, one box. ux-designer.md's copy already shows `api.nodehive.io` URLs — consistent.

---

## Control-plane deployment

### Single-VPS topology (prod)

Hetzner CX32 (4 vCPU / 8 GB / 80 GB), Ubuntu 24.04, one box (D8):

```
            443/80                      5432 never exposed
  internet ──────► caddy ──► 127.0.0.1:8080 nodehive-api ──unix socket──► postgres 16
                  (ACME,        (Go monolith: API +              (apt package, listens
                   HSTS,         dashboard static +               localhost/socket only,
                   redirect)     scheduler + alerter)             peer auth)
  agents (outbound HTTPS long-poll, NOT via WG) ──► same 443
```

Base hardening at provision time (mirrors gateway runbook step 2): non-root admin user, key-only SSH allowlisted to founder IPs in nftables input (policy drop; only 80/443/22-allowlisted), `unattended-upgrades` on, journald capped at 2 GB / 30 days.

### Process supervision (systemd, no exceptions)

| Unit | Box | Spec |
|---|---|---|
| `nodehive-api.service` | CP | `User=nodehive` (non-root), `ExecStart=/opt/nodehive/current/nodehive-api`, `EnvironmentFile=/etc/nodehive/api.env` (0600), `Restart=always`, `RestartSec=2` |
| `caddy.service` | CP | distro package; Caddyfile from ops repo; `reverse_proxy 127.0.0.1:8080` with read/idle timeouts ≥ 60 s (30 s long-poll headroom); HSTS header; 80→443 redirect (security checklist #8) |
| `postgresql.service` | CP | apt Postgres 16; localhost+socket only; no containers in prod |
| `nodehive-backup.timer/.service` | CP | hourly at :07, runs storage.md's backup procedure verbatim (pg_dump → verify → age-encrypt → rclone to R2 → healthchecks ping → prune) |
| `wg-quick@wg0`, `nftables`, `ulogd2` | GW | per networking runbook, enabled at boot |
| `nodehive-gwlog-retention.timer` | GW | daily; deletes connection logs >30 days (security checklist #19) |
| `nodehive-gwping.timer` | GW | every 5 min: `curl` to a healthchecks.io check — dead-man for the gateway (see Monitoring). Outbound one-liner, no listener: does not violate "no runtime gateway agent" |

### TLS

Caddy with automatic Let's Encrypt for `api.nodehive.io` and `api.staging.nodehive.io` — zero-cron ACME, one binary, renewal failures surface via the external cert monitor (alert #8). `images.nodehive.io` TLS is managed by Cloudflare/R2. `gw.nodehive.io` carries no TLS (raw TCP DNAT + WG; SSH crypto is end-to-end per networking). HSTS on api per security checklist.

### Deploy procedure (prod and staging — same script, different target)

Release layout on the VPS: `/opt/nodehive/releases/<git-sha>/{nodehive-api, dashboard/, migrations/}`, symlink `/opt/nodehive/current` → active release. Keep last 5 releases.

1. CI builds the release artifact (linux/amd64, version = `git describe`) and rsyncs it to `/opt/nodehive/releases/<sha>/` over the deploy SSH key.
2. Run migrations: `migrate up` against the local DB. **Migration policy: additive-only (expand/contract)** — no column drops/renames in the same release that needs them; this is what makes rollback a symlink flip.
3. Flip symlink → `systemctl restart nodehive-api`. Accepted blip: 1–2 s. Agents retry with backoff (host-agent failure matrix), in-flight commands live in the DB queue and are unaffected, customer VMs and the SSH data path don't touch this box (storage.md semantics table).
4. Smoke: `GET /healthz` returns 200 `{status:"ok", db:"ok"}` (new endpoint — see Dependencies); login with the synthetic test account; `GET /v1/instances` 200.
5. Failed smoke → **rollback: flip symlink to previous release, restart, re-smoke.** Migrations are never rolled back — additive-only guarantees the old binary runs against the new schema. Total rollback time < 60 s.

Deploys go to staging automatically on `main`; prod deploys are founder-triggered (CI outline below). Postgres itself is upgraded manually during a declared maintenance window, never by CI.

### Rebuild (control plane is semi-cattle)

Box dies → new VPS → run `provision-controlplane.sh` (ops repo) → restore latest dump per storage.md's restore runbook (**order is load-bearing: API stays down until journal replay reconciles** — adopted verbatim) → repoint `api.nodehive.io`. Target: ≤ 2 h including the DNS TTL.

---

## Gateway deployment

**Provisioning:** networking.md's one-time runbook (steps 1–8) is the spec; I ship it as `provision-gateway.sh` in the ops repo — idempotent, takes the public IP + admin allowlist as args, installs wireguard/nftables/ulogd2, writes the two config files, enables units, plus the two timers above. Re-runnable on a fresh VPS in < 30 min (networking's "cattle" requirement, now scripted instead of hand-typed).

**Config management:** `/etc/nftables.conf` and `/etc/wireguard/wg0.conf` are owned by the private ops repo (`ops/gateway/`). The deployed `wg0.conf` differs from the repo copy in exactly one line: **`PrivateKey` is a placeholder in git** (`PrivateKey = __FROM_OFFLINE_KEYSTORE__`); the real key exists only on the gateway (0600) and in the founder's offline keystore (security.md inventory). Rebuild injects it manually from the keystore. This reconciles networking's "mirror /etc/wireguard in the ops repo" with security's at-rest rule — see Conflicts.

**Change procedure (host onboarding/offboarding — the only runtime-adjacent change, founder-run per networking):** edit the repo copy (peer stanza + DNAT range rule), commit, then apply on the box: `wg syncconf wg0 <(wg-quick strip wg0); systemctl reload nftables`. Rule: **repo first, box second** — the repo is the source of truth that makes the box rebuildable; a hand-edit on the box that isn't in git is a drift incident. Monthly 5-minute audit: `diff` repo vs `/etc` on both boxes (calendared with storage's drills).

Staging gateway: same files, same script, co-resident on the staging VPS; peers = the dev laptop only.

---

## Secrets management

No Vault (security's deferral, ratified). Three operational homes: **box env/config files (0600, never in git)**, **founder offline keystore** (password manager + one printed age key), **GitHub Actions encrypted secrets** (CI only). Who puts each secret where:

| Secret | Operational home | Provisioned by | In git? |
|---|---|---|---|
| Postgres DSN, R2 backup token, SMTP/alert credentials | `/etc/nodehive/api.env` on CP VPS, 0600 | provision script prompts; values from keystore | NO (template with placeholders only) |
| WG gateway private key | gateway `/etc/wireguard/gw.key` 0600 + offline keystore | generated on-box at provision; backed up once | NO (placeholder) |
| WG host private keys | each host's `wg0.conf` 0600 | agent installer, on-device | NO (never leaves host) |
| Agent tokens (`nh_host_`) | host `/var/lib/nodehive/agent.token` 0600 | issued at `/agent/register` | NO |
| Enrollment tokens (`nh_enroll_`, 72 h TTL) | shown once at `POST /v1/admin/hosts`; transmitted founder→host out-of-band (Signal/email per PM flow); pasted into `agent.yaml` | founder | NO |
| age backup public key | `api.env` (it's public) | founder | OK |
| age backup **private** key | offline keystore ONLY — never on any VPS | founder, once | NEVER |
| TLS private keys | Caddy data dir, auto-managed | ACME | NO |
| CI deploy SSH key (ed25519, per-env, restricted to the deploy user) | GitHub Actions secrets; pubkeys in each VPS's `authorized_keys` | founder | pubkey only |
| Founder break-glass SSH keys | founder laptop, passphrase-protected | founder | NO |
| Golden image sha256 pins | `agent.yaml` + `images` registry | founder/storage flow | OK (not secret) |

Enforcement: provision scripts end with the security checklist #16 permissions audit (`find` for 0600 on gw.key, agent.token, api.env). CI greps every PR for `nh_live_`, `nh_host_`, `nh_enroll_`, `PRIVATE KEY` and fails on match. Rotation/compromise responses: security.md's lifecycle table is authoritative; nothing added here.

---

## Monitoring + alerting

**Minimal stack (decision — no Prometheus/Grafana in V1):**

1. **UptimeRobot (free):** external HTTPS probe of `https://api.nodehive.io/healthz` every 1 min + TLS cert expiry monitor. The only component that watches us from outside.
2. **healthchecks.io (free):** dead-man switches for every cron-shaped thing: hourly backup (storage.md step 5 already pings it), gateway 5-min ping, gateway log-retention daily job, monthly drill reminders.
3. **In-monolith alerter** (control-plane dependency): a 1-min loop over `events` + heartbeat-derived state that sends email via an SMTP relay (Amazon SES, alert mail only). No new service, no new box — the data (heartbeats, events, watermarks) already lands in the one database by design.
4. **Founder phone = the pager.** UptimeRobot push/SMS for the two page-severity alerts; everything else is email. journald on each box (30-day cap) is the log story; no aggregation.

**The 8 alerts that matter:**

| # | Alert | Condition | Source | Severity |
|---|---|---|---|---|
| 1 | API down | `/healthz` fails 2 consecutive probes | UptimeRobot | **PAGE** |
| 2 | Gateway down | gateway dead-man ping missed > 10 min (covers box death AND egress loss) | healthchecks.io | **PAGE** |
| 3 | Host offline | host ONLINE→OFFLINE > 5 min (sweeper event) | alerter | email |
| 4 | Instance FAILED | any instance enters FAILED — includes DELETE_VM terminal failure / GPU→FAULTY quarantine (control-plane "founder event") | alerter | email, immediate |
| 5 | Backup missed/failed | hourly backup ping absent > 70 min, or integrity-gate abort | healthchecks.io | email |
| 6 | Disk pressure | CP VPS > 80% used (alerter self-check) or any `host.disk_warn`/CRITICAL watermark event (storage.md) | alerter | email; host-CRITICAL → **PAGE** |
| 7 | WG tunnel stale | heartbeat `wg_handshake_age_s` > 300 while heartbeats still flowing — data path down, control path up (networking failure mode 3) | alerter | email |
| 8 | Cert/redirect broken | api cert < 7 days to expiry, or HTTP→HTTPS redirect failing | UptimeRobot | email |

Deliberately absent: per-VM metrics (agent heartbeat fields are V1 telemetry — host-agent deferral, ratified), GPU health (host can't see a vfio-bound GPU), request-latency dashboards (one founder, tens of instances).

---

## CI outline

GitHub, one private monorepo: `/controlplane` (Go), `/agent` (Go), `/dashboard` (static), `/migrations` (numbered SQL), `/ops` (provision scripts, systemd units, Caddyfile, gateway config templates, runbooks).

| Trigger | Pipeline |
|---|---|
| Every PR | `gofmt`/`go vet`/unit tests (both binaries); migrations apply cleanly to a scratch Postgres 16 (CI service container — containers in CI are tooling, not product); binaries build; secret-pattern grep (above) |
| Merge to `main` | build versioned artifacts `nodehive-api` + `nodehived` (linux/amd64, `git describe`); auto-deploy to **staging** (deploy script above); run staging smoke suite |
| Manual `workflow_dispatch` (founder) | deploy the chosen `main` sha to **prod**; same script, prod target; auto-rollback on smoke failure |

**Staging smoke suite (concrete, runs in CI after every staging deploy):** S1 `/healthz` → 200 with `db:"ok"`. S2 signup+login → `nh_session` cookie set. S3 `POST /v1/ssh-keys` valid key → 201; multi-line key → 422 (security H8). S4 `POST /v1/instances` → 201, state REQUESTED (no assertion past that — staging capacity is intermittent). S5 11 rapid logins → 429 (rate limit live). **Nightly (only when the staging host heartbeats):** full path — create → RUNNING, TCP banner check via `gw.staging.nodehive.io:<port>`, DELETE → DESTROYED. Agent rollout is NOT CI: founder installs `nodehived` artifacts by hand per host-agent's deferral; golden-image builds stay a manual runbook (vm-infra/storage).

---

## Cost budget (monthly, infra only — host payouts are revenue share, not infra)

| Item | Spec | €/mo | ~$/mo |
|---|---|---|---|
| Prod control-plane VPS | Hetzner CX32 (4 vCPU/8 GB) | 7.60 | 8.50 |
| Prod control-plane provider snapshots | Hetzner backup option (belt + braces under R2 dumps) | 1.50 | 1.70 |
| Prod gateway VPS | Hetzner CX22 (per networking; 20 TB traffic incl.) | 3.80 | 4.30 |
| Staging VPS (CP + gateway co-resident) | Hetzner CX22 | 3.80 | 4.30 |
| Cloudflare R2 | ~30 GB images + backups, zero egress | 0.50 | 0.55 |
| Domain `nodehive.io` | annual / 12 | 1.00 | 1.10 |
| Cloudflare, Pages, UptimeRobot, healthchecks.io, GitHub (free tiers) | — | 0 | 0 |
| Amazon SES alert email | < 1k mails/mo | 0.10 | 0.10 |
| **Total** | | **≈ 18.30** | **≈ 20.50** |

Ceiling commitment: **< $35/mo** including overage surprises. Bandwidth watch item: gateway 20 TB included transfer is the first real scaling cost (networking flagged its uplink as the product ceiling); alert-by-eyeball via Hetzner's traffic graph monthly until it matters.

---

## DEFERRED

- Terraform/Ansible — two pet VPSes + idempotent scripts; IaC when box count > 3.
- Prometheus/Grafana/Loki/log aggregation — events + heartbeats + 8 alerts; revisit at ~10 hosts.
- Zero-downtime/blue-green deploys — a 2 s restart blip against retrying agents costs nothing.
- HA control plane / Postgres standby — storage's 1 h RPO ratified; a replica is a second server to operate.
- Vault/secrets manager — security's deferral ratified; env files + offline keystore.
- Cloudflare proxy/WAF on `api.` — buffers long-polls, hides IPs; revisit on real abuse.
- Public status page — founder email at V1 customer counts.
- Automated agent rollout channel — host-agent deferral ratified; founder SSH.
- Golden-image build CI — low frequency, manual runbook with a hard smoke gate already exists.
- Staging with dedicated hardware — laptop-as-staging-host is honest about what we have.

## Dependencies

- **Control Plane:** add unauthenticated `GET /healthz` (200 + DB ping — deploy smoke + alert #1 anchor); implement the in-monolith alerter loop (I own conditions/channels, you own evaluation — events/heartbeats are already yours); serve dashboard static files on the api origin (decision above); migrations shipped as numbered SQL under additive-only policy.
- **Networking:** confirm `nodehive-gwping.timer` (outbound curl, no listener) is compatible with "no runtime gateway agent"; confirm repo-first config change rule for peer/DNAT edits; gateway runbook adopted verbatim into `provision-gateway.sh`.
- **Security:** ratify the secrets-home table (maps 1:1 onto your inventory) and the PrivateKey-placeholder resolution; gateway log-retention timer satisfies checklist #19; CP base hardening satisfies threat #21's "hardened Ubuntu box".
- **Storage:** backup procedure executed verbatim by `nodehive-backup.timer`; R2 bucket creation + lifecycle rules per your spec; restore runbook is the CP rebuild path.
- **Host Agent:** release `nodehived` as a CI artifact versioned by `git describe`; keep `agent_version` = release tag.
- **PM/Founder:** accept founder-phone-as-pager and intermittent staging capacity; create the Hetzner/Cloudflare/SES/UptimeRobot/healthchecks accounts; calendar the monthly config-drift audit alongside storage's drills.

## Conflicts

1. **With PROJECT_STATE: none.** Clarification: "No containers" is read as a product-architecture constraint (consistent with storage.md's Docker scratch-restore drill). Prod runs zero containers; CI and off-box drills may use them as tooling.
2. **networking.md vs security.md on the WG gateway private key:** networking mirrors `/etc/wireguard` into the ops repo; security restricts the key's at-rest homes to gateway + offline keystore. Resolved here: configs in git with `PrivateKey` as a placeholder, raw key only on-box + keystore. PM to ratify; both roles' intents survive.
3. **Minor, for PM:** product-manager.md host journey step 3 says the founder creates the host record via "admin CLI/SQL"; control-plane.md ships `POST /v1/admin/hosts` (which also issues the enrollment token). Deploy/runbooks here assume the endpoint. One-line PM doc fix.
4. **Decision recorded, not a conflict:** no deliverable named the dashboard's serving origin; this document fixes it to the monolith on `api.nodehive.io` (single origin). UX and Control Plane should concur or PM arbitrates.
