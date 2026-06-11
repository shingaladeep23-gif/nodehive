# Backend Team — Code Plan (nodehive-api monolith + migrations)

Owner: Backend. Scope: T07–T13 (+ audit-assigned password-reset founder-manual flow).
Directories: `/controlplane`, `/migrations`. Architecture FROZEN — this plan implements
UNIFIED_DESIGN §2.1/§3/§4/§6 and rulings R-01..R-19, R-25, R-28, R-29, R-36, R-37 verbatim.
Stack: one Go process, pgx + plain SQL (no ORM), Postgres 16, behind Caddy.

## 1. File tree

```
/controlplane
  cmd/nodehive-api/main.go        # config load, DB pool, router mount, starts scheduler/sweeper/alerter, graceful shutdown
  internal/config/config.go       # typed config: DSN, unix socket, static dir, SES creds, healthchecks URL, base URL
  internal/httpx/envelope.go      # error envelope writer + error-code constants (§2.1 conventions)
  internal/httpx/middleware.go    # request ID, request log with Authorization/token redaction, panic recovery
  internal/httpx/ratelimit.go     # in-memory 10/min/IP limiter for /v1/auth/* -> 429 (§2.1)
  internal/auth/password.go       # argon2id (64MB, t=3) hash/verify; min 10 chars (admin >=16)
  internal/auth/token.go          # mint nh_live_/nh_enroll_/nh_host_/session tokens; SHA-256 at rest
  internal/auth/principal.go      # Principal; RequireSession/RequireCustomer/RequireAdmin/RequireAgent middleware
  internal/api/auth_handlers.go   # signup(+verification mail), verify-email, login, logout
  internal/api/apikeys.go         # POST(session-only)/GET/DELETE /v1/api-keys
  internal/api/sshkeys.go         # POST/GET/DELETE /v1/ssh-keys; cap 5 (R-19); H8 regex at API
  internal/api/instances.go       # POST/GET/GET:id/DELETE /v1/instances, POST :id/reboot (R-02)
  internal/api/instance_types.go  # GET /v1/instance-types with available_count (R-03)
  internal/api/healthz.go         # GET /healthz {status, db}
  internal/adminapi/hosts.go      # POST/GET/PATCH /v1/admin/hosts, POST :id/revoke-token (R-18)
  internal/agentapi/register.go   # enrollment-token burn, -> DRAINING (R-12), wg_pubkey event print (R-21)
  internal/agentapi/heartbeat.go  # merged contract (R-08): health upsert, budget auto-correct (R-15), full expected_instances
  internal/agentapi/commands.go   # GET /agent/commands?wait=30 long-poll; ACK-on-fetch, attempts+1
  internal/agentapi/result.go     # POST result; first-result-wins; duplicate -> {recorded:true} no-op
  internal/domain/instance_fsm.go # §4.1 transition table as data; Apply() validates+returns side-effects
  internal/domain/host_fsm.go     # §4.2 host transitions + PATCH guards
  internal/domain/command_fsm.go  # §4.3 command lifecycle + per-type max_attempts
  internal/domain/reachable.go    # host_reachable = heartbeat fresh AND wg_handshake_age_s<300 (R-17)
  internal/store/store.go         # pgx pool, Tx helper, injected Clock (sweeper testability)
  internal/store/{accounts,sessions,keys,instances,hosts,gpus,commands,events,images}.go
  internal/store/alloc.go         # AllocateInstance single tx (§2.1 scheduler step 6)
  internal/scheduler/scheduler.go # ONE goroutine; Nudge chan; eligibility, spread-first rank, admin pin (R-13)
  internal/scheduler/portcursor.go# pure per-host cursor: +1, wrap, skip active (R-11)
  internal/sweeper/sweeper.go     # RunPass(now): the six §2.1 sweeper steps, idempotent UPDATEs
  internal/alerter/alerter.go     # 1-min cycle, R-16 R3 triggers, healthchecks dead-man ping (R-36)
  internal/mailer/mailer.go       # Mailer interface; ses.go (prod); logmail.go (dev/CI artifact)
  internal/static/static.go       # dashboard serving on api.nodehive.io + CSP header + html/template auto-escape (R-29/R-37)
/migrations
  0001_accounts_auth.sql          # accounts, email_verifications, sessions, api_keys, ssh_keys
  0002_fleet.sql                  # instance_types (+rtx4090.1x seed), images (one-CURRENT partial unique), hosts (+port_cursor, CHECKs, health cols, agent_sha256), gpus
  0003_instances_commands_events.sql # instances (+(host_id,ssh_port) partial unique), commands (+one-in-flight partial unique), events (append-only grants)
```

## 2. Module specs

**/migrations (T07; §6, audit fix #1).** Numbered, append-only; Backend owns numbering. DDL is
§6 verbatim: enums as `text + CHECK`; the three load-bearing partial uniques —
`images(status) WHERE status='CURRENT'`, `instances(host_id, ssh_port) WHERE state NOT IN
('DESTROYED','FAILED')`, `commands(instance_id) WHERE status IN ('PENDING','ACKED')` — plus
`hosts.port_cursor int` (audit correction 1, R-11 cursor storage), `port_block_start`
CHECKs (`%1000=0`, `>=20000`, `<=59000`), `events` with REVOKEd UPDATE/DELETE grants, one
`instance_types` seed row `('rtx4090.1x','RTX 4090 24GB',28,49152,500,0.60)`. Invariant:
double allocation and two in-flight commands are constraint violations, never app bugs.

**internal/auth (T08; §2.1 auth table, R-01).**
`HashPassword(pw string) (string, error)` / `VerifyPassword(hash, pw string) (bool, error)` —
argon2id 64MB/t=3. `MintToken(prefix string) (plain string, hashHex string)` — 32B random,
base62, SHA-256 at rest, plaintext returned once and never logged. Middleware resolves
`Principal{AccountID uuid, IsAdmin bool, ViaAPIKey bool}`; `RequireAgent` resolves bearer →
`HostID` (token IS the host identity; no host_id params). Invariants: API-key create is
session-only (no key→key escalation); all sessions deleted on password change; sliding 30-day
session expiry refreshed on use; verification token single-use, 24 h. Errors via envelope:
`409 email_taken`, `422 weak_password`, `401`, `429` on auth rate limit.

**internal/api (T08/T09; §2.1 customer table, §3.1/§3.2/§3.3, §4.1).** Handlers are thin:
validate → domain FSM → store tx → envelope. Key signatures (spec):
`CreateInstance(ctx, Principal, CreateInstanceReq{SSHKeyID, InstanceType, Name, HostID*}) (InstanceDetail, error)`
— `instance_type` always accepted (R-03); `host_id` honored only when `IsAdmin` (R-13);
gates: verified email (`403 email_unverified`), quota (`403 quota_exceeded`),
`404 ssh_key_not_found`; snapshots key text; sets `requeue_deadline=now()+10min`; nudges
scheduler; emits event. `DeleteInstance` implements §3.2 exactly: REQUESTED→DESTROYED;
SCHEDULED/PROVISIONING→`delete_requested=true` (the one-in-flight unique forbids inserting
DELETE_VM); RUNNING→DELETING + DELETE_VM(max 5) + `instance.deleting` event; FAILED→DESTROYED;
DELETE during in-flight reboot waits for reboot terminal (R-02). `RebootInstance`: RUNNING-only,
`409 command_in_flight` if any PENDING/ACKED command, inserts REBOOT_VM(max 3), no state change.
`ListInstanceTypes` returns `available_count` = count of placeable GPU slots under the exact
scheduler eligibility filter (see Q3). All list endpoints LIMIT 100, no pagination. SSH keys:
fingerprint = SHA-256, unique (account,fingerprint) → `409 duplicate_key`; H8 regex →
`422 invalid_public_key`; 6th key → 422 (R-19).

**internal/domain (T09; §4.1–§4.3).** Transition tables encoded as data:
`instancefsm.Apply(cur State, ev Event) (next State, effects []Effect, error)` — every §4.1 row
including reboot and delete-during-reboot; illegal transition → typed error → 409. Effects
(GPU free/FAULTY, port free, event emission, command insert) are descriptions executed by the
store tx, so the table is unit-testable without a DB. Same shape for hosts (§4.2: PATCH guards
`409 invalid_transition`/`409 has_active_instances`; RETIRE event carries the R-21 gateway-removal
instruction) and commands (§4.3: first-result-wins, `attempts=max` → FAILED drives the per-type
instance outcome).

**internal/agentapi (T10; §2.1 agent table, R-08/R-09/R-12/R-15/R-21/R-28/R-37).**
`Register(ctx, RegisterReq) (RegisterResp, error)`: validates `nh_enroll_` hash + 72 h TTL
(`401 bad_enrollment_token`), `409 already_registered`; stores wg_pubkey + GPU inventory
(AVAILABLE); burns enrollment hash; mints `nh_host_`; host → DRAINING; emits enrollment event
containing the expected wg_pubkey. Response has NO vm_shape/image_version (R-09).
`Heartbeat(ctx, hostID, HeartbeatReq) (HeartbeatResp, error)`: upserts all health columns,
records `agent_version`; first heartbeat auto-corrects `disk_budget_gb` from `disk_total_gb`
(R-15); response is ALWAYS the full `expected_instances[]` (every non-DESTROYED/non-FAILED
instance on this host) — never `{}`, never a delta. `agent_sha256` recorded at register/
heartbeat per R-37. Long-poll: DB poll loop inside handler, 30 s cap, 204 empty; delivery
marks ACKED + `attempts+1` in the same tx (ACK-on-fetch); CREATE_VM ACK drives
SCHEDULED→PROVISIONING. `Result`: terminal commands return `{recorded:true}` no-op; `ok` on
CREATE stores `detail.host_key_fingerprints` on the instance row (R-28) and drives RUNNING.

**internal/scheduler (T11; §2.1 scheduler, R-10/R-11/R-13/R-14/R-15).** One goroutine,
placements serialized; triggered by `Nudge()` and every 15 s over the REQUESTED partial index,
oldest-first. `placeOne` runs eligibility SQL (ONLINE + heartbeat <60 s + type match + GPU
AVAILABLE + free port + disk clause: Σ non-terminal shape_disk_gb + new ≤ disk_budget_gb AND
last disk_free_gb > 75), spread-first rank (active count ASC, created_at ASC), admin pin
bypasses spread and DRAINING-exclusion only.
`NextPort(cursor, blockStart, blockSize int, active []int) (int, bool)` is a pure function.
`store.AllocateInstance` is ONE tx: GPU→ALLOCATED (lowest pci_address), instance→SCHEDULED
(+placement_attempts, ssh_port, image_version stamped from images.CURRENT, host/gpu FKs),
hosts.port_cursor update, CREATE_VM INSERT max_attempts=3, event. Constraint violation →
rollback + retry next host; never crash the goroutine.

**internal/sweeper (T12; §2.1 sweepers, R-16 R2).** `RunPass(ctx, now time.Time)` — injected
clock; six idempotent steps as single UPDATEs: (1) nudge placement; (2) REQUESTED past
deadline or attempts≥3 → FAILED(no_capacity); (3) ACKED >10 min → PENDING if attempts<max
else FAILED (drives instance per command_fsm); (4) ONLINE silent >60 s → OFFLINE (+ requeue
un-ACKED CREATE_VMs: command FAILED(host_offline), GPU+port freed, instance→REQUESTED);
(5) purge expired sessions + verification tokens; (6) R2 exits keyed to heartbeat staleness
(covers DRAINING): PROVISIONING unreachable >30 min → FAILED(host_lost_mid_provision)+GPU
FAULTY; DELETING unreachable >24 h → FAILED+GPU FAULTY. Restart-safe; no in-memory state.

**internal/alerter (T12; §2.1 alerter, R-16 R3, R-36).** 1-min cycle: tunnel_down
(handshake>300 s with fresh heartbeats), non-empty preflight_errors, any drift entry, instance
entering FAILED, disk watermarks (warn <150 GB/15%; CRITICAL <75 GB/8% also excluded from
placement via the disk clause; EMERGENCY <20 GB every heartbeat), host OFFLINE >5 min, CP disk
>80%. Sends via `Mailer` interface (SES prod / log-to-file dev so TE-0's alert-path test has an
artifact). Every cycle ends with the healthchecks.io dead-man ping — even when zero alerts.
Dedupe policy: see Q4 (not specified in design; flagged, not invented).

**internal/adminapi + healthz + static (T13; §2.1 admin table, R-17/R-18/R-29/R-37).**
`POST /v1/admin/hosts` reserves the port block and returns the once-shown `nh_enroll_` token;
GET returns G4 fleet fields with `host_reachable` computed by `domain/reachable.go`; PATCH
enforces §4.2 guards; revoke-token nulls `agent_token_hash` in one UPDATE — next agent request
401s. `GET /healthz` pings the DB (`{status:"ok",db:"ok"}`, 503 on DB failure). Static serving:
CSP header on every dashboard response; html/template auto-escaping for any page the monolith
renders (customer `name` is rendered — R-37); file/template handoff with Frontend per Q2.

**Password-reset founder-manual flow (audit correction 4; §2.1 auth table, F-CP-3 floor).**
No endpoint exists in the frozen design and none is added. Plan: ops runbook text (PR into
/ops with Infrastructure review) implementing the floor — reset only after reply from the
registered verified address, delivered only to that address — executed via SQL UPDATE of
`password_hash` + DELETE of the account's sessions. Hash generation mechanism needs a ruling (Q5).

## 3. Interfaces

**Exposed.**
- Customer `/v1` surface — exactly the §2.1 table (paths, auth modes, error codes, field sets
  incl. G3 list row and detail with fingerprints). Consumers: Frontend (T19/T21), Docs D5, QA TE-0.
- Admin `/v1/admin/*` — §2.1 admin table incl. G4 heartbeat-health fields. Consumer: Frontend T20.
- Agent `/agent/*` — register/heartbeat/commands/result per §2.1 agent tables, frozen as
  `contracts/wire-v1.md` at S1.0. Consumers: Host Agent (T28), mockhived (T14), TE-0 (T15).
- `GET /healthz` — Infrastructure smoke/UptimeRobot anchor (T06/T26).
- `/migrations` DDL — consumed by Infrastructure (backups T25, R-25 credit SQL over
  events+hosts heartbeat history) and TE constraint tests. Events table semantics
  (`instance.running`/`instance.deleting`) are the billing seam (§6, R-30: internal only).
- Error envelope, UUIDv7 IDs, UTC ISO-8601 — binding conventions for all consumers (§2.1).

**Consumed.**
- `contracts/wire-v1.md` (S1.0 freeze) — Backend implements verbatim; post-freeze change =
  same-PR contracts+mockhived+TE-0+D5 tax.
- mockhived (TE, T14) as the protocol test peer for TE-0/e2e.
- SES credentials + domain verification (Infrastructure/B4) — behind the Mailer seam; dev impl
  unblocks everything.
- healthchecks.io alerter dead-man URL (Infrastructure T26).
- CI jobs: fmt/vet/unit + migrations-on-scratch-Postgres (Infrastructure T06); Backend
  contributes job snippets via PR.
- Dashboard build artifacts from /dashboard (Frontend) for static serving (Q2).
- Caddy real-IP header contract for the auth rate limiter (Infrastructure T23).

## 4. Test plan

| Test | Type | Proves | Maps to |
|---|---|---|---|
| migrate-scratch | integration (CI) | 0001–0003 apply clean on empty Postgres 16 | T07 exit |
| constraint-double-alloc | integration | concurrent port/GPU claims on one host violate partial uniques | T07 exit |
| constraint-one-in-flight | integration | second PENDING/ACKED command for an instance rejected | T07 exit, §4.3 |
| auth-corpus | integration | weak password 422, 6th key 422 (R-19), key→key escalation blocked, H8 invalid-key corpus rejected | T08 exit, AC-2 |
| session-invalidation | integration | password change deletes all sessions; verify-email single-use/24 h | T08 exit, R-01 |
| ratelimit-auth | unit | 11th hit/min/IP on /v1/auth/* → 429 | §2.1 conventions |
| token-redaction | unit | Authorization/token fields absent from request logs | T13/§2.1, T38 row |
| instance-fsm-table | unit | every §4.1 row incl. reboot 409, delete-during-reboot, delete_requested branches | T09 exit |
| command-fsm-table | unit | §4.3 rows: first-result-wins, attempts accounting, per-type max | T09/T10 exit |
| agent-protocol-conformance | integration | register→DRAINING, token burn, full expected_instances (never `{}`), duplicate result no-op, fingerprints stored (R-28) | T10 exit |
| scheduler-concurrency | integration | N parallel creates on one host never double-allocate | T11 exit |
| scheduler-pin+cursor | integration/unit | admin pin lands on DRAINING host; cursor +1, wraps, skips active ports | T11 exit, R-11/R-13 |
| sweeper-clock-matrix | integration | injected clock drives all six rows incl. R2 30 min/24 h on a DRAINING host | T12 exit, R-16 |
| alert-path-artifact | integration | injected drift/watermark → outbound mail artifact + dead-man ping | T12 exit, T15 alert-path, R-36 |
| healthz-flip / reachable-flip | integration | healthz 503 on stopped DB; host_reachable false on stale handshake w/ fresh heartbeats | T13 exit, R-17 |
| revoke-401 | integration | revoked agent token 401s on next poll | T13 exit, R-18 |
| te0-mock-running | e2e (QA-owned) | mockhived drives REQUESTED→RUNNING per merge | T15 / S1.8 / M1 DoD |

## 5. Task board (owner = Backend for all)

| Task | Acceptance criteria | Sprint-1 | Deps |
|---|---|---|---|
| T07 schema | Migrations apply in CI; 3 partial uniques + port_cursor present; constraint tests green | YES (S1.2) | T06 (Infra), S1.0 cursor record |
| T08 auth surface | Auth-corpus + session tests green; SES seam with dev mailer; redaction on | YES (S1.3) | T07 |
| T08b password-reset manual flow (audit #4) | Runbook merged to /ops (Infra review); floor semantics verbatim; mechanism per Q5 ruling | no | T08, CTO Q5 |
| T09 instance API + FSM | Transition-table tests cover every §4.1 row; envelope + events emitted | YES (S1.4) | T08 |
| T10 agent protocol | Conformance vs frozen wire-v1 tables; never-`{}` heartbeat; first-result-wins | YES (S1.5) | T09, S1.0 freeze |
| T11 scheduler | Concurrency/pin/cursor exit tests green; single allocation tx | YES (S1.6) | T10 |
| T12 sweepers + alerter | Clock-matrix green; alert artifact + dead-man ping | S1 SUBSET: core sweepers only, alerter deferred (S1.6) | T11; healthchecks URL (Infra) for alerter |
| T13 admin + healthz + serving | Revoke-401, healthz-flip, reachable-flip green; CSP on dashboard responses | S1 SLICE: minimal admin hosts + healthz (S1.1/S1.5); static serving + full G4 + revoke in M1 | T10; Q2 (Frontend handoff); healthz coordinated with T06 |

## 6. Parallel-safety

**Zero coordination (start now):** all of /migrations; auth, instance API, domain FSMs,
scheduler, sweepers, store — pure Backend directories against the frozen §2.1/§4/§6 text;
all unit/integration tests on scratch Postgres; dev Mailer.
**Waits on others:** merge gating + scratch-Postgres CI job (Infra T06); wire-v1 freeze sign-off
before T10 is declared frozen (S1.0); mockhived for TE-0 e2e (TE T14); SES prod + healthchecks
URL for real alerter sends (Infra T23/T26, B4); dashboard artifact handoff for static serving
(Frontend, Q2); Caddy real-IP header (Infra T23). None of these block writing the code — only
the integration/e2e proofs.

## 7. Blockers

- B-1: `contracts/wire-v1.md` does not exist yet (S1.0). T10 can be built from §2.1 but cannot
  be declared frozen, and mockhived conformance has no contract file, until S1.0 lands.
- B-2: T06 (Infra) gates all merges and the migrations CI job — Backend work before T06 lives
  on a branch without the merge gate.
- B-3: B4 SES production access blocks real verification email; dev mailer is the workaround,
  but Sprint-1 demo "signup→verify" needs a stated stand-in (log-mail link is our plan; confirm).

## 8. Questions (CTO ruling requested)

- Q1: Who authors the S1.0 `contracts/wire-v1.md` extract? Proposal: Backend extracts §2.1
  agent tables verbatim; Host Agent + TE sign off in the same PR. Needs an owner ruling.
- Q2: Dashboard serving handoff — R-29 says "serves dashboard static files" but R-37/T13 cite
  "template auto-escaping (instance name is rendered)". Is the monolith (a) serving prebuilt
  static files with client-side JS rendering, or (b) rendering Go html/templates authored in
  /dashboard? This decides the Backend↔Frontend interface for T13/T19.
- Q3: `available_count` formula (R-03) is not spelled out. We spec it as the count of GPU
  slots passing the exact scheduler eligibility filter (ONLINE+fresh+AVAILABLE GPU+free
  port+disk clause). Confirm or correct.
- Q4: Alerter dedupe — EMERGENCY disk "alerts every heartbeat" implies other triggers do NOT
  re-fire every 1-min cycle while a condition persists, but no edge/reminder policy is
  specified. Rule on: fire-on-transition only, or transition + N-hour reminder?
- Q5: Password-reset manual flow mechanism — is a `nodehive-api hash-password` CLI subcommand
  (argon2id helper for the runbook SQL) acceptable, or must the runbook be pure SQL with a
  hash produced some other sanctioned way? No endpoint will be added either way.
- Q6: Sprint-1 demo requires "verify" with no SES — confirm the dev log-mailer verification
  link is the sanctioned S1 stand-in (B-3).
