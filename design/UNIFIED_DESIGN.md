# NodeHive — UNIFIED DESIGN (V1 Build Reference)

Author: Chief Architect. Date: 2026-06-10. Status: **BINDING**.

This document consolidates the 15 wave-1/2 deliverables, the 4 reviews, and all 39 Program
Manager rulings (PM_DECISIONS.md R-01..R-39) into one self-contained build reference.
**On any disagreement between this document and an individual deliverable, this document
wins.** Individual deliverables remain useful for rationale and detail; their stale text
(superseded conflicts, withdrawn endpoints, old shape numbers) is void.

Formal ruling lines recorded here for PROJECT_STATE:
- **D5-V1:** hard reboot SHIPS (`POST /v1/instances/:id/reboot`, `REBOOT_VM`); stop/start stays DEFERRED.
- **D7-V1:** email+password per the Auth section below (argon2id), plus mandatory email
  verification at signup and the defined password-reset identity floor.

Remaining external blockers (not design): founder pricing sign-off ($0.60/hr, 65% split —
the ONLY candidate numbers, R-04); first curated GPU host; FX705DD live-Linux IOMMU
verification; founder accounts (Hetzner, Cloudflare/R2, SES production access, UptimeRobot
paid tier, healthchecks.io, GitHub org w/ 2FA); ToS/AUP legal text; founder offline keystore.

---

## 1. System diagram

```
                                     INTERNET
        ┌────────────────────────────────┬───────────────────────────────────────┐
        │                                │                                       │
  CUSTOMER LAPTOP                  CUSTOMER BROWSER                      FOUNDER LAPTOP
  ssh ubuntu@gw.nodehive.io        https://api.nodehive.io               (admin acct, break-glass
        -p 20003                   (dashboard + /v1 API)                  SSH keys, offline keystore)
        │ TCP :20003                     │ HTTPS 443                           │
        │                                │                                     │
        v                                v                                     │
┌──────────────────────┐   ┌──────────────────────────────────────────────┐    │
│ GATEWAY VPS (CX22)   │   │ CONTROL-PLANE VPS (CX32)  api.nodehive.io    │    │
│ gw.nodehive.io       │   │  caddy(443,TLS,HSTS) ──► nodehive-api        │    │
│ static IPv4          │   │   monolith: /v1 + /agent APIs, scheduler,    │◄───┤ admin API,
│                      │   │   sweepers, alerter, dashboard static files  │    │ psql, deploys
│ wg0: 10.77.0.1/24    │   │        │ unix socket                         │    │
│ UDP 51820 listen     │   │  Postgres 16 (localhost only)                │    │
│                      │   │  nodehive-backup.timer ──► R2 (encrypted)    │    │
│ nft (STATIC, repo-   │   └──────────▲──────────────────▲────────────────┘    │
│ mirrored, founder-   │              │ outbound-only     │                    │
│ edited at onboarding │              │ HTTPS long-poll   │ heartbeat/poll     │
│ only):               │              │ (NOT via WG)      │                    │
│  dnat 20000-20999    │      ┌───────┴───────┐   ┌───────┴───────┐            │
│   → 10.77.0.10       │      │ HOST 1        │   │ HOST 2        │  curated   │
│  dnat 21000-21999    │      │ (prosumer rig)│   │ (same pattern,│  prosumer  │
│   → 10.77.0.11       │      │ wg0 10.77.0.10│   │  10.77.0.11,  │  Linux     │
│  masquerade oif wg0  │      │               │   │  block 21000-)│  hosts     │
│                      │ WG   │ nodehived     │   └───────────────┘            │
│ conn metadata log    │◄─────┤ (Go, root):   │                                │
│ (30-day retention)   │ UDP  │  long-poll,   │   per-host WG peers dial OUT   │
└──────────────────────┘51820 │  pipelines,   │   (PersistentKeepalive=25s);   │
   host dials out,            │  reconcile,   │   hosts accept NO inbound, ever│
   gateway never initiates    │  wgwatch      │                                │
                              │               │                                │
                              │ nft tables:   │   ┌────────────────────────┐   │
                              │  inet nodehive│   │ Cloudflare R2          │   │
                              │   (agent,DNAT)│◄──┤  nodehive-images (pub) │   │
                              │  inet nodehive│   │  nodehive-backups(priv)│   │
                              │   _base (inst-│   │  images.nodehive.io    │   │
                              │   aller,isol.)│   └────────────────────────┘   │
                              │ virbr0        │                                │
                              │ 192.168.122/24│   ┌────────────────────────┐   │
                              │   │           │   │ nodehive.io (CF Pages) │   │
                              │ ┌─┴─────────┐ │   │  landing + /pricing +  │   │
                              │ │VM nh-<id> │ │   │  /hosts + /terms       │   │
                              │ │Ubuntu24.04│ │   │ docs.nodehive.io       │   │
                              │ │.100:22    │ │   │  (MkDocs static)       │   │
                              │ │GPU: VFIO  │ │   └────────────────────────┘   │
                              │ │passthrough│ │                                │
                              │ └───────────┘ │   ┌────────────────────────┐   │
                              └───────────────┘   │ Monitoring (external)  │   │
                                                  │ UptimeRobot 1-min paid │──►│ page/email
   GitHub (private monorepo, 2FA, branch          │ healthchecks.io dead-  │   │
   protection) ── CI: build, test (mockhived      │  man checks; SES email │   │
   Tier-A), publish sha256, deploy staging;       └────────────────────────┘   │
   prod deploy = founder workflow_dispatch via                                 │
   protected environment + forced-command SSH key ─────────────────────────────┘
```

Load-bearing properties of the shape:
- **Control path ≠ data path.** Agents long-poll the control plane over public HTTPS;
  customer SSH rides WireGuard through the gateway. Either can die without killing the other
  (`host_reachable` therefore requires BOTH — §5.6).
- **Hosts accept no inbound connections, ever.** Agent is outbound-only; customer traffic
  enters only via the WG tunnel the host itself dialed.
- **The gateway has no runtime agent and receives no control-plane calls.** Its config is
  static, founder-edited at host onboarding only, mirrored repo-first.
- **Bulk bytes never transit the control plane.** Images come from R2 direct; SSH bytes
  transit the gateway only.
- **One monolith, one Postgres** (D8). Dashboard static files are served by the monolith on
  the single origin `api.nodehive.io` (R-29): no CORS, SameSite=Lax works, one cert.

---

## 2. Component catalog

### 2.1 Control-plane monolith (`nodehive-api`)

One Go process on the CX32 VPS behind Caddy. Owns: HTTP API (customer `/v1`, admin `/v1/admin`,
agent `/agent`), scheduler, sweepers, alerter, dashboard static serving, `GET /healthz`.

**Conventions.** JSON; error envelope `{"error":{"code":"<snake_case>","message":"<text>"}}`;
IDs UUIDv7; timestamps UTC ISO-8601. Customer endpoints: session cookie or API key. Agent
endpoints: per-host bearer (token IS the host identity — no host_id params). Admin: `is_admin`
accounts. Rate limit: 10/min/IP on `/v1/auth/*` → 429. No pagination (LIMIT 100).

**Customer API (final surface):**

| Method/Path | Auth | Notes |
|---|---|---|
| `POST /v1/auth/signup` | none | `email, password` → 201 + session; **sends verification email** (R-01). Errors: `409 email_taken`, `422 weak_password` |
| `GET /v1/auth/verify-email?token=` | none | single-use token (24 h) sets `email_verified_at` |
| `POST /v1/auth/login` / `POST /v1/auth/logout` | none / session | login sets `nh_session`; logout revokes server-side |
| `POST /v1/api-keys` | **session only** | blocks key→key escalation; token `nh_live_<32B>` shown once |
| `GET /v1/api-keys` · `DELETE /v1/api-keys/:id` | customer | audit / revoke |
| `POST /v1/ssh-keys` | customer (verified email) | **max 5/account → 422 on the 6th (R-19)**; `409 duplicate_key`, `422 invalid_public_key` |
| `GET /v1/ssh-keys` · `DELETE /v1/ssh-keys/:id` | customer | list includes `created_at`; delete always allowed (instances snapshot key text) |
| `POST /v1/instances` | customer (verified email) | `ssh_key_id` (req), `instance_type` (**always accepted**, optional while one class exists — R-03), `name` (opt ≤63), **`host_id` (admin-only pin — R-13)**. Errors: `403 quota_exceeded`, `403 email_unverified`, `404 ssh_key_not_found`, `409 no_capacity`, `422` |
| `GET /v1/instances` | customer | summary rows: `{id, name, state, instance_type, ssh_port, host_reachable, created_at}` (dashboard G3) |
| `GET /v1/instances/:id` | owner | `{id, name, state, error_message, instance_type, ssh_port, ssh_command, image_version, host_reachable, host_key_fingerprints[], created_at, updated_at}` — **fingerprints are launch-blocking (R-28)** |
| `DELETE /v1/instances/:id` | owner | 202; semantics per §4.1; `409 already_destroyed` |
| `POST /v1/instances/:id/reboot` | owner | **R-02.** Legal only in RUNNING. `409 command_in_flight` while any command is PENDING/ACKED for the instance. Idempotent intent (RUNNING→RUNNING) |
| `GET /v1/instance-types` | customer | **the single canonical availability endpoint (R-03)**: `[{id, gpu_model, vcpus, ram_mb, disk_gb, price_usd_hour, available_count}]`. `/v1/capacity` and `/v1/classes` DO NOT EXIST |
| `GET /healthz` | none | `200 {status:"ok", db:"ok"}` — deploy smoke + UptimeRobot anchor |

**Admin API:**

| Method/Path | Notes |
|---|---|
| `POST /v1/admin/hosts` | `name, instance_type, port_block_start, disk_budget_gb` (R-15 curation figure) → `201 {host_id, enrollment_token}` (shown once; `nh_enroll_`, **72 h TTL**, single-use) |
| `GET /v1/admin/hosts` | fleet view incl. latest heartbeat health: `gpus[]{model,pci_address,status}`, `active_instances`, `wg_handshake_age_s`, `disk_free_gb`, `disk_total_gb`, `preflight_errors[]`, `drift[]`, `images_ok[]`, `agent_version`, `agent_sha256`, `host_reachable` (dashboard G4) |
| `PATCH /v1/admin/hosts/:id` | `{status: DRAINING\|ONLINE\|RETIRED}`; `409 invalid_transition`, `409 has_active_instances` |
| `POST /v1/admin/hosts/:id/revoke-token` | **R-18 fast revoke**: nulls `agent_token_hash` immediately, regardless of active instances; agent 401s → halts; re-enroll via new enrollment token. RETIRE runbook additionally removes the gateway peer (R-21) |

**Agent API (wire format source of truth = host-agent field tables, mirrored verbatim — R-08/R-22):**

| Endpoint | Contract |
|---|---|
| `POST /agent/register` | req: `{enrollment_token, wg_pubkey, agent_version, gpus[{pci_address, model, vram_mb}]}` → `200 {host_id, agent_token, heartbeat_interval_s:15, port_block_start, port_block_size}`. **No `vm_shape`, no `image_version` (R-09).** Host lands **DRAINING, not ONLINE (R-12)**. Enrollment event prints the expected `wg_pubkey` for founder comparison vs installer output (R-21). Errors: `401 bad_enrollment_token` (incl. >72 h), `409 already_registered` |
| `POST /agent/heartbeat` | merged contract — see table below. Response is the **mandatory full** `{expected_instances:[...]}` (never `{}`, never a delta) |
| `GET /agent/commands?wait=30` | long-poll; 204 = nothing; 200 = `[{id, type, instance_id, payload}]`; delivery marks ACKED + `attempts+1` |
| `POST /agent/commands/:id/result` | `{status:"ok"\|"error", error_message?, detail?}` → `200 {recorded:true}` always; first-result-wins; repeats are no-ops |

**Heartbeat request (every 15 s):**

| Field | Type | Notes |
|---|---|---|
| `agent_version` | string | semver / git describe |
| `running_vms[]` | string[] | all `nh-*` domains with libvirt state `running` |
| `wg_handshake_age_s` | int | from wgwatch; feeds `host_reachable` (R-17) + tunnel_down alert (R-16 R3) |
| `disk_free_gb` | number | `/var/lib/nodehive` volume |
| `disk_total_gb` | number | volume size; auto-corrects `disk_budget_gb` on first heartbeat (R-15) |
| `preflight_errors[]` | string[] | empty when healthy; non-empty → founder email (R3) |
| `drift[]` | object[] | `{instance_id?, kind}`: `vm-shut-off`, `vm-missing`, `vm-unreachable`, `orphan-cleaned`, `port-conflict`, `mass-orphan-blocked` — any entry → founder email (R3) |
| `images_ok[]` | string[] | image filenames present + sha-verified (rollout gating) |

**Heartbeat response (200):** `expected_instances[]` = `{instance_id, state, ssh_port,
gpu_pci_address}` for every non-DESTROYED/non-FAILED instance placed on this host. This is
the reconcile expectation channel; every power-loss recovery path consumes it.

**Command payloads (self-contained; agent never queries other endpoints):**
- `CREATE_VM`: `{vm_name, image_version, ssh_public_key, gpu_pci_address, ssh_port, vcpus, ram_mb, disk_gb}`.
  `vm_name` = instance UUID = host-side idempotency key. **No `hostname` field (R-09)** — the
  agent derives `nh-<first-8-hex-of-vm_name>`; that derivation IS the contract.
- `DELETE_VM`: `{vm_name, ssh_port}` (port so the agent removes its DNAT rule).
- `REBOOT_VM`: `{vm_name}`.
- CREATE ok `detail`: `{vm_ip, mac, host_key_fingerprints[]}` — control plane **stores
  fingerprints on the instance row (R-28)**.

**Scheduler (one goroutine, placements serialized).** Triggered inline after create + every
15 s over the REQUESTED partial index, oldest-first:
1. Eligible hosts: `status='ONLINE'` AND `last_heartbeat_at > now()-60s` AND instance_type
   matches AND ≥1 GPU AVAILABLE AND ≥1 free port in block AND **disk clause (R-15)**:
   `Σ shape_disk_gb of non-terminal instances + new shape_disk_gb ≤ disk_budget_gb` AND last
   `disk_free_gb > 75`.
2. **Admin pin (R-13):** if the create carried `host_id` (is_admin only), bypass spread-first
   and place on the named host even when DRAINING (gates burn-in + image canary). All other
   eligibility checks still apply.
3. Rank: active-instance count ASC, then `created_at` ASC (spread-first — a prosumer host is
   the failure domain).
4. On the chosen host: lowest `pci_address` among AVAILABLE GPUs; **port by per-host cursor
   (R-11)**: `(last allocated port)+1`, wrap at block end, skipping ports held by active
   instances — avoids immediate recycling → host-key-changed scares.
5. `image_version` stamped from the `images` row with `status='CURRENT'` (R-10).
6. Single allocation transaction (GPU claim → instance UPDATE → CREATE_VM INSERT
   `max_attempts=3` (R-14) → event). Partial unique `(host_id, ssh_port)` and the
   one-in-flight-command unique make double allocation a constraint violation, not a bug.

**Sweepers (same goroutine, every 15 s, idempotent single UPDATEs, restart-safe):**
1. Place REQUESTED.
2. REQUESTED past `requeue_deadline` (10 min) or `placement_attempts ≥ 3` → FAILED(`no_capacity`).
3. ACKED commands with no result for 10 min → PENDING if `attempts < max` else FAILED.
4. Hosts `status='ONLINE'` silent > 60 s → OFFLINE.
5. Purge expired sessions; purge expired email-verification tokens.
6. **R2 dead-host exits (R-16)** — keyed to heartbeat staleness so DRAINING hosts are covered
   too: instance PROVISIONING with host unreachable > 30 min → FAILED(`host_lost_mid_provision`),
   GPU→FAULTY; instance DELETING with host unreachable > 24 h → FAILED, GPU→FAULTY.

**Alerter (in-monolith loop, 1-min cycle; R-16 R3 + R-36):** founder email (SES) on:
`wg_handshake_age_s > 300` while heartbeats flow (`host.tunnel_down`), non-empty
`preflight_errors`, any `drift[]` entry (esp. `mass-orphan-blocked`, `port-conflict`), any
instance entering FAILED, disk watermarks (`host.disk_warn` < 150 GB/15%; CRITICAL < 75 GB/8%
also stops placement; EMERGENCY < 20 GB alerts every heartbeat), host OFFLINE > 5 min, CP-VPS
disk > 80%. **Every cycle pings a healthchecks.io dead-man check** — a wedged alerter is
itself alerted (R-36).

**Auth design (R-01 final):**

| Principal | Mechanism | Hardening |
|---|---|---|
| Customer (dashboard) | `nh_session` cookie: 256-bit CSPRNG, SHA-256 at rest, 30-day sliding | HttpOnly/Secure/SameSite=Lax; HSTS; **all sessions invalidated on password change** |
| Customer (API) | `Bearer nh_live_<32B base62>`, hash at rest, shown once | revocable; `last_used_at`; secret-scanning prefix |
| Admin | same accounts table, `is_admin=true` via SQL | password ≥ 16 chars; exactly one admin at launch |
| Host agent | enroll `nh_enroll_<32B>` (72 h TTL, single-use, hash nulled at register) → steady `nh_host_<32B>` bearer, hash at rest | **fast revoke endpoint (R-18)**; token scoped to its host on every query |
| Passwords | argon2id (64 MB, t=3), min 10 chars, no composition rules | **email verification required before first SSH key / first instance**; password reset: founder-manual, ONLY after reply from the registered (verified) address, reset delivered only to that address (F-CP-3 floor) |

Open signup, `instance_quota=1` default; founder raises after contact. Tokens never logged
(`Authorization` + `token` fields redacted in request logs). Dashboard pages ship a CSP
header and template auto-escaping (customer-controlled instance `name` is rendered — R-37).

### 2.2 Postgres 16

Apt package, localhost/unix-socket only, peer auth. Schema in §6. Migrations: numbered SQL,
**additive-only (expand/contract)** — rollback is a symlink flip, never a migration rollback.

### 2.3 Host agent (`nodehived`)

One Go binary, one systemd unit (`Restart=always`, `RestartSec=5`), runs as root (virsh/nft/wg).
Modules: supervisor, preflight, imagesync, enroller, heartbeater, poller, executor (strictly
serial), journal, virtshim (D3 shell-outs), netshim, wgwatch, probe, reconciler, resultq.

Naming contract (load-bearing): domain + libvirt UUID = `nh-<instance_id>` / `<instance_id>`;
instance dir `/var/lib/nodehive/instances/<id>/{disk.qcow2, seed.iso, nvram.fd, domain.xml}`;
MAC `52:54:00:` + last 3 UUID bytes; VM IP `192.168.122.(100+gpu_slot)` via libvirt DHCP
**static reservation** (never lease-sniffing — R-22).

Key contracts (full pipelines in §3):
- **netshim** owns nft table `inet nodehive` ONLY (per-VM DNAT + forward-accept, chain
  priority filter−1, MSS clamp), atomically rebuilt (`nft -f`) from `expected_instances` at
  reconcile and the 5-min audit. **NO on-disk persistence — `/etc/nodehive/rules.nft` is
  DELETED (R-20)**; reconcile is the persistence mechanism. The 5-min audit MUST also assert
  `inet nodehive_base` exists and matches (F-HA-2).
- **PORT_CONFLICT guard:** an existing DNAT rule for the assigned port pointing at a different
  IP → hard error + drift; never overwrite, never pick another port.
- **journal** (`/var/lib/nodehive/journal/<command_id>.json`, append-only): retains **full
  CREATE_VM payloads**, **90-day retention**, **published stable file format** (R-35) — the
  DB-restore journal-replay runbook depends on all three. Written at `received` BEFORE the
  first side-effecting step.
- **imagesync:** download to `<filename>.partial` (HTTP Range resume) → fsync → sha256 vs
  config → atomic rename → `chattr +i`; stale `.partial` > 24 h GC'd (R-35). Never deletes an
  image any overlay still references (`qemu-img info --backing-chain`).
- **R1 mass-orphan cap (R-16):** reconcile refuses to orphan-clean **more than 1 instance per
  pass** (or ANY instance when the expectation's timestamp predates the journal's newest
  CREATE): deletes nothing, emits `mass-orphan-blocked` drift, alert rides every heartbeat
  until founder ack. The single technical backstop against a stale DB restore mass-deleting
  customer VMs. Cap of exactly 1 confirmed for V1 (1–2 GPU hosts).
- **wgwatch:** every 60 s reads `wg show wg0 latest-handshakes`; age > 180 s → bounce
  `wg-quick down/up wg0`; exports `wg_handshake_age_s`.
- **probe:** readiness = TCP banner `SSH-2.0` at the reserved `vm_ip:22` (locked: never
  "domain started"); also runs `ssh-keyscan` for fingerprints. **Rejects `virsh domifaddr`
  mismatches vs the reserved IP (R-23).**
- **401 handling:** log `AUTH REVOKED`, stop executing, retry every 5 min; founder re-enrolls
  (pairs with R-18 fast revoke).
- Idempotency: `command_id` end-to-end dedupe via journal; redelivered CREATE → if SSH probe
  passes report journaled `ok`, else full DELETE body + rebuild (never patch a half-built VM);
  DELETE idempotent by construction; REBOOT naturally idempotent.

Config `/etc/nodehive/agent.yaml` (installer-written, founder-edited only): control_plane_url,
enrollment_token, wg_interface, state_dir, `images[{filename, sha256, url}]`,
`gpus[{pci_address, audio_pci_address, model, vram_mb}]` (founder-entered at curation — a
vfio-bound GPU cannot be queried), log_level. No shape block (shapes arrive in every
CREATE_VM, D6). Agent-written state: `identity.json`, `agent.token` (0600), `journal/`.

### 2.4 Host installer

Founder-run over SSH at onboarding. Hard gates: IOMMU groups clean, GPUs on vfio-pci,
virt-host-validate passes. Installs libvirt stack + agent binary (**verifying the
CI-published sha256 before install; installed sha recorded per host — R-37**), generates the
WG keypair, writes `/etc/wireguard/wg0.conf` + `agent.yaml`, prints the WG pubkey for the
founder's gateway-peer step. Writes and enables:
- `/etc/nodehive/base.nft` → nft table `inet nodehive_base` (security H4/H5/H6 — §5.4),
  persisted, loaded at boot by `nftables.service` (R-20).
- the libvirt `default` network with `<port isolated='yes'/>` (H6) — same subnet/NAT/DHCP
  semantics as stock.

### 2.5 Gateway VPS

Ubuntu 24.04 CX22, static IPv4, `gw.nodehive.io`. WireGuard hub (10.77.0.0/24) + static nft
DNAT blocks + SNAT/masquerade + connection-metadata logging (ulogd2, 30-day retention timer).
No web server, no agent, no DB, no TLS (SSH crypto is end-to-end). Provisioned by
`provision-gateway.sh` (networking runbook scripted; rebuildable < 30 min — that is the V1
"HA" story). Config repo-mirrored with **`PrivateKey = __FROM_OFFLINE_KEYSTORE__` placeholder
in git; raw key only on-box (0600) + founder offline keystore (R-38)**. Change rule:
repo first, box second; monthly drift diff. Two timers: `nodehive-gwlog-retention.timer`
(daily 30-day delete), `nodehive-gwping.timer` (5-min healthchecks.io dead-man — outbound
curl only, compatible with "no runtime gateway agent"). Full ruleset in §5.3.

### 2.6 VM stack (golden image, domain XML, cloud-init)

**Domain XML (vm-infra, canonical):** q35 + OVMF (secure boot off), per-VM NVRAM copy,
`<memoryBacking><locked/>`, cpu host-passthrough, features acpi+apic only (**no kvm-hidden,
no vendor-id spoofing — cut; define-from-XML stands for: rom bar off, video none,
multifunction hostdev — R-22**), both GPU functions as `managed='no'` hostdevs on one guest
slot (multifunction), `<rom bar='off'/>`, root disk qcow2 overlay virtio `cache='none'
io='native' discard='unmap'` **with `error_policy='enospace'` (R-24 — libvirt enum value, not `enospc`; host ENOSPC pauses the
guest instead of corrupting it)**, seed.iso SATA cdrom readonly, boot hd only, virtio NIC on
`default` network with deterministic MAC **and libvirt nwfilter `clean-traffic` (R-23 — no
MAC/IP/ARP spoofing)**, no graphics `<video type='none'/>`, one pty serial (ttyS0), no
memballoon, on_poweroff/on_reboot/on_crash = destroy/restart/destroy.

**Golden image:** `nodehive-ubuntu2404-nv<driver>-v<N>.qcow2`, immutable forever, `.sha256`
sidecar. Build: Ubuntu noble cloud image → 30 G qcow2 → nvidia-driver-550-server +
headers (held; unattended-upgrades disabled in guest) → nouveau blacklist → sshd drop-in:
`PasswordAuthentication no`, `PermitRootLogin no`, **`ClientAliveInterval 60`,
`ClientAliveCountMax 10` (R-24)** → headless smoke-boot gate → virt-sysprep → sparsify →
checksum → publish. GPU release gate per version: real instance, in-guest `nvidia-smi`
correct, before schedulable.

**Cloud-init (NoCloud seed, label `cidata`):** exactly three template variables —
`{{instance_id}}`, `{{short_id}}`, `{{ssh_public_key}}`. meta-data: `instance-id:
nh-<instance_id>`, `local-hostname: nh-<short_id>`. user-data: single `ubuntu` user,
NOPASSWD sudo, `lock_passwd: true`, the one customer key, `ssh_pwauth: false`,
`disable_root: true`, growpart/resizefs, no package update/upgrade, nothing else. SSH-key
injection guard (H8): single line matching
`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-[a-z0-9-]+) [A-Za-z0-9+/=]+( [^\r\n]*)?$`, enforced at API
AND agent.

**Host qualification (vm-infra + R-24):** 8c/16t CPU w/ VT-x/SVM + IOMMU; 32 GB RAM (64
preferred); NVMe with free disk ≥ **100 GB + shape_disk_gb × rentable GPUs** (replaces flat
1 TB); NVIDIA Ampere/Ada ≥ 8 GB VRAM, exactly 2 PCI functions (**Turing rejected**); display
on iGPU/different GPU; GPU+audio alone in IOMMU group (**no ACS override ever** —
disqualify); UEFI GOP vBIOS; GPU-reset soundness ×3; uplink ≥ **50 Mbps** (R-26); Ubuntu
24.04 Server headless, unattended-upgrades on; 24/7 power commitment.

### 2.7 Image registry + storage lifecycle

`images` table (§6) is the **single source of image truth (R-10)**; one-CURRENT partial
unique index fleet-wide (rider: becomes per-class CURRENT if a second class ever needs a
different image line). Origin: Cloudflare R2 `nodehive-images` (public, zero secrets in
images) at `images.nodehive.io`; private `nodehive-backups` bucket with separate token.
Rollout: upload → registry INSERT TESTING → canary on one host (admin-pinned instance,
R-13) → fleet config push → **CURRENT flip LAST** (scheduler must never reference an image a
host lacks; `images_ok[]` heartbeat field gates). Rollback: single-tx flip back + REVOKED;
running instances untouched (overlays pin the old file). Host carries ≤ 3 images.

Disk accounting: **reserve-as-if-full** — capacity math charges every active instance its
full `disk_gb`; fixed 100 GB reserve; watermarks WARN/CRITICAL/EMERGENCY per §2.1 alerter.
Deletion guarantee: unlink-on-DESTROY, no copies anywhere, **no secure wipe** (disclosed);
backing-chain safety enforced mechanically.

**Backups:** hourly `pg_dump -Fc` → `pg_restore --list` integrity gate → age-encrypt
(founder public key; private key offline only) → rclone to R2 → healthchecks ping → prune
(hourly 48 h / daily 30 d / monthly 12 mo). RPO 1 h / RTO 1 h. **Restore order is
load-bearing:** restore DB → do NOT start the API → journal-replay the loss window from host
agents (full CREATE payloads, R-35) → verify journal-derived live set == restored
non-terminal set → start API → watch first reconcile for zero `orphan-cleaned`. R1 cap is
the technical backstop. Monthly restore drill; quarterly journal-replay game-day.

### 2.8 Dashboard (customer + founder admin)

Server-rendered HTML + minimal JS (copy buttons, 5 s polling on transitional states, 60 s on
RUNNING), one CSS framework, no SPA. Served by the monolith on `api.nodehive.io` (R-29).
Screens: signup/signin, instances list, instance detail (SSH command + **host-key
fingerprints (R-28)** + `ServerAliveInterval 30` tip + Force-reboot + typed-confirm delete),
create form (**one RTX 4090 card** — R-06: `28 vCPU / 48 GB RAM / 500 GB NVMe`, `$0.60/hr`
placeholder, live `available_count`, disclosure checkbox blocks submit), SSH keys (max 5),
API token (**no prefix display — R-27**), founder-only `/admin/hosts` (**host dashboard =
admin surface only; self-serve is a documented seam — R-27**) with onboarding wizard
(**token copy: `nh_enroll_`, "valid 72 h"; uplink "50 Mbps+" — R-26**), heartbeat-health
panel (G4 fields), DRAINING toggle, retire flow.
Display rules: **created-at age, never "uptime" (R-27)**; UNREACHABLE badge from
`host_reachable`; unreachable-hours copy says **"credited on your weekly statement" — the
word "automatically" is BANNED (R-25)**; reboot success = **inline banner, not toast**;
UNREACHABLE-flip test budget **≤ 120 s** (R-27). Accepted gaps: no earnings endpoint (G5),
no admin instance list / bulk ops (G6) — psql + runbooks.

### 2.9 Marketing site + docs

Static: `nodehive.io` (landing, /pricing, /hosts, /terms) on Cloudflare Pages;
`docs.nodehive.io` MkDocs+Material. Nav: `NodeHive · Pricing · Docs · Hosts · [Sign in]`
(**Hosts kept, status link CUT — R-26**). Hero terminal hostname `nh-<short8>` form. Single
public contact **hello@nodehive.io** everywhere (R-26). Pricing card prints the gpu.c1-derived
shape (R-05) and the placeholder $0.60/hr gated on founder sign-off; **no RTX 3090 price
exists anywhere (R-04)**. Trust box + interruption semantics verbatim (locked). Banned-claims
table enforced by CI grep. **Docs Lead is the copy registry of record (R-26):** source-comment
+ CI-grep machinery extends to ALL public surfaces (site, dashboard strings, docs) with an
allowlist/marker so locked negations ("NOT backed up") don't false-positive.
Docs scope: public API reference covers **customer /v1 only** (agent/admin internal — R-39);
same-PR docs-sync rule is binding on control-plane changes; host runbook lives behind the
acceptance-email link (unindexed); D1/D7 print `rtx4090.1x` and the R-05 shape; pre-written
degraded fingerprint copy held in case R-28 slips.

### 2.10 Test estate

- **mockhived** — the ONE protocol fixture (R-31), owned by Integration Testing Lead, QA's
  failure-mode vocabulary merged as the control-file vocabulary (`fail-create-once`,
  `fail-create-always`, `ack-then-die`, `duplicate-result`, `slow-create:<s>`,
  `report-drift:<kind>`). Conformance-pinned to the §2.1 agent field tables; protocol change
  = mock + tests updated in the same PR. QA TE-0 consumes it; the separate "fake agent" spec
  is retired.
- Tiers: TE-0 (CI, mockhived, every merge — this is also the compensating RUNNING proof for
  deploys, R-36), TE-1 (FX705DD live-Linux; **gpu.dev0 2 vCPU/3 GB/20 GB sanctioned
  TE-1-only; control plane runs off-box — R-33**), TE-2 (first curated host).
- **Host Go-Live Gate (R-31)** — owned by QA Lead, THE single gate and the precondition for
  the founder's DRAINING→ONLINE PATCH (R-12): IT journeys J09+J01+J05+J08+J10 green on that
  host + the 24 h GPU burn-in (folded in as a mandatory row) + FI chaos subset (power-loss
  idle, agent crash, WG drop, disk full) + the security checklist's per-host rows (IOMMU
  evidence archived, `nodehive_base` active, `aa-status`).
- Mandatory additions (R-32): QA **neighbor-survives-churn** (two RUNNING instances on one
  host; churn one; survivor's SSH stays live through atomic nft rebuilds — the single test
  that would otherwise let a broken V1 ship), R1 stale-DB test (zero deletions +
  `mass-orphan-blocked`), F1–F9 regression row with cadence ownership, TE-0 alert-path test
  (injected drift → alerter emits email). IT: wedged-guest reboot variant (sysrq-c →
  `virsh reset`; terminal failure = error-no-cleanup), F3 split-brain journey in J10's
  family, F7 CP-outage as a Gate-launch row. FI: REBOOT_VM rows (F10a power-loss/agent-crash
  mid-reboot; F10b terminal reboot failure leaves RUNNING + founder event) and the
  DRAINING-host-dies case; CP-1b keyed to agent pipeline/journal edits; `inet chaos` nft
  table sanctioned as a third, **test-only** owner (R-20).
- **Timing budgets (R-33, ratified):** create API < 2 s; SCHEDULED ≤ 20 s; RUNNING p50
  ≤ 5 min / hard fail 8 min; SSH connect ≤ 10 s; hard-reboot SSH-back ≤ 4 min; DESTROYED
  ≤ 2 min; no-capacity FAILED at 10 min ± 20 s; signup-to-SSH ≤ 10 min. Customer copy stays
  "usually under 5 minutes."

### 2.11 CI/CD + deploy

GitHub private monorepo (`/controlplane /agent /dashboard /migrations /ops`), **2FA + branch
protection on main (R-37)**. PR: fmt/vet/unit + migrations-on-scratch-Postgres (CI
containers are tooling, allowed — "no containers" is product-architecture only, R-36) +
secret-pattern grep + forbidden-words copy grep (with allowlist, R-26/R-39) + Tier-A
mockhived RUNNING. Merge → build versioned artifacts (`git describe`) + **publish sha256
(verified at agent install, recorded per host — R-37)** → auto-deploy staging → smoke suite.
Prod: founder `workflow_dispatch` via a **protected GitHub environment with required
reviewer; deploy SSH key restricted by forced command (R-36/R-37)**. Releases under
`/opt/nodehive/releases/<sha>` with `current` symlink; additive-only migrations; rollback =
symlink flip + restart (< 60 s). Staging = one CX22 with CP+gateway co-resident, laptop as
the one (intermittent) staging host; nightly full-path check, **silence > 3 days is itself
an alert (R-36)**.

### 2.12 Monitoring

UptimeRobot **paid 1-minute checks** (~$8/mo; detection budgets honest — R-36): `/healthz`
(PAGE on 2 consecutive fails), TLS expiry. healthchecks.io: backup ping, gateway dead-man
(PAGE > 10 min), gw log-retention, **alerter dead-man (R-36)**, drill reminders. In-monolith
alerter per §2.1. SES (production access + domain verification in founder setup — R-36) for
all alert email. Founder phone = pager (2 PAGE alerts: API down, gateway dead). Budget total
≈ $28.50/mo, under the $35 ceiling.

---

## 3. End-to-end flows

### 3.1 Instance create (API call → SSH-ready)

1. Customer (verified email, under quota) → `POST /v1/instances {ssh_key_id, instance_type:"rtx4090.1x", name}` → 201, row REQUESTED, `requeue_deadline=now()+10min`, key text snapshotted onto the row, scheduler nudged, event.
2. Scheduler pass: eligibility filter (ONLINE + heartbeat fresh + GPU AVAILABLE + free port + R-15 disk clause), spread-first rank (or R-13 admin pin). Allocation tx: GPU→ALLOCATED; `ssh_port` = per-host cursor (R-11); `image_version` stamped from images.CURRENT (R-10); instance→SCHEDULED (`placement_attempts+1`); CREATE_VM inserted PENDING (`max_attempts=3`, R-14); event. Budget: ≤ 20 s.
3. Agent long-poll delivers the command → server marks ACKED, `attempts+1` → instance→PROVISIONING.
4. Agent CREATE pipeline (journal `received`→`started` first; ANY step failure ⇒ journal step, run the **full DELETE body**, report `error` + step + 4 KB stderr tail — no partial VM ever survives):
   1. **preconditions** — GPU in config + vfio-bound + not held locally; image present + sha256 ok; disk headroom (`disk_free_gb ≥ disk_gb/4 + 20`); port inside block; key matches the H8 regex; domain absent (else idempotency: probe-pass → journaled `ok`).
   2. **workspace** — `mkdir -p /var/lib/nodehive/instances/<vm_name>`.
   3. **overlay** — `qemu-img create -f qcow2 -b <image> -F qcow2 disk.qcow2 500G` (D4; golden never written).
   4. **seed** — render user-data/meta-data (3 variables only); `cloud-localds seed.iso …` (NoCloud, `cidata`).
   5. **nvram** — copy `OVMF_VARS_4M.fd`.
   6. **dhcp-reservation** — deterministic MAC (`52:54:00:`+UUID tail) → `192.168.122.(100+gpu_slot)` via `virsh net-update … ip-dhcp-host --live --config`. Never lease-sniffing.
   7. **define+start** — render domain.xml (q35/OVMF/host-passthrough/both hostdevs managed='no'/rom bar off/video none/nwfilter clean-traffic/enospace policy); `virsh define`; **`virsh autostart nh-<id>` (R-34)**; `virsh start`. On fail attach last 50 qemu log lines.
   8. **dnat** — netshim adds to `inet nodehive` in one atomic transaction: prerouting `iif wg0 tcp dport <ssh_port> dnat to <vm_ip>:22` + forward accept (`ct status dnat`, priority filter−1 so libvirt's reject never wins). PORT_CONFLICT guard: existing rule → different IP = hard error, never overwrite. No file persisted (R-20).
   9. **ssh-ready** — probe reserved `<vm_ip>:22` every 5 s for `SSH-2.0` banner; **reject `virsh domifaddr` mismatch (R-23)**; deadline 180 s from start.
   10. **keyscan** — `ssh-keyscan <vm_ip>` → SHA256 fingerprints (non-fatal if empty).
   11. **report** — journal `ok` + `{vm_ip, mac, host_key_fingerprints}`; resultq POSTs until 2xx.
5. Control plane: first result wins → command DONE → instance→RUNNING; **fingerprints stored and surfaced on `GET /v1/instances/:id` (R-28)**; `ssh_command` renders `ssh ubuntu@gw.nodehive.io -p <port>`; `instance.running` event (billing seam).
6. Customer dashboard (5 s poll) shows RUNNING + SSH command + fingerprint block; customer connects via gateway DNAT → WG → host DNAT → VM:22; verifies fingerprint on first connect. Budget: p50 ≤ 5 min, hard fail 8 min; SSH connect ≤ 10 s.

Failure branches: terminal CREATE failure (3 attempts) with healthy host → resources freed, REQUESTED if `placement_attempts < 3` else FAILED; host OFFLINE while CREATE un-ACKED → command FAILED(`host_offline`), GPU+port freed, requeue; once ACKED on a host that dies → never re-placed elsewhere (zombie-prevention) — wait for host return or the R2 30-min sweeper → FAILED(`host_lost_mid_provision`), GPU FAULTY.

### 3.2 Instance delete

1. `DELETE /v1/instances/:id` → 202.
2. By current state:
   - REQUESTED → DESTROYED immediately (nothing allocated).
   - SCHEDULED/PROVISIONING → `delete_requested=true`; **no DELETE_VM while CREATE_VM is in flight** (one-in-flight unique). On CREATE terminal: DONE → insert DELETE_VM, state→DELETING; FAILED → DESTROYED (resources already freed).
   - RUNNING → DELETING; insert DELETE_VM (`max_attempts=5`); `instance.deleting` event (billing stop).
   - During an in-flight REBOOT_VM → **DELETE waits for the reboot to reach terminal status** (R-02; worst case ~30 min with 10-min sweeps), then proceeds.
   - FAILED → DESTROYED (resources were freed at failure time).
3. Agent DELETE pipeline (every step tolerates absence; port dies before the VM): dnat-remove (atomic table rewrite) → `virsh destroy` → `virsh undefine --nvram` → dhcp-unreserve → `rm -rf` workspace (plain rm — disclosed) → report `ok`.
4. DELETE_VM DONE → DESTROYED; GPU→AVAILABLE; port freed (partial unique ignores terminal states); `destroyed_at`. Budget ≤ 2 min.
5. DELETE_VM terminally FAILED (5 attempts) → instance FAILED, **GPU→FAULTY** (never reallocate a GPU we could not clean), founder event. Host unreachable > 24 h while DELETING → same outcome via R2 sweeper.

### 3.3 Instance reboot (R-02 — hard reboot ships)

1. `POST /v1/instances/:id/reboot` (owner-scoped). Instance not RUNNING → 409. Another command PENDING/ACKED → `409 command_in_flight`.
2. Insert REBOOT_VM (`max_attempts=3`, payload `{vm_name}`); instance state does NOT change (RUNNING→RUNNING).
3. Agent pipeline: domain running → `virsh reset` (power-pull); shut off → `virsh start` (covers in-guest poweroff — the Force-reboot button doubles as power-on); missing → `error vm-missing`. Then re-probe the SSH banner, 180 s deadline. **Probe failure = `error ssh-not-ready` with NO cleanup** — VM and customer disk are left alone.
4. DONE → inline success banner; SSH back ≤ 4 min budget. Terminal failure (3 attempts) → **instance stays RUNNING + founder event + customer-visible error** ("Couldn't reboot: … The VM was not affected.").
5. UI hint precedes the button: "VM unresponsive? Try `sudo reboot` inside the VM first."

### 3.4 Host enrollment (application → ONLINE)

1. Application form → founder triage → 30-min curation call (KYC, live `lspci`/`free -h`/speedtest, expectations; qualification checklist §2.6 incl. 50 Mbps and the disk formula).
2. Founder → `POST /v1/admin/hosts {name, instance_type, port_block_start, disk_budget_gb}` → host row ENROLLING; `nh_enroll_` token shown once (72 h TTL, single-use); port block + derived WG IP reserved.
3. Acceptance email: Host Agreement + host runbook link (unindexed) + token out-of-band.
4. Host preps per VFIO runbook (BIOS, kernel cmdline, vfio-pci softdep, reboot, IOMMU-group verification — shared group = disqualified, no ACS override). Founder runs the installer over SSH: hard gates, **agent sha256 verify (R-37)**, WG keypair, `base.nft` + port-isolated network (R-20/H6), prints WG pubkey.
5. Agent starts → preflight + imagesync (golden image ~12–15 min at 50 Mbps) → `POST /agent/register` → **host lands DRAINING (R-12)**; enrollment token hash nulled (burn-on-use); enrollment event **prints the expected `wg_pubkey`** for the founder to compare against installer output (R-21/X-4).
6. Founder gateway step (~5 min, repo-first): append `[Peer]` stanza (AllowedIPs = host's /32) + the one ranged DNAT rule to the repo copies, apply with `wg syncconf` + `systemctl reload nftables`. Smoke test: `wg show` handshake; `nc -vz gw.nodehive.io <first block port>` increments the host nft counter.
7. **Host Go-Live Gate (R-31)** runs on this host using admin-pinned instances (R-13, works on DRAINING): J09 enrollment journey incl. in-guest H4/H5/H6 isolation probes + GPU-reset ×3; J01 golden path; J05 reboot; J08 fingerprints; J10 power-cycle; 24 h GPU burn-in; FI chaos subset (power-loss idle, agent crash, WG drop, disk full).
8. Gate green → founder `PATCH /v1/admin/hosts/:id {status:"ONLINE"}` → host is placement-eligible. (First heartbeat's `disk_total_gb` already auto-corrected `disk_budget_gb` — R-15.)

Failure handling: register 401 → `ENROLLMENT TOKEN REJECTED`, exit, founder reissues;
409 already_registered (lost identity) → manual re-enroll; preflight failures → register
anyway, errors ride every heartbeat, host never passes the gate.

### 3.5 Host death mid-instance (and recovery)

1. **Detection.** Heartbeats stop → sweeper flips ONLINE→OFFLINE at 60 s (founder email at 5 min). `host_reachable` = heartbeat fresh **AND** `wg_handshake_age_s < 300` (R-17) — so a WG-only failure (heartbeats fine, tunnel dead) ALSO flips it, plus a `host.tunnel_down` founder email (R-16 R3). No split-brain: the dashboard never shows a healthy RUNNING instance nobody can SSH into.
2. **RUNNING instances do NOT auto-transition** (locked): badge → UNREACHABLE, banner: unreachable hours are **credited on your weekly statement** (R-25; computed by the documented founder SQL query over heartbeats/events — per-host unreachable windows ∩ instance lifetimes; ships in the ops runbook; no endpoint).
3. **In-flight commands.**
   - CREATE_VM un-ACKED → command FAILED(`host_offline`), GPU+port freed, instance →REQUESTED (`placement_attempts+1`), placeable elsewhere.
   - CREATE_VM ACKED → instance stays PROVISIONING; never re-placed. Host returns: 10-min ACKED sweep redelivers; agent reconcile step 3 probes — pass → journaled `ok` → RUNNING; fail → DELETE body + error → redelivery rebuilds. Host never returns: **PROVISIONING + unreachable > 30 min → FAILED(`host_lost_mid_provision`), GPU→FAULTY (R-16 R2)** — customer sees honest failure, never waits forever.
   - DELETE_VM in flight → stays DELETING; billing already stopped. Host returns: DELETE re-runs idempotently → DESTROYED. Never returns: **DELETING + unreachable > 24 h → FAILED, GPU→FAULTY (R2)**.
   - REBOOT_VM in flight → re-probe on reconcile; terminal failure leaves RUNNING + founder event (F10 rows).
4. **Host returns (power back).** libvirt autostart boots domains (set at CREATE, R-34); agent starts → reconcile: interrupted commands via journal; orphans (≤ 1 per pass, R1 cap — more → `mass-orphan-blocked`, founder ack required); missing domains → `vm-missing` drift (agent never self-recreates); **atomic rebuild of the entire `inet nodehive` table from `expected_instances`** + re-assert DHCP reservations + re-probe SSH (reconcile is the persistence mechanism — R-20); audit asserts `nodehive_base` exists. First heartbeat → OFFLINE→ONLINE; drift settles empty. Budget: all VMs SSH-reachable ≤ 5 min after power back.
5. **DRAINING host dies** (R-32 case): status enum does not change (DRAINING is administrative); unreachability is judged on `last_heartbeat_at` + handshake age, so R2 sweepers and `host_reachable` apply identically; on return the host resumes DRAINING — never auto-ONLINE.
6. **Host never returns (hardware death):** founder decides; customers emailed per honesty posture (disk is permanently gone — printed semantics), instances deleted via customer flow/runbook, host PATCHed RETIRED once empty; **RETIRE event instructs gateway peer + DNAT removal (R-21)**; revoke-token if any doubt (R-18). Port block stays stranded (accepted, R-30).

---

## 4. Consolidated state machines

### 4.1 Instance — `REQUESTED → SCHEDULED → PROVISIONING → RUNNING → DELETING → DESTROYED` + `FAILED`

| From | Event | To | Side-effects |
|---|---|---|---|
| — | `POST /v1/instances` | REQUESTED | insert; key snapshot; `requeue_deadline=now()+10min`; nudge scheduler; event |
| REQUESTED | scheduler places (allocation tx) | SCHEDULED | GPU→ALLOCATED; port via per-host cursor; `image_version` from images.CURRENT; CREATE_VM PENDING (max 3) |
| REQUESTED | no capacity this pass | REQUESTED | retried every 15 s |
| REQUESTED | `requeue_deadline` passes OR `placement_attempts ≥ 3` | FAILED | `error_message="no_capacity"`; event (honest failure at 10 min) |
| REQUESTED | DELETE | DESTROYED | nothing allocated; `destroyed_at`; event |
| SCHEDULED | CREATE_VM delivered (ACKED) | PROVISIONING | event |
| SCHEDULED | host→OFFLINE while CREATE_VM un-ACKED | REQUESTED | command FAILED(`host_offline`); GPU+port freed; `placement_attempts+1` |
| PROVISIONING | CREATE_VM DONE (SSH banner verified) | RUNNING | fingerprints stored (R-28); `ssh_command` live; `instance.running` event (billing seam) |
| PROVISIONING | CREATE_VM terminally FAILED (healthy host) | REQUESTED if `placement_attempts<3` else FAILED | GPU+port freed (agent guarantees cleanup); `placement_attempts+1`; event |
| PROVISIONING | **host unreachable > 30 min (R2 sweeper)** | FAILED | `error_message="host_lost_mid_provision"`; **GPU→FAULTY**; founder event |
| SCHEDULED / PROVISIONING | DELETE | (unchanged) | `delete_requested=true`; on CREATE terminal: DONE→insert DELETE_VM, →DELETING; FAILED→DESTROYED |
| RUNNING | DELETE | DELETING | insert DELETE_VM (max 5); `instance.deleting` event (billing stop) |
| RUNNING | `POST :id/reboot` | RUNNING | insert REBOOT_VM (max 3) unless a command is in flight (→409). **No state change.** Terminal reboot failure: stays RUNNING + founder event + customer error |
| RUNNING | DELETE during in-flight REBOOT_VM | (unchanged) | `delete_requested=true`; DELETE_VM inserted at reboot terminal (R-02) |
| DELETING | DELETE_VM DONE | DESTROYED | GPU→AVAILABLE; port freed; `destroyed_at`; event |
| DELETING | DELETE_VM terminally FAILED | FAILED | **GPU→FAULTY**; founder event; manual intervention |
| DELETING | **host unreachable > 24 h (R2 sweeper)** | FAILED | **GPU→FAULTY**; founder event |
| FAILED | DELETE | DESTROYED | resources freed at failure time; `destroyed_at` |
| DESTROYED / FAILED-after-delete | any customer action | — | terminal; 409 |

Host death does NOT auto-transition RUNNING instances (data path may outlive the control
channel); `host_reachable=false` is surfaced; founder decides. Automatic eviction DEFERRED.

### 4.2 Host — `ENROLLING / ONLINE / OFFLINE / DRAINING / RETIRED`

| From | Event | To | Side-effects |
|---|---|---|---|
| — | `POST /v1/admin/hosts` | ENROLLING | row + `nh_enroll_` token (72 h TTL, single-use); port block (and derived WG IP) reserved; `disk_budget_gb` recorded |
| ENROLLING | valid `/agent/register` | **DRAINING (R-12)** | store wg_pubkey + GPU inventory (AVAILABLE); issue agent token; null+burn enrollment token; event prints expected wg_pubkey (R-21) + reminds founder: gateway peer + DNAT + smoke test + **Host Go-Live Gate** |
| DRAINING | founder PATCH ONLINE (gate passed) | ONLINE | placement-eligible |
| ONLINE | no heartbeat 60 s (sweeper) | OFFLINE | event; excluded from placement; un-ACKED CREATE_VMs requeued |
| OFFLINE | heartbeat received | ONLINE | event; queued DELETE_VMs flow again |
| ONLINE / OFFLINE | PATCH DRAINING | DRAINING | no new placements (admin pin R-13 excepted); existing instances + pending commands continue |
| DRAINING | heartbeat silence | DRAINING | status is administrative; unreachability judged on `last_heartbeat_at`/handshake age — R2 sweepers + `host_reachable` apply; on return host resumes DRAINING (never auto-ONLINE) |
| DRAINING | PATCH RETIRED, zero active instances | RETIRED | terminal; agent token revoked; gpus→FAULTY; **RETIRE event instructs gateway peer + DNAT removal (R-21)**; port block stays reserved (stranding accepted, R-30) |
| DRAINING | PATCH RETIRED with active instances | — | `409 has_active_instances` |
| any non-RETIRED | `POST :id/revoke-token` (R-18) | (unchanged) | `agent_token_hash` nulled immediately; agent 401s → halts; re-enroll path |

Heartbeat reconcile mismatch (`running_vms` vs expectation) emits an event/alert only — the
agent's reconcile owns correction; V1 control-plane action = alert.

### 4.3 Command — `PENDING / ACKED / DONE / FAILED`; types `CREATE_VM | DELETE_VM | REBOOT_VM`

max_attempts: **CREATE_VM = 3 (R-14)** · DELETE_VM = 5 · REBOOT_VM = 3.

| From | Event | To | Side-effects |
|---|---|---|---|
| PENDING | delivered via long-poll | ACKED | `acked_at`; `attempts+1`; CREATE_VM drives SCHEDULED→PROVISIONING |
| ACKED | result `ok` | DONE | store result; drive instance transition; replay-safe |
| ACKED | result `error`, `attempts < max` | PENDING | redelivered next poll (agent pipelines idempotent) |
| ACKED | result `error`, `attempts = max` | FAILED | drive instance transition (CREATE→requeue/FAILED; DELETE→FAILED+GPU FAULTY; REBOOT→instance stays RUNNING + founder event) |
| ACKED | no result 10 min (sweeper) | PENDING if `attempts<max` else FAILED | covers agent crash / lost responses mid-command |
| PENDING | instance requeued off this host | FAILED | `error_message="host_offline"` |
| DONE / FAILED | duplicate result POST | — | 200 no-op (first-result-wins, locked) |

Partial unique `(instance_id) WHERE status IN ('PENDING','ACKED')` ⇒ at most one in-flight
command per instance — create/delete/reboot ordering races are impossible by construction
(this is what makes the reboot 409 and the DELETE-waits rule mechanical).

---

## 5. Network + port plan

### 5.1 Addressing (control-plane `hosts` table is the single allocator)

| Thing | Value | Rule |
|---|---|---|
| WG subnet | `10.77.0.0/24` | avoids 10.0/10.8 VPN defaults and 192.168.122/24 |
| Gateway WG IP | `10.77.0.1/24` | fixed forever |
| Host n WG IP | `10.77.0.(9+n)`, n = `(port_block_start−20000)/1000 + 1` | **derived from `port_block_start`, never stored separately** — one allocator, no drift |
| Host n port block | `port_block_start … +999` (host 1: 20000–20999) | `UNIQUE`, `% 1000 = 0`, `≥ 20000`, **`≤ 59000` (R-11)** — cap 40 hosts inside the gateway accept range |
| VM IP on host | `192.168.122.(100+gpu_slot)` via libvirt DHCP **static reservation** (deterministic MAC) | never trust a dynamic lease (R-22) |
| Customer endpoint | `gw.nodehive.io` A record TTL 300 | port from instance record |
| WG MTU | 1380 on gateway + all hosts; MSS clamp at both forward hops | PPPoE-safe; kills PMTU blackholes for pure-TCP SSH |
| Gateway admin SSH | TCP 22, founder-IP allowlist | never inside the customer port range |
| AllowedIPs | gateway→host: that host's /32 only; host→gateway: `10.77.0.1/32` only | hosts can never reach each other or the host's LAN through the hub |
| Keepalive | `PersistentKeepalive = 25` host-side only | survives residential NAT/CGNAT; WG roaming heals IP changes in 25–75 s |

Gateway does full NAT: DNAT to host WG IP + SNAT/masquerade to `10.77.0.1` on wg0 egress
(prevents asymmetric routing via the host's residential default route). Hosts/VMs see all SSH
as coming from `10.77.0.1`; customer source IPs visible only at the gateway (logged 30 days
for abuse attribution, then deleted).

### 5.2 Port allocation

- **Allocator: the control plane, only, inside the allocation tx.** Agent never invents
  ports; gateway needs nothing (its rule is the whole range).
- **Selection: per-host cursor (R-11)** — last-allocated+1, wrap at block end, skip
  active-instance ports. Recycled ports (→ host-key-changed warnings) recur only after ~1000
  instances per host.
- Collision-proof: partial unique `(host_id, ssh_port) WHERE state NOT IN
  ('DESTROYED','FAILED')` + agent PORT_CONFLICT guard (never overwrite; human investigates).
- Reclaim: port frees the instant the row reaches DESTROYED/FAILED (agent removed DNAT before
  any terminal result; FAILED-release + PORT_CONFLICT pairing confirmed safe).
- Retired-host blocks are stranded — accepted at V1 scale (R-30).

### 5.3 Gateway ruleset (static; repo-mirrored; R-21 hardening applied)

- **input**: policy drop; accept lo, established/related, ICMP, `udp dport 51820`,
  `tcp dport 22 ip saddr @admin_allowlist`, **`iif <pub-if> tcp dport 20000-59999`** (the
  `iif` qualifier is mandatory — hosts must not reach this range via wg0).
- **forward**: policy drop; accept established/related; accept `iif <pub-if> oif wg0 ct state
  new tcp dport 20000-59999`; **drop `iif wg0` ct state new** (incl. wg0→wg0 — a compromised
  host reaches nothing); MSS clamp on SYNs.
- **prerouting**: one ranged rule per host: `iif <pub-if> tcp dport 20000-20999 dnat to
  10.77.0.10` (dport preserved).
- **postrouting**: `oif wg0 masquerade`.
- **logging**: new connections on 20000–59999 → ulogd2 (timestamp, src IP, dport); 30-day
  retention timer.

### 5.4 Host-side nftables — TWO tables, TWO owners (R-20), settled

| Table | Owner | Content | Persistence |
|---|---|---|---|
| `inet nodehive` | **agent (netshim)** | per-VM DNAT prerouting (`iif wg0 tcp dport <p> dnat to <vm_ip>:22`) + forward accept (`ct status dnat`) at priority **filter−1** (evaluates before libvirt's reject — the #1 trap, structurally closed); MSS clamp | **NONE on disk** — atomically rebuilt from `expected_instances` at reconcile + 5-min audit; `/etc/nodehive/rules.nft` deleted from the design |
| `inet nodehive_base` | **installer** | static isolation (H4/H5/H6 below), forward chain at priority filter−2 (drops evaluate before the agent's accepts) | `/etc/nodehive/base.nft`, loaded at boot by `nftables.service` |
| `inet chaos` | FI tests only | injection rules (e.g. drop UDP 51820) | test-session only; sanctioned third owner |

The agent's 5-min audit asserts BOTH tables (a flushed isolation table must not fail silent
while DNAT keeps working). Plus (R-21): **host `iif wg0` input drop** for everything except
established/related and DNAT-translated flows — unallocated block ports DNATed by the gateway
must never reach host-local services (break-glass SSH on 22 stays outside 20000–59999, which
is what keeps it reachable).

### 5.5 Guest isolation (the security-mandated fix — H4/H5/H6 + R-23, binding on the SSH path)

`/etc/nodehive/base.nft` (installer-written, agent-audited):

```
table inet nodehive_base {
  chain input {
    type filter hook input priority filter; policy accept;
    iifname "virbr0" udp dport 67 accept                              # DHCP to dnsmasq
    iifname "virbr0" meta l4proto { tcp, udp } th dport 53 accept     # DNS to dnsmasq
    iifname "virbr0" ct state established,related accept              # replies to host-initiated flows (agent SSH-ready probe); H4 intact
    iifname "virbr0" counter drop                                     # H4: no guest-initiated access to host services
    iifname "wg0" ct state established,related accept                 # R-21 host wg0 drop
    iifname "wg0" counter drop                                        #   (DNATed flows are forward-path)
  }
  chain forward {
    type filter hook forward priority filter - 2; policy accept;      # before agent's filter-1
    iifname "virbr0" tcp dport 25 counter drop                        # H5: spam brake
    iifname "virbr0" oifname "wg0" ct state new counter drop          # H5: no gateway pivot
    iifname "virbr0" ip daddr { 10.0.0.0/8, 172.16.0.0/12,
      192.168.0.0/16, 169.254.0.0/16 } ct state new counter drop      # H5: no LAN scan
  }
}
```

- **H4** guests reach NO host service except DHCP/DNS. The `ct state established,related accept` admits ONLY replies to host-initiated flows (the agent's SSH-ready probe to the guest, §3.1 step 9) — guest-initiated NEW connections to the host stay dropped. Test: from guest `nc 192.168.122.1 22` times out; lease renews; **host→guest probe succeeds** (the §5.5 H6 row). (Corrected 2026-06-13: the original block omitted this line and silently dropped the probe's return traffic, failing CREATE at ssh-ready on every real host.)
- **H5** guest egress = internet only (no RFC1918/link-local, no wg0 pivot, no tcp/25). Test: `ping 192.168.1.1` fails, `nc 10.77.0.1 22` fails, `nc -w3 <smtp> 25` fails, `curl https://example.com` works.
- **H6** VM↔VM blocked on the shared bridge: `<port isolated='yes'/>` in the libvirt network (installer applies; same NAT/subnet semantics). Test: peer-VM ping fails; host→VM probe passes.
- **R-23** guest NIC anti-spoof: libvirt nwfilter `clean-traffic` on the interface (no MAC/IP/ARP spoofing toward the host — closes the co-tenant DNAT-hijack residual on 2-GPU hosts); agent rejects `virsh domifaddr` mismatches.
- Return traffic for customer SSH (wg0→virbr0 DNAT) is established/related — unaffected.
- Other host-from-guest requirements ratified: H1 clean IOMMU group (disqualifying gate, no ACS override), H2 AppArmor/sVirt + unprivileged qemu + seccomp, H3 minimal virtual hardware, H7 host reserves ≥2 cores + 8 GB + memlock + disk headroom, H8 SSH key is the only guest-influenced string (regex at API + agent; **restated against the shipped command set incl. customer-triggered REBOOT_VM whose `{vm_name}` payload is server-generated — R-02**), H9 host unattended-upgrades mandatory.

### 5.6 Reachability + path engineering

- **`host_reachable` (R-17) = `last_heartbeat_at > now()−60s` AND latest
  `wg_handshake_age_s < 300`.** Control path is HTTPS, data path is WG; both must be healthy
  before the dashboard claims reachable. No new UX states — a truthier input to the badge.
- MTU 1380 + MSS clamp at both forward hops; regression signature: SSH connects, hangs on
  first full-size packet; diagnostic `ping -M do -s 1352 10.77.0.1`.
- Keepalives: WG 25 s (host-side); guest sshd `ClientAliveInterval 60`/`CountMax 10` (in the
  golden image, R-24); docs tip customers `ServerAliveInterval 30`.
- Readiness = SSH banner from the host to the reserved VM IP (locked). External end-to-end
  probe DEFERRED — the enrollment smoke test + layered detection covers V1.
- DNAT lifecycle: gateway layer = static ranged rule, founder-installed at onboarding,
  removed at retirement (R-21); host layer = agent-installed in CREATE step 8, removed in
  DELETE step 1 and on CREATE-failure cleanup, rebuilt from expectation at reconcile.

---

## 6. Data model (Postgres 16; enums = text + CHECK; all tables `created_at`, mutable ones `updated_at`)

**accounts** — `id uuid PK` · `email citext UNIQUE NOT NULL` · `password_hash text NOT NULL`
(argon2id) · **`email_verified_at timestamptz` (R-01)** · `is_admin bool DEFAULT false` ·
`instance_quota int DEFAULT 1` · `disabled_at`.

**email_verifications** — `token_hash text PK` · `account_id FK` · `expires_at` (24 h,
single-use).

**sessions** — `token_hash text PK` (SHA-256 of 256-bit random) · `account_id FK` ·
`expires_at`. All rows for an account deleted on password change. Index `(account_id)`.

**api_keys** — `id uuid PK` · `account_id FK` · `name` · `token_hash UNIQUE` ·
`last_used_at` · `revoked_at`.

**ssh_keys** — `id uuid PK` · `account_id FK` · `name` · `public_key` · `fingerprint`
(SHA-256). Unique `(account_id, fingerprint)`. **App-enforced cap: 5/account → 422 (R-19).**

**instance_types** — `id text PK` (**`rtx4090.1x`** — R-07) · `gpu_model` · `vcpus` ·
`ram_mb` · `disk_gb` · `price_usd_hour numeric(8,4)` (display only; founder-gated).
**No `image_version` column (R-10).** **Exactly ONE seed row at launch (R-06):**
`('rtx4090.1x','RTX 4090 24GB', 28, 49152, 500, 0.60)` per R-05. `gpu.a1/b1/c1` are internal
qualification vocabulary only — never printed to customers (R-07); `gpu.dev0` is a
TE-1-only fixture row, never customer-visible (R-33).

**images** (storage's table WINS — R-10) — `filename text PK` · `sha256 NOT NULL` ·
`driver_version` · `virtual_size_gb` · `file_size_mb` · `status CHECK IN
('TESTING','CURRENT','SUPERSEDED','REVOKED')` · `built_at` · `notes`. **Partial unique
`(status) WHERE status='CURRENT'`** — exactly one CURRENT fleet-wide (rider: per-class
CURRENT if a second class ever needs its own image line). Status flips are founder SQL.

**hosts** — `id uuid PK` · `name UNIQUE` · `status CHECK IN
('ENROLLING','ONLINE','OFFLINE','DRAINING','RETIRED')` · `instance_type_id FK` ·
`enrollment_token_hash` (nulled at register) · **`enrollment_token_expires_at` (72 h)** ·
`agent_token_hash UNIQUE` (nullable — R-18 revoke) · `wg_pubkey` · `port_block_start int
UNIQUE CHECK (port_block_start % 1000 = 0 AND port_block_start >= 20000 AND
port_block_start <= 59000)` (R-11) · `port_block_size DEFAULT 1000` · **`disk_budget_gb`
(founder figure, auto-corrected from first heartbeat `disk_total_gb` — R-15)** ·
`agent_version` · **`agent_sha256` (R-37)** · `last_heartbeat_at` · latest-heartbeat health
columns: `wg_handshake_age_s int` · `disk_free_gb` · `disk_total_gb` ·
`preflight_errors jsonb` · `drift jsonb` · `images_ok jsonb` (G4 surface + R-17 derivation).

**gpus** — `id uuid PK` · `host_id FK` · `pci_address` · `model` · `vram_mb` ·
`status CHECK IN ('AVAILABLE','ALLOCATED','FAULTY')`. Unique `(host_id, pci_address)`;
partial index `(host_id) WHERE status='AVAILABLE'`.

**instances** — `id uuid PK` · `account_id FK` · `name` · `state CHECK` (7 locked states) ·
`error_message` · `instance_type_id FK` · `image_version NOT NULL` (**stamped from
images.CURRENT at scheduling — R-10**) · `ssh_public_key NOT NULL` (snapshot) ·
**`host_key_fingerprints jsonb` (from CREATE result — R-28)** · `host_id FK NULL` ·
`gpu_id FK NULL` · `ssh_port int NULL` · `placement_attempts DEFAULT 0` ·
`delete_requested bool DEFAULT false` · `requeue_deadline` · `destroyed_at`.
Indexes: `(account_id, state)`; partial `(state) WHERE state='REQUESTED'`; partial
`(host_id) WHERE state NOT IN ('DESTROYED','FAILED')`; **partial unique `(host_id, ssh_port)
WHERE state NOT IN ('DESTROYED','FAILED')`** (port backstop). Rows keep host/gpu/port after
teardown for audit.

**commands** — `id uuid PK` · `host_id FK` · `instance_id FK` · **`type CHECK IN
('CREATE_VM','DELETE_VM','REBOOT_VM')` (R-02)** · `payload jsonb` · `status CHECK IN
('PENDING','ACKED','DONE','FAILED')` · `attempts DEFAULT 0` · **`max_attempts` (CREATE=3
(R-14), DELETE=5, REBOOT=3)** · `acked_at` · `finished_at` · `result jsonb` ·
`error_message`. **Partial unique `(instance_id) WHERE status IN ('PENDING','ACKED')`**
(one in-flight per instance). Partial index `(host_id) WHERE status IN ('PENDING','ACKED')`.

**events** — `id bigserial PK` · `occurred_at` · `actor_type` (customer|admin|agent|system) ·
`actor_id` · `entity_type` · `entity_id` · `event_type` · `payload jsonb`. Append-only (no
UPDATE/DELETE grants). **Internal only — no V1 API exposure (R-30).** This is the billing
seam: `instance.running`/`instance.deleting` events + host heartbeat history feed the
documented founder credit SQL (R-25) and the weekly statement.

---

## 7. V1 scope statement (one page)

**What V1 is.** A decentralized GPU cloud: customers rent SSH-accessible whole-GPU Ubuntu
24.04 VMs running on curated, KYC'd prosumer Linux hosts. `ssh ubuntu@gw.nodehive.io -p
<port>` with their own key, like a barebones EC2 GPU box. No confidentiality theater — the
disclosure ("a skilled host could inspect a running VM") is printed before Create, and
interruption semantics live on the pricing page.

**IN (build):**
- One launch class: **RTX 4090 / `rtx4090.1x` — 28 vCPU / 48 GB RAM / 500 GB NVMe** (R-05/06/07). $0.60/hr + 65% host split as the only candidate numbers, publish gated on founder sign-off (R-04).
- Instance ops: CREATE, DELETE, **hard REBOOT** (D5-V1). State machine of §4.1, honest 10-min no-capacity failure, R2 dead-host exits.
- Auth: email+password (argon2id) + **email verification** + reset identity floor (D7-V1); sessions + `nh_live_` API keys; SSH keys (max 5); open signup at quota 1.
- Control plane monolith + Postgres on one VPS; scheduler (spread-first, port cursor, disk clause, admin pin); merged heartbeat protocol with mandatory `expected_instances[]`; sweepers; alerter + founder email; host-key fingerprints stored/surfaced (launch-blocking, R-28); dashboard served same-origin; `GET /healthz`.
- Host agent: idempotent pipelines, journal (full payloads, 90-day, published format), reconcile with R1 mass-orphan cap, two-table nft contract, wgwatch, imagesync with resume contract, autostart+reconcile recovery.
- Networking: one gateway VPS (WG hub + static DNAT blocks + SNAT + 30-day conn logs), per-host 1000-port blocks 20000–59999, MTU 1380 + MSS clamp, R-21 hardening, H4/H5/H6 + clean-traffic guest isolation.
- Golden image pipeline + R2 origin + registry with one-CURRENT rollout/rollback; hourly encrypted backups + journal-replay restore; monthly/quarterly drills.
- Founder admin surface: `/admin/hosts` (+wizard), admin API incl. fast token revoke; runbooks (onboarding, offboarding, incident, image release, restore, credit SQL).
- Test estate: mockhived (one fixture), TE-0/1/2 tiers, AC-1..14 with ratified budgets, J01–J12, F1–F10 chaos matrix, neighbor-survives-churn, R1/alert-path tests, **one Host Go-Live Gate** preconditioning DRAINING→ONLINE.
- Ops: CI with supply-chain controls (sha256-verified artifacts, protected prod environment), staging, paid 1-min uptime checks, dead-man-covered alerter, ~$28.50/mo infra under the $35 ceiling.
- Marketing site + docs (quickstart, SSH/fingerprints, lifecycle, durability, customer-only API reference, host runbook) with the banned-claims/forbidden-words CI grep and Docs-Lead copy registry.

**OUT (deferred/locked-out, with the recorded one-liners):** billing automation (manual
weekly Stripe links; credits via founder SQL — promise softened per R-25) · stop/start (no
economics under one-VM-per-GPU) · second class RTX 3090 (fast-follow; no price exists yet) ·
marketplace/auctions · multi-GPU instances · snapshots/backups of instance disks (the word
is **ephemeral**) · live migration · distributed storage · confidential computing/TEE/
attestation · Windows anywhere · 2FA/OAuth/self-serve password reset · host self-serve
dashboard (admin surface is the seam) · status page · webhooks · pagination/OpenAPI ·
gateway HA / IPv6 / TCP fallback / per-src rate limiting · agent auto-update · secure
wipe / disk encryption at rest (theater vs a root host) · VRAM scrubbing (impossible on
vfio-bound GPU; disclosed) · egress IDS · Prometheus/Grafana/Terraform/Vault · load and
browser testing · port-block reclamation after retirement · admin instance list/bulk ops
(psql) · earnings endpoint.

**Launch gates:** Phase-0 spec sweep done (this document) → Tier-A CI green per merge →
TE-1 suite on the laptop → first curated host through the Host Go-Live Gate → full chaos
suite + witnessed security launch checklist (20 rows) + founder pricing sign-off + ToS live
→ docs walked against a real instance → first paying customer.

---

## 8. Accepted risks (signed off)

Each entry: risk — rationale — sign-off source.

1. **Host operator can inspect/modify guest RAM and disk; zero technical confidentiality from the host.** Core disclosed posture; controls are procedural (KYC, invited supply, signed agreement, small N). Mitigation by honesty: printed disclosure gates Create. (Security #1–#3; PROJECT_STATE lock.)
2. **GPU VRAM remanence between renters; no scrub possible on a vfio-bound GPU.** Disclosed in must-say copy; no host-side mechanism exists. (Security #8; deferred VRAM scrubbing.)
3. **No disk encryption at rest, plain-`rm` deletion.** Theater against a root host; disclosed as "logical, not forensic" deletion. (Security §isolation; R-G ratification — recorded so nobody "fixes" it.)
4. **Gateway is a SPOF and the bandwidth ceiling; DoS undefended.** Cattle box rebuildable < 30 min from repo-mirrored config; accept downtime; ~1 Gbps shared uplink is the V1 product ceiling. (Networking; security #17.)
5. **Compromised gateway could MITM a customer's FIRST SSH connection.** Residual after the shipped mitigation: per-instance host-key fingerprints on the dashboard (launch-blocking R-28) + first-connect verification docs. Disclosed. (Security #18; R-G.)
6. **Gateway holds connection metadata (src IPs, timing).** 30-day retention then delete; payload structurally invisible (L3 forward only). Disclosed. (Security #19.)
7. **Enrollment-token pre-registration race** (whoever presents the token first becomes the host). 72 h TTL + single-use burn + founder-attended onboarding + DRAINING-until-gate; documented property, not fixed with ceremony. (F-CP-5; R-G.)
8. **Host can lie about its own VMs via forged heartbeats/results.** Token is scoped to one host; blast radius = its own instances; first-result-wins limits games. (Security #4.)
9. **No 2FA in V1; password + rate limit + session-kill + email verification is the floor.** Tiny user count; revisit at ~100 accounts. (Security #15; R-01 raises the floor with verification + reset identity check.)
10. **QEMU/KVM escape or GPU DMA 0-day residual.** Minimal device surface, AppArmor/seccomp, mandatory clean IOMMU groups, host auto-patching; accept the residual. (Security #5/#6.)
11. **Dead-GPU-but-RUNNING gap (F5):** readiness is the SSH banner, so a wedged GPU can pass CREATE; host cannot probe a vfio-bound GPU. Qualification check #8 (reset ×3) + FAULTY quarantine + support path cover V1. (FI matrix; deferred in-guest probe.)
12. **No automatic eviction on dead host; RUNNING instances wait for the founder.** Honesty posture prefers surfacing `host_reachable=false` + credits over silent migration that doesn't exist; R2 sweepers bound the PROVISIONING/DELETING cases. (Control plane; R-16.)
13. **Manual billing and manual credits.** Locked out of build scope; copy says "credited on your weekly statement" (never "automatically"); the credit data source is a documented founder SQL query — a process commitment, not code. (R-25.)
14. **1-hour RPO on the control-plane DB; no WAL/PITR/replica.** Metadata-only DB + agent journal replay covers the window; a standby is a second server one founder shouldn't run. Drilled monthly/quarterly. (Storage; TRB concur.)
15. **Retired-host port blocks are stranded forever.** ~40 blocks fit under 59999; reuse is a conscious later decision. (R-30.)
16. **Host-key-changed warnings on port recycling.** Made rare (not impossible) by the per-host cursor; explained in docs; dashboard shows the current fingerprint. (R-11; NET-7/J08.)
17. **Single admin account, founder-as-pager, intermittent staging capacity.** One human; UptimeRobot pages the phone; the laptop staging host is honest about what exists. (DevOps; PM ratified; founder must accept operationally — open item.)
18. **Agent runs as root.** Required by virsh/nft/wg; sandboxing post-V1; supply-chain controls (R-37) protect the binary instead. (Security deferral.)
19. **No egress IDS on hosts; abuse handled by port-25 block + AUP + quota-1 + gateway attribution + founder kill.** Host-disclosed residual abuse-complaint risk, stated in the Host Agreement in plain words. (Security #13.)
20. **Spent enrollment token lingers in `agent.yaml`.** Single-use makes it inert; documented so nobody adds config-rewriting complexity. (Security note.)
21. **mass-orphan cap fixed at exactly 1.** Right for 1–2 GPU hosts; revisit above 2 GPUs/host. (R-16.)
22. **CP-outage = dashboard/API down, data path unaffected.** Accepted: agents back off, VMs keep running, customers see the honest banner. (F7; deploy story depends on it and tests it.)

---

## Appendix A — Ruling traceability (where each PM ruling landed)

| Ruling | Section(s) |
|---|---|
| R-01 auth + verification | §2.1 Auth, §6 accounts, §7 |
| R-02 reboot | §2.1 API, §3.3, §4.1, §4.3, §5.5 H8 |
| R-03 instance-types | §2.1 API |
| R-04 pricing | header, §2.9, §6 instance_types, §7 |
| R-05/06/07 shape/class/naming | §2.8, §2.9, §6 instance_types, §7 |
| R-08 heartbeat merge | §2.1 agent API |
| R-09 field hygiene | §2.1 register + CREATE_VM payload |
| R-10 image truth | §2.7, §6 images, §2.1 scheduler |
| R-11 port cursor + CHECK | §2.1 scheduler, §5.2, §6 hosts |
| R-12 register→DRAINING | §2.1, §3.4, §4.2 |
| R-13 admin pin | §2.1 API + scheduler, §3.4 |
| R-14 CREATE max 3 | §4.3, §6 commands |
| R-15 disk clause | §2.1 scheduler, §6 hosts |
| R-16 R1/R2/R3 | §2.1 sweepers+alerter, §2.3, §3.5, §4.1 |
| R-17 host_reachable | §5.6 |
| R-18 fast revoke | §2.1 admin API, §4.2 |
| R-19 key cap | §2.1, §6 ssh_keys |
| R-20 two nft tables | §2.3, §2.4, §5.4 |
| R-21 gateway/host hardening | §3.4, §4.2, §5.3, §5.4 |
| R-22 canonical cross-refs | §2.3, §2.6, §5.1; this doc IS the Phase-0 sweep output |
| R-23 anti-spoof | §2.6, §3.1 step 9, §5.5 |
| R-24 image/qualification | §2.6 |
| R-25 billing honesty | §2.8, §3.5, §6 events, §7, risks #13 |
| R-26 copy constants | §2.8, §2.9 |
| R-27 dashboard | §2.8 |
| R-28 fingerprints | §2.1, §3.1, §6 instances |
| R-29 origin | §1, §2.1, §2.8 |
| R-30 one-liners | §2.1 admin, §5.2, §6 events, risks #15 |
| R-31 gate + fixture | §2.10, §3.4 |
| R-32 test additions | §2.10 |
| R-33 budgets + gpu.dev0 | §2.10, §6 instance_types |
| R-34 autostart | §3.1 step 7, §3.5 |
| R-35 journal/imagesync | §2.3, §2.7 |
| R-36 devops fixes | §2.11, §2.12 |
| R-37 supply chain | §2.4, §2.11, §6 hosts, §2.1 CSP |
| R-38 secrets custody | §2.5 |
| R-39 docs scope | §2.9 |
