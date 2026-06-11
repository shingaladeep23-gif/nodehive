# Test Engineering — Code Plan (T14 mockhived, T15 TE-0, constraint tests, journey automation)

Status: execution plan. Architecture FROZEN. Sources: UNIFIED_DESIGN §2.10 (test estate), §2.1 (agent wire tables, lines 139–172), §4/§6 (state machine, schema constraints); qa-lead.md (ACs, CP/HA cases, fixtures); integration-testing.md (J01–J12, tiers, SSH harness, reporting); IMPLEMENTATION_PLAN T14/T15 + §3/§4; PM_DECISIONS R-31/R-32/R-33/R-36. Directories owned: `/mockhived`, `/qa` (NOT `/qa/chaos` — Reliability).

Language: Go (stack lock — mockhived is "Go, the ONE protocol fixture, R-31"; /qa harness uses `go test` so TE-0 rides the same CI toolchain as the monolith). SSH automation shells out to stock OpenSSH per integration-testing.md (never expect/pty).

## 1. File tree

```
/mockhived
  cmd/mockhived/main.go          flags: --api-url --enroll-token --control-file --state-dir --hb-interval
  internal/wire/types.go         frozen wire structs: register/heartbeat/commands/result (§2.1; pinned to /contracts/wire-v1.md)
  internal/agentloop/loop.go     register→(DRAINING), 15 s heartbeater, long-poll poller, strictly-serial executor
  internal/vmstore/store.go      in-memory VM records; configurable SSH-readiness delay; fake fingerprints in CREATE detail
  internal/faults/faults.go      control-file parser + the six-verb vocabulary semantics (R-31 merged vocabulary)
  internal/dedupe/dedupe.go      journal-equivalent command_id dedupe (first-seen wins, survives restart via state-dir)
  conformance/wire_test.go       golden test: wire structs ⇔ /contracts/wire-v1.md field tables, byte-level JSON keys
  README.md                      control-file syntax + verb semantics (the fixture's CLI contract)

/qa
  harness/client.go              typed /v1 + /v1/admin API client used by every test (paths/fields verbatim §2.1)
  harness/env.go                 boots monolith + scratch Postgres + N mockhived procs; loads seed fixture; teardown sweep
  harness/wait.go                wait_state(id, S, deadline): poll GET /v1/instances/:id every 5 s (IT convention)
  harness/skew.go                SQL clock-skew helpers (requeue_deadline, acked_at, last_heartbeat_at) — qa-lead "clock-skewed fixtures"
  harness/assert.go              error-envelope assertion {error:{code,message}}; psql probe helpers (GPU status, port reuse)
  fixtures/seed.sql              seeded DB per qa-lead: 1 admin, 2 customers (quota 1), instance_types row, 2 hosts (blocks 20000/21000), images CURRENT, 1 RUNNING instance
  fixtures/sshkeys/              valid corpus (ed25519, rsa-3072, ecdsa, ed25519+comment) + invalid corpus (multiline, #cloud-config, PRIVATE KEY paste, empty, oversized, bare base64)
  fixtures/control/*.ctl         canned mockhived control files, one per vocabulary verb
  te0/journeys/j03_test.go       fail-create-once → FAILED-or-recovered → retry RUNNING (J03 Tier A)
  te0/journeys/j04_test.go       no-capacity both flavors: 409 + 10-min FAILED via skew (J04)
  te0/journeys/j06_test.go       DELETE during PROVISIONING, slow-create:60 (J06)
  te0/journeys/j07_test.go       auth/quota guardrails incl. H8 corpus + rate limit (J07)
  te0/journeys/j11p_test.go      drain/retire Tier-A partial: DRAINING no-placement, 409 has_active_instances, revoke→401 (J11p)
  te0/journeys/j12_test.go       ack-then-die requeue + duplicate-result no-op (J12)
  te0/integration/sched_test.go  scheduler: CP-1 concurrency, cursor wrap, R-13 pin onto DRAINING, R-15 disk clause
  te0/integration/state_test.go  every §4.1 transition row incl. reboot 409 + delete-during-reboot (CP-7/8/9/10)
  te0/integration/auth_test.go   AC-1/AC-2 API side, CP-12 session invalidation, CP-13 token TTL/replay, CP-14 quota
  te0/integration/cmd_test.go    command lifecycle: ACK-on-fetch attempts+1, first-result-wins, CP-11
  te0/integration/alert_test.go  report-drift:<kind> → alerter emits email artifact (R-32 item 4)
  te0/constraints/constraints_test.go  raw-SQL proofs of the 3 partial uniques (co-owned with Backend, T07 exit)
  te0/smoke/running_test.go      THE merge gate row: mockhived drives REQUESTED→RUNNING (R-36 compensating control)
  journeys/runner/runner.go      Tier-B journey runner: per-assertion records, JUnit XML + markdown emitter, artifact bundles
  journeys/sshprobe/probe.go     SSH helper: (cmd, expected_exit, stdout_regex); known_hosts pre-seeded from API fingerprints
  journeys/j01..j12/             scripted Tier-B steps per integration-testing.md catalog (J01,J02,J05,J08,J09,J10,J11-full)
  gate/golive.sh                 Host Go-Live Gate package (R-31): J09+J01+J05+J08+J10 + burn-in row + chaos-subset hooks
  gate/burnin.sh                 24 h loop: AC suite once, gpu_burn + nvidia-smi asserts, hourly SSH probe
  ci/te0-job.yml                 CI job snippet contributed to Infrastructure via PR (they own the YAML)
  Makefile                       make te0 / make smoke / make demo support (S1.9 demo < 5 min)
```

## 2. Module specs

### /mockhived (T14 — implements §2.10 "mockhived", §2.1 wire tables, R-31b)

`internal/wire` — structs mirror §2.1 verbatim; JSON tags are the contract:
- `RegisterReq{EnrollmentToken, WGPubkey, AgentVersion string; GPUs []GPU{PCIAddress, Model string; VRAMMB int}}` → `RegisterResp{HostID, AgentToken string; HeartbeatIntervalS, PortBlockStart, PortBlockSize int}`. No `vm_shape`, no `image_version` (R-09).
- `Heartbeat{AgentVersion string; RunningVMs []string; WGHandshakeAgeS int; DiskFreeGB, DiskTotalGB float64; PreflightErrors []string; Drift []DriftEntry; ImagesOK []string}` → `HeartbeatResp{ExpectedInstances []ExpectedInstance{InstanceID, State string; SSHPort int; GPUPCIAddress string}}`.
- `Command{ID, Type, InstanceID string; Payload json.RawMessage}`; `Result{Status string; ErrorMessage, Detail *json.RawMessage}`; CREATE-ok detail `{vm_ip, mac, host_key_fingerprints[]}` with fake-but-stable fingerprints (Sprint-1 demo "RUNNING w/ fake fingerprints").

Invariants: heartbeat sends the full field set every cycle; executor strictly serial; a heartbeat response of literal `{}` is a fatal conformance error (R-08 "never `{}`"). Error handling: 401 → log `AUTH REVOKED`, halt executing, retry register-loop per host-agent semantics (J11 asserts this).

`internal/faults` — `func Load(path string) (Plan, error)`; `func (p Plan) Effect(cmdType string) Effect`. Verbs and their specced effects (§2.10): `fail-create-once` (one `error` with step + stderr tail, then ok), `fail-create-always`, `ack-then-die` (ACK, no result, process exits; restart resumes via state-dir), `duplicate-result` (POST result twice), `slow-create:<s>`, `report-drift:<kind>` (inject `drift[]` entry next heartbeat; kinds = §2.1 drift vocabulary). Control file re-read at each command dispatch so tests flip modes mid-run.

`conformance/wire_test.go` — golden-file test failing on ANY divergence from `/contracts/wire-v1.md` (frozen at S1.0). This mechanizes the same-PR rule: a wire change that doesn't update mock + contract together is CI-red.

### /qa/harness + /qa/te0 (T15 — implements §2.10 TE-0 tier, M1 DoD, R-32/R-36)

- `func StartEnv(t *testing.T, o EnvOpts) *Env` — `Env{API *Client; DB *sql.DB; Mocks []*MockProc}`; applies migrations on scratch Postgres, loads `seed.sql`, enrolls N mockhiveds (≤3 per qa-lead cap), registers cleanup. Invariant: every test ends with the global cleanup sweep assertion (no non-terminal test instances; GPUs AVAILABLE; ports reallocatable) — sweep failure fails the test even if assertions passed (IT global rule).
- `func (e *Env) WaitState(id, state string, d time.Duration) error` — deadlines are the R-33 budgets scaled by SQL skew, never sleeps past CI sanity.
- `harness/skew.go` — `SkewRequeueDeadline(id, by)`, `SkewAckedAt(cmdID, by)`, `SkewHeartbeat(hostID, by)`: direct UPDATEs, the qa-lead-sanctioned way to compress 10-min sweeper deadlines into CI seconds. No app-code test backdoors (IT: "no test backdoors wanted").
- `constraints_test.go` (with Backend, S1.2/T07): raw INSERT/UPDATE proving (a) two non-terminal instances on one `(host_id, ssh_port)` → unique violation; (b) second PENDING/ACKED command for an instance → violation; (c) second `images.status='CURRENT'` → violation. Cites §6 partial uniques (UNIFIED_DESIGN lines 753–769) and §2.1 "constraint violation, not a bug".
- `alert_test.go`: mockhived `report-drift:vm-missing` → assert alerter produced an outbound email artifact (consumes T12's artifact seam) → R-32 item 4.
- `smoke/running_test.go`: the merge-blocking row — signup→key→create→RUNNING against mockhived (R-36 compensating control; M1 DoD).

### /qa/journeys + /qa/gate (journey automation — implements integration-testing.md catalog, R-31a, R-33)

- `runner.Record{Journey, Tier, AssertionID, Verdict, Duration, Detail}`; journey verdict = first failing assertion; cleanup always runs; outputs JUnit XML + markdown row appended to ops journal (IT "Pass/fail reporting"). Artifact bundle on failure: API transcript (tokens redacted), `events` rows, agent journal JSON, qemu log tail, `nft list table inet nodehive`, `wg show`.
- `sshprobe`: stock OpenSSH, `BatchMode=yes ConnectTimeout=10 PasswordAuthentication=no IdentitiesOnly=yes`, per-journey known_hosts pre-seeded from `host_key_fingerprints` then `StrictHostKeyChecking=yes`; ≤5 retries at 10 s spacing post-RUNNING is the only sanctioned retry; needing it records FLAKY; 3 consecutive FLAKY = FAIL.
- `gate/golive.sh` (T40): scripted single gate per R-31 — J09+J01+J05+J08+J10 on the target host, burn-in folded in as a mandatory row, chaos-subset rows invoked from Reliability's `/qa/chaos` scripts (we call, they own), per-host security rows checklist (IOMMU evidence, `nodehive_base` active, `aa-status`).

## 3. Interfaces

Exposed:
- `mockhived` binary + control-file vocabulary (R-31 verbs) — consumed by Backend (local dev loop), Frontend (T20 exit: "health panel renders mockhived heartbeat data"), Infrastructure (CI Tier-A job), Reliability (CP-row drivers where Tier-A applies).
- `/mockhived/conformance` golden files — the mechanical wire freeze; any team's wire PR must keep it green (same-PR rule, EXECUTION_CONTEXT shared-surface rule 1).
- `/qa/fixtures/seed.sql` + SSH key corpus — Backend may consume for T08 AC-2 cases; Frontend for screen rendering against a populated DB.
- `/qa/ci/te0-job.yml` — PR to Infrastructure (they own CI YAML); defines the merge gate.
- JUnit XML + markdown report format; `gate/golive.sh` CLI contract (founder runs it at M4).

Consumed:
- `/contracts/wire-v1.md` (S1.0 freeze) and §2.1 agent endpoints `/agent/register|heartbeat|commands|commands/:id/result` — mockhived speaks them verbatim.
- Customer `/v1/*` + admin `/v1/admin/*` per §2.1 tables; error envelope `{"error":{code,message}}`; `GET /healthz`.
- Postgres §6 schema (psql probes, skew helpers, constraint tests, seed.sql) — Backend owns migrations/numbering.
- T12 alerter email artifact seam (format TBD — Question Q2).
- TE-1/TE-2 hardware paths (gateway, installer, golden image) from Infrastructure/Host Agent for Tier-B execution only.

## 4. Test plan

| Test | Type | Proves | Maps to |
|---|---|---|---|
| wire conformance golden | unit | mockhived ⇔ contracts/wire-v1.md identical | T05 freeze, R-31b |
| faults vocabulary (6 cases) | unit | each verb produces its specced effect | T14 exit test |
| mockhived→RUNNING smoke | e2e (TE-0) | full create path, zero hardware; merge gate | T14/T15 exit, R-36, M1 DoD |
| j03 fail-retry | integration | FAILED w/ error_message, GPU/port freed, retry RUNNING | J03, CP-8 family |
| j04 no-capacity ×2 | integration | 409 immediate; skewed 10-min FAILED `no_capacity`, never SCHEDULED | J04, CP-7, AC-12 API side |
| j06 delete-during-provisioning | integration | one-in-flight holds; DELETE_VM only after CREATE terminal | J06, CP-3 |
| j07 guardrails | integration | quota 403, H8 422, dup 409, 11th login 429, cross-account 404, session kill 401 | J07, AC-1/AC-2, CP-12/14 |
| j11p drain/retire | integration | DRAINING no-placement; premature RETIRED 409; revoke→401 | J11 Tier-A, CP-15, R-18 |
| j12 ack-then-die + dup result | integration | 10-min requeue, attempts≤max, never re-placed, dup-result no-op | J12, CP-10/CP-11 |
| scheduler suite | integration | no double-allocation under N parallel creates; cursor wraps/skips; pin lands on DRAINING; disk clause | T11 exit, CP-1, R-11/R-13/R-15 |
| state-machine table | unit/integration | every §4.1 row incl. reboot 409 + delete-waits-for-reboot | T09 exit, R-02 |
| auth suite | integration | weak pw 422, 6th key 422, key→key block, token TTL/replay | T08 exit, CP-13, R-19 |
| command lifecycle | integration | ACK-on-fetch attempts+1; first-result-wins | T10 exit |
| constraint proofs ×3 | integration (SQL) | partial uniques are the safety net | T07 exit (w/ Backend), S1.2 |
| alert-path | integration | injected drift → email artifact | R-32(4), T12/T15 exit |
| J01/J02/J05/J08/J10/J11-full scripts | e2e (Tier B) | golden path, token path, reboot, fingerprints, power-cycle, retire — at R-33 budgets | T36/T43, AC-3..AC-14 |
| J09 + golive.sh dry-run | e2e | gate executes end-to-end from script (TE-1, GPU rows pending) | T40 exit, R-31a |
| burnin.sh | e2e | 24 h zero FAILED/drift, ≤1 wgwatch bounce/day | T42, R-31 burn-in row |

## 5. Task board (owner = Test Engineering)

| Task | Scope | Acceptance criteria | Sprint-1 | Deps |
|---|---|---|---|---|
| T14 | mockhived complete (wire, agentloop, vmstore, faults, dedupe, conformance) | Drives local monolith REQUESTED→RUNNING; all 6 verbs produce specced effects; conformance test green vs wire-v1 | YES (S1.7) | T05/S1.0 freeze; T10 for live integration (structs buildable from contract alone) |
| T15-ct (split) | Constraint tests, co-authored with Backend | 3 partial-unique violations proven on scratch Postgres in CI | YES (S1.2) | T07 (Backend) |
| T15a (split: core) | TE-0 core: harness, seed.sql, smoke RUNNING gate, J03/J04/J06/J07/J12, scheduler/state/auth/cmd suites, CI job snippet | CI red on any journey/transition regression; merge blocked without RUNNING proof | YES (S1.8) | T14; T11 (sched), T09/T08 (Backend); T06 CI (Infra) |
| T15b (split: deferred rows) | Alert-path test + J11-partial | Injected drift yields email artifact; J11p green | NO (alerter deferred from S1.6; admin PATCH slice unclear — Q1) | T12, T13 (Backend) |
| TJ (journey automation, feeds T36/T40/T43) | Tier-B runner, sshprobe, J01–J12 scripts, reporting/bundles | Scripts execute against TE-1; reports in JUnit+markdown; bundles complete | NO | T15a; T22/T23/T27–T35 (Infra/Host Agent); B2/B3 for Tier B |
| T40 | Host Go-Live Gate package | Dry-run end-to-end on TE-1 from the script, GPU rows marked pending | NO | T15, T37 (Reliability), B4 smart plugs |

## 6. Parallel-safety

Zero-coordination (start day 1 after S1.0): all of /mockhived (builds against the frozen contract file, not running code — IMPLEMENTATION_PLAN §4 Lane D explicitly); fixtures (SSH corpus, control files); harness client typed from §2.1 tables; runner/sshprobe/report scaffolding; gate script skeletons; seed.sql draft from §6 (finalized after T07 merges).

Waits: T15-ct → T07; T15a assembly → T08/T09/T11 endpoints + T06 CI; T15b → T12 alerter + T13 admin; live mockhived-vs-monolith integration → T10 deployed locally; Tier-B execution → T35 hardware bring-up (M3) and B2 (M4). CI YAML lands only via PR to Infrastructure.

## 7. Blockers

1. `/contracts/wire-v1.md` must exist (S1.0) before mockhived conformance pinning — T14 cannot declare done against §2.1 prose alone; the golden test needs the artifact.
2. T15a's merge-gate row requires T06 CI to accept our job snippet — Infrastructure PR turnaround is on Sprint-1's critical path (S1.8).
3. T15b alert-path is untestable until T12 defines how the SES seam exposes outbound mail to tests (the T12 exit test promises "an outbound email artifact … consumed by T15" but no format/location is specced).

## 8. Questions (CTO ruling requested)

- Q1: Does the S1.5 "minimal admin (T13 slice)" include `PATCH /v1/admin/hosts/:id` + revoke-token? If yes, J11-partial moves into Sprint-1 T15a; if no, it stays in T15b. We will not assume.
- Q2: Specify the alerter email artifact contract for TE-0 (file sink path? capture endpoint?) — Backend T12 owns the mechanism; we need it named to write the assertion.
- Q3: Ownership confirmation: plan §2 comps mark T35/T36/T40/T42/T43 as `qa`, but the EXECUTION_CONTEXT ownership row gives Test Eng "T14, T15, constraint tests, journey automation" and Reliability T37–T39. We plan the automation artifacts (scripts/harness/gate package) and assume shared execution with the founder on hardware — confirm.
- Q4: Who owns the S1.9 `make demo` script (<5 min)? It drives mockhived end-to-end, so we propose Test Eng, but it is unassigned.
- Q5: The control-file VERB vocabulary is frozen (§2.10); the file syntax is not. We will define a minimal documented syntax in /mockhived/README as fixture-CLI contract — confirm this is not treated as a wire change.
