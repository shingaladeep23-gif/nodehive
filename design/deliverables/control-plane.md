# NodeHive Control Plane — V1 Design

Role: Control Plane Architect. Status: V1 design. Conforms to PROJECT_STATE.md (D1–D8).

## Charter

Own the control-plane monolith: HTTP API (customer, admin, agent), the single Postgres database, the scheduler (placement, GPU+port allocation, requeue), and the instance/host/command state machines.
Outputs: API spec, DB schema, transition tables, scheduler spec, auth design.
Non-goals: host agent internals (consumes my command contract), gateway/WireGuard provisioning (consumes my port-block registry), dashboard UI, billing.
One process + one Postgres database (D8). All host side-effects flow through the `commands` table; the control plane never connects inbound to hosts.

## API specification

Conventions: JSON; error envelope `{"error": {"code": "<snake_case>", "message": "<human text>"}}`; customer/admin under `/v1/`, agent under `/agent/`. IDs are UUIDv7; timestamps UTC ISO-8601. Common errors everywhere: `401 unauthorized`, `404 not_found`, `422 validation_error`. Customer endpoints accept session cookie or API key; agent endpoints use the per-host bearer token (token IS the host identity — no spoofable host_id params); admin endpoints require an `is_admin` account.

### Locked Phase-0 surface (7 endpoints, kept verbatim; auth upgraded per D7)

| # | Method/Path | Auth | Request | Response | Errors |
|---|---|---|---|---|---|
| 1 | `POST /v1/instances` | customer | `ssh_key_id` (req), `instance_type` (req if >1 class exists), `name` (opt, ≤63 chars) | `201` `{id, name, state:"REQUESTED", created_at}` | `403 quota_exceeded`, `404 ssh_key_not_found`, `409 no_capacity` (zero non-RETIRED hosts of that class), `422` |
| 2 | `GET /v1/instances/:id` | customer (owner) | — | `{id, name, state, error_message, instance_type, ssh_port, ssh_command, image_version, host_reachable, created_at, updated_at}` | `404` |
| 3 | `DELETE /v1/instances/:id` | customer (owner) | — | `202` `{id, state}` per deletion rules below | `404`, `409 already_destroyed` |
| 4 | `POST /agent/register` | enrollment token | `enrollment_token`, `wg_pubkey`, `agent_version`, `gpus:[{pci_address, model, vram_mb}]` | `200` `{host_id, agent_token, heartbeat_interval_s:15, port_block_start, port_block_size, vm_shape:{vcpus, ram_mb, disk_gb}, image_version}` | `401 bad_enrollment_token`, `409 already_registered` |
| 5 | `POST /agent/heartbeat` | host token | `agent_version`, `running_vms:[vm_name]` (reconcile report) | `200` `{}` | `401` |
| 6 | `GET /agent/commands?wait=30` | host token | long-poll ≤30 s | `200` `[{id, type, instance_id, payload}]` (delivery marks ACKED) or `204` | `401` |
| 7 | `POST /agent/commands/:id/result` | host token | `{status:"ok"\|"error", error_message?, detail?}` | `200` `{recorded:true}` — idempotent: repeats and posts to terminal commands are no-ops | `401`, `404` |

`ssh_command` renders server-side as `ssh ubuntu@gw.nodehive.io -p <ssh_port>`; null until RUNNING. `host_reachable` is derived (host heartbeat <60 s), not a state — honest signal, no SLA implied.

**Command payload contracts** (self-contained; agent never queries other endpoints).
`CREATE_VM`: `{vm_name, hostname, image_version, ssh_public_key, gpu_pci_address, ssh_port, vcpus, ram_mb, disk_gb}` — `vm_name` = instance UUID, the idempotency key on the host; `hostname` = `nh-<first 8 hex>` (cloud-init injects key + hostname only, per D2).
`DELETE_VM`: `{vm_name, ssh_port}` (`ssh_port` so the agent removes its host-side DNAT rule).

### V1 additions (14 endpoints, each justified)

| Method/Path | Auth | Request → Response | Errors | Justification |
|---|---|---|---|---|
| `POST /v1/auth/signup` | none | `email, password` → `201 {account_id}` + session cookie | `409 email_taken`, `422 weak_password` | D7 requires real customer auth; entry point |
| `POST /v1/auth/login` | none | `email, password` → `200`, sets `nh_session` cookie | `401 bad_credentials`, `429` | Dashboard sessions |
| `POST /v1/auth/logout` | session | → `204`, session revoked | — | Server-side invalidation is mandatory with sessions |
| `POST /v1/api-keys` | session only | `name` → `201 {id, name, token}` (shown once) | `422` | "dashboard/API" is locked CX; non-cookie credential needed. Session-only blocks key→key escalation |
| `GET /v1/api-keys` | customer | → `[{id, name, created_at, last_used_at}]` | — | Audit own keys |
| `DELETE /v1/api-keys/:id` | customer | → `204` (revoke) | `404` | Revocation is a security floor |
| `POST /v1/ssh-keys` | customer | `name, public_key` → `201 {id, name, fingerprint}` | `409 duplicate_key`, `422 invalid_public_key` | Locked CX: "their own key"; key must exist before create |
| `GET /v1/ssh-keys` | customer | → list | — | Pick key at create time |
| `DELETE /v1/ssh-keys/:id` | customer | → `204` (safe: instances snapshot key text) | `404` | Hygiene |
| `GET /v1/instances` | customer | → `[instance summary]`, excludes DESTROYED unless `?all=1` | — | Dashboard list view; explicitly anticipated by PROJECT_STATE |
| `GET /v1/instance-types` | customer | → `[{id, gpu_model, vcpus, ram_mb, disk_gb, price_usd_hour, available_count}]` | — | Create form must show what the customer gets + honest availability (honesty posture); one row per host class (D6) |
| `POST /v1/admin/hosts` | admin | `name, instance_type, port_block_start` → `201 {host_id, enrollment_token}` (shown once) | `409 port_block_taken`, `422` | Curated supply: founder enrolls every host before its agent connects |
| `GET /v1/admin/hosts` | admin | → `[{id, name, status, instance_type, last_heartbeat_at, gpus, active_instances, port_block_start, agent_version}]` | — | Fleet health without psql |
| `PATCH /v1/admin/hosts/:id` | admin | `{status:"DRAINING"\|"ONLINE"\|"RETIRED"}` → `200` | `409 invalid_transition`, `409 has_active_instances` (RETIRED) | Drain before maintenance; retire on offboarding |

Deliberately NOT added: GET /v1/account (login response suffices), password reset (founder resets manually), admin instance list (psql), usage/metrics endpoints (billing out of scope; `events` is the seam). Rate limiting: per-IP fixed window on `/v1/auth/*` only (10/min) → `429`. No pagination (LIMIT 100 is fine at V1 scale).

## Database schema (Postgres 16)

All tables: `created_at timestamptz NOT NULL DEFAULT now()`; mutable tables add `updated_at`. Enums are `text` + CHECK (cheaper migrations than native enums).

**accounts** — `id uuid PK` · `email citext UNIQUE NOT NULL` · `password_hash text NOT NULL` (argon2id) · `is_admin bool NOT NULL DEFAULT false` · `instance_quota int NOT NULL DEFAULT 1` · `disabled_at timestamptz`.

**sessions** — `token_hash text PK` (SHA-256 of 256-bit random) · `account_id uuid FK NOT NULL` · `expires_at timestamptz NOT NULL`. Index `(account_id)`.

**api_keys** — `id uuid PK` · `account_id FK NOT NULL` · `name text NOT NULL` · `token_hash text UNIQUE NOT NULL` · `last_used_at timestamptz` · `revoked_at timestamptz`. Index `(account_id)`.

**ssh_keys** — `id uuid PK` · `account_id FK NOT NULL` · `name text NOT NULL` · `public_key text NOT NULL` · `fingerprint text NOT NULL` (SHA-256). Unique `(account_id, fingerprint)`.

**instance_types** — `id text PK` (e.g. `rtx4090.1x`) · `gpu_model text NOT NULL` · `vcpus int NOT NULL` · `ram_mb int NOT NULL` · `disk_gb int NOT NULL` · `price_usd_hour numeric(8,4)` (display only) · `image_version text NOT NULL` (golden image filename, versioned, never mutated — D2). One row per host class (D6).

**hosts** — `id uuid PK` · `name text UNIQUE NOT NULL` · `status text NOT NULL CHECK IN ('ENROLLING','ONLINE','OFFLINE','DRAINING','RETIRED')` · `instance_type_id text FK NOT NULL` · `enrollment_token_hash text` (nulled after register) · `agent_token_hash text UNIQUE` · `wg_pubkey text` · `port_block_start int UNIQUE NOT NULL CHECK (port_block_start % 1000 = 0 AND port_block_start >= 20000)` · `port_block_size int NOT NULL DEFAULT 1000` · `agent_version text` · `last_heartbeat_at timestamptz`.

**gpus** — `id uuid PK` · `host_id FK NOT NULL` · `pci_address text NOT NULL` · `model text NOT NULL` · `vram_mb int NOT NULL` · `status text CHECK IN ('AVAILABLE','ALLOCATED','FAULTY') NOT NULL`. Unique `(host_id, pci_address)`. Partial index `(host_id) WHERE status='AVAILABLE'`.

**instances** — `id uuid PK` · `account_id FK NOT NULL` · `name text NOT NULL` · `state text NOT NULL CHECK` in the 7 locked states · `error_message text` · `instance_type_id FK NOT NULL` · `image_version text NOT NULL` (pinned at create) · `ssh_public_key text NOT NULL` (snapshot — survives later key deletion) · `host_id uuid FK NULL` · `gpu_id uuid FK NULL` · `ssh_port int NULL` · `placement_attempts int NOT NULL DEFAULT 0` · `delete_requested bool NOT NULL DEFAULT false` · `requeue_deadline timestamptz` · `destroyed_at timestamptz`. Indexes: `(account_id, state)`; partial `(state) WHERE state='REQUESTED'` (scheduler scan); partial `(host_id) WHERE state NOT IN ('DESTROYED','FAILED')`; **partial unique `(host_id, ssh_port) WHERE state NOT IN ('DESTROYED','FAILED')`** — port-collision backstop; row keeps host/gpu/port values after teardown for audit.

**commands** — `id uuid PK` · `host_id FK NOT NULL` · `instance_id FK NOT NULL` · `type text CHECK IN ('CREATE_VM','DELETE_VM') NOT NULL` · `payload jsonb NOT NULL` · `status text CHECK IN ('PENDING','ACKED','DONE','FAILED') NOT NULL` · `attempts int NOT NULL DEFAULT 0` · `max_attempts int NOT NULL` (CREATE=2, DELETE=5) · `acked_at` · `finished_at` · `result jsonb` · `error_message text`. **Partial unique `(instance_id) WHERE status IN ('PENDING','ACKED')`** — at most one in-flight command per instance, which eliminates create/delete ordering races by construction. Partial index `(host_id) WHERE status IN ('PENDING','ACKED')` (long-poll query).

**events** — `id bigserial PK` · `occurred_at timestamptz NOT NULL DEFAULT now()` · `actor_type text NOT NULL` (customer|admin|agent|system) · `actor_id uuid` · `entity_type text NOT NULL` · `entity_id uuid NOT NULL` · `event_type text NOT NULL` · `payload jsonb`. Append-only (no UPDATE/DELETE grants). Index `(entity_type, entity_id, id)`. This is the billing seam: `instance.running` / `instance.deleting` events suffice for manual invoicing.

## State machines

### Instance

| From | Event | To | Side-effects |
|---|---|---|---|
| — | POST /instances | REQUESTED | insert; `requeue_deadline = now()+10min`; nudge scheduler; event |
| REQUESTED | scheduler places (tx below) | SCHEDULED | GPU→ALLOCATED; port chosen; CREATE_VM inserted PENDING |
| REQUESTED | no capacity this pass | REQUESTED | retried every 15 s |
| REQUESTED | `requeue_deadline` passes OR `placement_attempts ≥ 3` | FAILED | `error_message="no_capacity"`; event (honest failure, no silent infinite queue) |
| REQUESTED | DELETE | DESTROYED | nothing allocated; `destroyed_at`; event |
| SCHEDULED | CREATE_VM delivered (ACKED) | PROVISIONING | event |
| SCHEDULED | host→OFFLINE while CREATE_VM still PENDING | REQUESTED | command FAILED(`host_offline`); GPU+port freed; `placement_attempts+1` — safe: never delivered, nothing started |
| PROVISIONING | CREATE_VM DONE (agent verified SSH banner) | RUNNING | `ssh_command` live; event `instance.running` (billing seam) |
| PROVISIONING | CREATE_VM terminally FAILED | REQUESTED if `placement_attempts<3` else FAILED | GPU+port freed (agent guarantees full cleanup on failure); `placement_attempts+1`; event |
| SCHEDULED / PROVISIONING | DELETE | (unchanged) | `delete_requested=true`; on CREATE_VM terminal: DONE→insert DELETE_VM, state→DELETING; FAILED→DESTROYED (resources already freed). One-in-flight constraint forbids a concurrent DELETE_VM — no ordering race |
| RUNNING | DELETE | DELETING | insert DELETE_VM; event `instance.deleting` (billing-stop seam) |
| FAILED | DELETE | DESTROYED | resources were freed at failure time; `destroyed_at` |
| DELETING | DELETE_VM DONE | DESTROYED | GPU→AVAILABLE; port freed (partial unique ignores DESTROYED); `destroyed_at`; event |
| DELETING | DELETE_VM terminally FAILED | FAILED | **GPU→FAULTY** (never reallocate a GPU we could not clean); event alerts founder for manual host intervention |
| DESTROYED / FAILED-after-delete | any customer action | — | terminal; `409` |

Host death does NOT auto-transition RUNNING instances: data path (WireGuard→gateway) may outlive the agent's control channel. `host_reachable=false` is surfaced on GET; founder decides. Matches printed interruption semantics; automatic eviction DEFERRED.

### Host

| From | Event | To | Side-effects |
|---|---|---|---|
| — | POST /v1/admin/hosts | ENROLLING | row + enrollment token; port block reserved |
| ENROLLING | valid /agent/register | ONLINE | store wg_pubkey + GPU inventory (AVAILABLE); issue agent token; null enrollment token; event reminds founder to add WG peer + DNAT block on gateway (manual — no runtime gateway calls) |
| ONLINE | no heartbeat 60 s (sweeper) | OFFLINE | event; excluded from placement; un-ACKED CREATE_VMs requeued (instance table above) |
| OFFLINE | heartbeat received | ONLINE | event; queued DELETE_VMs flow again |
| ONLINE / OFFLINE | PATCH DRAINING | DRAINING | no new placements; existing instances + pending commands continue |
| DRAINING | PATCH ONLINE | ONLINE | re-eligible for placement |
| DRAINING | PATCH RETIRED, zero active instances | RETIRED | terminal; agent token revoked; gpus→FAULTY; port block stays reserved (gateway DNAT is static) |
| DRAINING | PATCH RETIRED with active instances | — | `409 has_active_instances` |

Heartbeat reconcile: mismatch between `running_vms` and non-terminal instances emits an event only — the agent's reconcile-on-start owns correction (locked system shape); V1 control-plane action = alert.

### Command

| From | Event | To | Side-effects |
|---|---|---|---|
| PENDING | delivered via long-poll | ACKED | `acked_at=now()`, `attempts+1`; CREATE_VM drives instance SCHEDULED→PROVISIONING |
| ACKED | result `ok` | DONE | store result; drive instance transition; replay-safe |
| ACKED | result `error`, `attempts < max_attempts` | PENDING | redelivered next poll (agent pipelines idempotent via `vm_name` key + full cleanup on failure) |
| ACKED | result `error`, `attempts = max_attempts` | FAILED | drive instance transition |
| ACKED | no result for 10 min (sweeper) | PENDING if `attempts < max` else FAILED | covers agent crash mid-command |
| PENDING | instance requeued off this host | FAILED | `error_message="host_offline"` |
| DONE / FAILED | duplicate result POST | — | `200` no-op (locked: idempotent results) |

## Scheduler spec

**Trigger.** (a) Inline attempt after POST /instances commits; (b) requeue loop every 15 s over the `state='REQUESTED'` partial index. One goroutine; placements serialized — at tens of hosts, correctness beats throughput.

**Placement algorithm** (deterministic, no scoring framework), per REQUESTED instance oldest-first:
1. Eligible hosts: `status='ONLINE'` AND `last_heartbeat_at > now()-60s` AND `instance_type` matches AND ≥1 GPU AVAILABLE AND ≥1 free port in block.
2. Rank: active-instance count ASC, then `created_at` ASC — **spread-first**: a prosumer host is the failure domain; spreading minimizes blast radius and balances host earnings.
3. On chosen host: lowest `pci_address` among AVAILABLE GPUs; lowest free port in `[port_block_start, port_block_start+port_block_size)` not held by an active instance.
4. No match → stays REQUESTED.

**Allocation transaction** (single Postgres tx — the only place GPUs/ports are claimed):

```
BEGIN;
UPDATE gpus SET status='ALLOCATED'
  WHERE id=$gpu AND status='AVAILABLE';      -- 0 rows → ROLLBACK, try next host
-- recompute lowest free port inside the tx
UPDATE instances SET state='SCHEDULED', host_id=$h, gpu_id=$g,
  ssh_port=$p, placement_attempts=placement_attempts+1
  WHERE id=$i AND state='REQUESTED';         -- 0 rows → ROLLBACK (deleted meanwhile)
INSERT INTO commands (type='CREATE_VM', payload=..., status='PENDING', max_attempts=2);
INSERT INTO events (...);
COMMIT;
```

The partial unique on `(host_id, ssh_port)` and the one-in-flight command constraint turn double-allocation into a constraint violation, not a silent bug. Unique/serialization failure → retry from step 1, max 3 tries this pass, then leave REQUESTED.

**Requeue logic.** Resources are released in exactly three places: CREATE_VM terminal failure, DELETE_VM DONE, FAILED-delete quarantine. Requeue to REQUESTED (attempts capped at 3) happens on: CREATE_VM terminal failure with healthy host, and host→OFFLINE while CREATE_VM is un-ACKED. Once a CREATE is ACKED on a host that then dies, we do NOT place elsewhere — the VM may exist; we wait for the sweeper/host return and fail honestly rather than risk a double-provisioned zombie. **Sweepers** (same goroutine, every 15 s, each an idempotent single UPDATE — restart-safe, zero in-memory state): (1) place REQUESTED; (2) fail REQUESTED past deadline; (3) ACKED commands >10 min → PENDING/FAILED; (4) hosts silent >60 s → OFFLINE; (5) purge expired sessions.

**Concrete test cases:** (1) two concurrent creates, one free GPU → exactly one SCHEDULED, other REQUESTED. (2) agent crash after ACK → sweeper redelivers, idempotent agent converges, instance RUNNING, duplicate result is a no-op. (3) DELETE during PROVISIONING → no DELETE_VM until CREATE_VM terminal; ends DESTROYED; GPU AVAILABLE; port reusable. (4) host dies mid-PROVISIONING → instance never placed on a second host. (5) 1,000 sequential create/deletes on one host → no port collision (unique-index proof). (6) DELETE_VM fails 5× → instance FAILED, GPU FAULTY, founder event emitted.

## Auth design

| Principal | Mechanism | Notes |
|---|---|---|
| Customer (dashboard) | `nh_session` cookie: 256-bit random, SHA-256 stored | 30-day sliding expiry; HttpOnly/Secure/SameSite=Lax; SameSite suffices for CSRF in V1 (no cross-site embedding) |
| Customer (API) | `Authorization: Bearer nh_live_<32B base62>` | hash stored; shown once; prefix enables secret scanning; `last_used_at` updated lazily |
| Admin | same account stack, `is_admin=true` set via SQL by founder | no second auth system for one founder |
| Host agent | bootstrap: one-time `nh_enroll_<32B>` token exchanged at register; steady-state: `nh_host_<32B>` bearer, hash stored | rotation = founder re-enrolls host; consistent with D7's static-bearer posture; revoked on RETIRED |

Passwords: argon2id (64 MB, t=3), min length 10, no composition rules. HTTPS only (agents are outbound-only HTTPS — locked). No OAuth, email verification, or 2FA in V1. Signup policy: **open signup, `instance_quota=1` default**, founder raises manually after contact — the cheapest abuse brake that avoids an invite-code system.

## DEFERRED

- Stop/start/reboot endpoints — D5 default stands; guest `sudo reboot` covers most needs; PM owns the final call.
- Email verification / password reset / 2FA / OAuth — founder resets manually at V1 user counts.
- Automatic eviction on dead host — honesty posture favors surfacing `host_reachable=false`; founder handles manually.
- Billing/usage endpoints and metering tables — out of locked scope; `events` is the designed seam.
- Admin web UI / admin instance-list endpoint — psql is fine for one founder.
- Webhooks/notifications — customers poll GET /instances/:id; one async pattern only.
- Pagination, filtering, OpenAPI generation — premature below ~100 instances.
- Host token rotation endpoint — re-enroll covers the rare case.
- Scheduler scoring beyond least-loaded — one ranking rule is enough at <20 hosts.
- Port-block reclamation for RETIRED hosts — ~45 blocks fit in 20000–65535; revisit at scale.
- Agent auto-update channel — founder updates the Go binary by hand on curated hosts.

## Dependencies

- **Host Agent role:** ratify CREATE_VM/DELETE_VM payload contracts (esp. `vm_name`=instance-UUID idempotency key, `ssh_port` for the host DNAT rule); confirm "ok" = SSH banner answered, not domain started; confirm `running_vms` heartbeat format and reconcile-on-start semantics; agree command deadlines (10 min sweep) and max_attempts (2/5).
- **Gateway/Networking role:** confirm port-block convention (1000/host from 20000; gateway DNAT forwards block → host WG IP, port preserved); manual runbook for adding WG peer + DNAT block at enrollment, keyed off my `wg_pubkey` + `port_block_start` registry; DNS/TLS for `api.nodehive.io` and `gw.nodehive.io`.
- **Program Manager:** ratify D5 deferral, open-signup-quota-1, 10-min no-capacity timeout, 3-attempt requeue cap, spread-first placement; supply `price_usd_hour` and instance_type names.
- **Host Onboarding/Ops role:** onboarding runbook must call POST /v1/admin/hosts and install the enrollment token in the agent config.
- **Dashboard/Frontend role:** builds against `/v1/`; needs the error envelope, session/API-key model, and `GET /v1/instance-types` for the create form.

## Conflicts

- None of substance with PROJECT_STATE.md.
- Noted deviation, not a conflict: `GET /agent/commands` mutates state (PENDING→ACKED on delivery). The locked surface specifies GET, so I keep it; ACK-on-fetch is intentional and documented.
- Clarification assumed (flag if wrong): PROJECT_STATE lists `events` as an entity but the locked surface has no events endpoint; I treat events as an internal audit/billing-seam table with no V1 API exposure.
- Note for PM, not a conflict: retiring a host permanently strands its 1000-port gateway block because DNAT is static and never edited at runtime — acceptable at V1 scale, flagged so reuse is a conscious later decision.
