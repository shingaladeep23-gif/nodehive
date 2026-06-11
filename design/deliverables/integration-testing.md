# Integration Testing — End-to-End Journeys, E2E Environment, SSH Automation (V1)

Role: Integration Testing Lead. Status: V1 spec. Conforms to PROJECT_STATE.md (2026-06-10). Aligned with product-manager.md (journeys), control-plane.md (API/state machines — field names used verbatim), host-agent.md (pipelines/protocol), networking.md (SSH path), vm-infra.md, security.md, storage.md.

## Charter
Define the V1 end-to-end test suite: 12 critical journeys across customer/host/admin personas, executed against the real stack where physics matters and a mock agent where it does not.
Own the E2E environment spec, the SSH automation harness, and pass/fail reporting that gates launch, new hosts, and image rollouts.
Not mine: unit tests inside each component (component owners), security pen testing (deferred per security.md), the launch security checklist itself (security.md owns; I execute the testable rows).

## Journey catalog

Conventions: API paths/fields are control-plane.md's verbatim. Tier A = mock agent (`mockhived`), no GPU, runs anywhere. Tier B = real GPU host + real gateway. Global cleanup rule applies to every journey (see end of section). `wait_state(id, S, T)` = poll `GET /v1/instances/:id` every 5 s until `state == S` or deadline `T`.

### J01 — Customer golden path: signup → SSH → delete [customer, Tier B]
- **Pre:** ≥1 host ONLINE with an AVAILABLE GPU; clean test mailbox-less account namespace.
- **Steps:** `POST /v1/auth/signup` → `POST /v1/ssh-keys` (test ed25519 pubkey) → `GET /v1/instance-types` (capture `available_count`, shape) → `POST /v1/instances {ssh_key_id, name:"e2e-j01"}` → `wait_state(RUNNING, 10m)` → SSH via returned `ssh_command` → run `nvidia-smi`, `cloud-init status`, `hostname`, `sudo -n true`, write 1 GB with `dd` → `DELETE /v1/instances/:id` → `wait_state(DESTROYED, 10m)`.
- **Assert:** signup 201 + session cookie; create 201 `state:"REQUESTED"`; states observed advance only forward through REQUESTED/SCHEDULED→PROVISIONING→RUNNING; `ssh_command` null until RUNNING then equals `ssh ubuntu@gw.nodehive.io -p <ssh_port>` with port inside the host's block; SSH login as `ubuntu` works key-only (password auth refused); `nvidia-smi` lists the GPU with correct VRAM, zero processes; `cloud-init status` = done; hostname = `nh-<short_id>`; **wall clock signup→successful SSH < 10 min** (PM metric 1); delete returns 202; final `available_count` restored.
- **Cleanup:** global sweep.

### J02 — API-token path (curl-only lifecycle) [customer, Tier B]
- **Pre:** J01 account exists.
- **Steps:** `POST /v1/api-keys` from session → capture `token` → drive create/get/list/delete entirely via `Authorization: Bearer nh_live_…` → then `DELETE /v1/api-keys/:id` → retry a call with the revoked token.
- **Assert:** token returned exactly once (second `GET /v1/api-keys` shows metadata, never the token); full lifecycle works without a cookie; `POST /v1/api-keys` with a bearer (not session) → 401 (no key→key escalation, per control-plane); revoked token → 401; `last_used_at` updates.
- **Cleanup:** global sweep + delete key.

### J03 — Honest provisioning failure → retry succeeds [customer, Tier A and B]
- **Pre:** Tier A: mock agent set to `fail-create-once` (returns `status:"error"` with step + stderr tail, then succeeds). Tier B: corrupt the host's golden image byte (storage T3) for one create, restore after.
- **Steps:** create instance → observe FAILED-or-recovered path → if FAILED, verify copy fields → create again → RUNNING.
- **Assert:** terminal failure path sets `state:"FAILED"` with non-empty `error_message`; GPU returns to AVAILABLE and port is reusable (psql check); requeue honors `placement_attempts ≤ 3`; dashboard copy contract holds: `error_message` is surfaced verbatim on `GET /v1/instances/:id` ("not billed, capacity returned" is UI copy, not API); retry instance reaches RUNNING.
- **Cleanup:** restore image; global sweep.

### J04 — No capacity, two flavors [customer, Tier A]
- **Pre:** (a) zero non-RETIRED hosts for the class; (b) one host whose only GPU is ALLOCATED to a long-lived filler instance.
- **Steps:** (a) `POST /v1/instances` → expect immediate refusal. (b) create → instance queues → wait past the 10-min deadline.
- **Assert:** (a) 409 `no_capacity`; (b) instance stays REQUESTED, then flips FAILED with `error_message:"no_capacity"` at `requeue_deadline` (+/- one 15 s sweeper pass); never SCHEDULED; `GET /v1/instance-types` showed `available_count: 0` beforehand (create form's sold-out signal).
- **Cleanup:** delete filler; global sweep.

### J05 — Force reboot of a wedged VM [customer, Tier B]
- **Pre:** RUNNING instance from J01 flow; marker file written in-guest (`touch /home/ubuntu/e2e-marker`).
- **Steps:** simulate hang: in-guest `sudo poweroff` (the realistic customer-poweroff case host-agent covers) → confirm SSH dead → `POST /v1/instances/:id/reboot` → wait for SSH to answer again → check marker.
- **Assert:** instance `state` remains RUNNING throughout (RUNNING→RUNNING per PM ruling — no new states observed); REBOOT_VM handles the shut-off domain via `virsh start`; SSH banner answers within 180 s of command DONE; marker file present (disk survives, matching storage's semantics table); second reboot while running is also `ok` (idempotency).
- **Cleanup:** delete instance; global sweep.

### J06 — DELETE during PROVISIONING (ordering race) [customer, Tier A]
- **Pre:** mock agent configured with 60 s CREATE delay.
- **Steps:** create → wait for PROVISIONING → `DELETE /v1/instances/:id` mid-create → let CREATE finish → observe.
- **Assert:** no DELETE_VM is enqueued while CREATE_VM is in flight (one-in-flight partial unique holds — psql probe shows ≤1 PENDING/ACKED command for the instance at all times); after CREATE_VM DONE, DELETE_VM is inserted, state→DELETING→DESTROYED; if CREATE_VM fails instead, state→DESTROYED directly; GPU AVAILABLE and port reusable at the end of both branches. (Control-plane test case 3, executed end-to-end.)
- **Cleanup:** global sweep.

### J07 — Auth and quota guardrails [customer, Tier A]
- **Pre:** fresh account (default `instance_quota=1`); one RUNNING (mock) instance.
- **Steps & assert pairs:** second `POST /v1/instances` → 403 `quota_exceeded`. `POST /v1/ssh-keys` with a key containing `\n#cloud-config` → 422 `invalid_public_key` (security H8 at the API layer). Duplicate key → 409 `duplicate_key`. 11 logins in one minute from one IP → 11th is 429. Change password (via founder-reset path: direct hash update) → prior `nh_session` cookie → 401 (security ◆). `GET /v1/instances/:id` for another account's instance → 404.
- **Cleanup:** global sweep.

### J08 — First-connect trust: host-key fingerprints [customer, Tier B]
- **Pre:** RUNNING instance.
- **Steps:** read `host_key_fingerprints` from `GET /v1/instances/:id` → run `ssh-keyscan -p <ssh_port> gw.nodehive.io` from the runner (outside the WG mesh) → compute SHA256 fingerprints → compare.
- **Assert:** ≥1 fingerprint returned by API; keyscan-through-gateway fingerprints exactly match the API's set (proves no MITM on the static path and that the agent scanned the right VM); SSH with `StrictHostKeyChecking=yes` against a known_hosts entry built from the API fingerprint succeeds.
- **Cleanup:** global sweep.

### J09 — Host enrollment → burn-in → live [host+admin, Tier B]
- **Pre:** qualified GPU machine with fresh Ubuntu 24.04; gateway provisioned; admin account.
- **Steps:** `POST /v1/admin/hosts` (capture one-time enrollment token) → run installer (hard gates: IOMMU clean, GPU vfio-bound, image sha256 OK, WG up) → founder gateway step (peer + DNAT block) → agent registers + heartbeats → host ONLINE in `GET /v1/admin/hosts` → create burn-in instance **pinned to this host** (admin pin — dependency) → inside guest run the security pass tests: `nc -w3 192.168.122.1 22` times out (H4), `ping 192.168.1.1` fails and `nc -w3 10.77.0.1 22` fails and `nc -w3 <smtp> 25` fails while `curl https://example.com` works (H5) → CREATE→DELETE→CREATE ×3 back-to-back, `nvidia-smi` each time (vm-infra check 8, GPU reset behavior) → delete.
- **Assert:** register 200 with `port_block_start` matching the admin record; replayed register with the spent token → 401 (single-use); token older than 72 h → 401 (security TTL); heartbeat interval honored (15 s ±2); all isolation probes pass; 3× recreate needs no host reboot; zero residue after final delete.
- **Cleanup:** host left ONLINE (it IS the Tier-B fixture) or set DRAINING.

### J10 — Host power-cycle resilience [host, Tier B]
- **Pre:** one RUNNING instance with in-guest marker file.
- **Steps:** `sudo reboot` the **host** machine → wait for host OFFLINE (≤75 s) then ONLINE again → wait for SSH path to return → verify marker.
- **Assert:** during the outage `GET /v1/instances/:id` shows `state:"RUNNING"` + `host_reachable:false` (no auto-eviction — locked policy); host flips OFFLINE within 60 s of last heartbeat and back ONLINE on first heartbeat; libvirt autostart + agent reconcile rebuild the DNAT table from `expected_instances` — **named assertion: customer SSH through gw:port works again** (this is the FORWARD-precedence trap from networking; gateway and host DNAT counters incrementing while SSH fails = FAIL); marker file intact; heartbeat `drift[]` settles to empty.
- **Cleanup:** delete instance; global sweep.

### J11 — Drain, offboard, retire [admin, Tier A and B]
- **Pre:** host ONLINE with one RUNNING instance.
- **Steps:** `PATCH /v1/admin/hosts/:id {status:"DRAINING"}` → attempt a create → `PATCH {status:"RETIRED"}` with the instance still live → delete the instance → PATCH RETIRED again → (Tier B) attempt agent calls with the revoked token.
- **Assert:** DRAINING host receives no placement (create queues or 409s per capacity); existing instance untouched and reachable; premature RETIRED → 409 `has_active_instances`; after instance deletion RETIRED succeeds; agent gets 401, logs `AUTH REVOKED`, halts executing (host-agent failure matrix); host's GPUs flip FAULTY; port block remains reserved.
- **Cleanup:** re-enroll fixture host if Tier B.

### J12 — Agent crash + duplicate-delivery idempotency [admin, Tier A]
- **Pre:** mock agent in `ack-then-die` mode (ACKs CREATE_VM, posts no result, restarts after 11 min); then `duplicate-result` mode.
- **Steps:** create instance → mock dies post-ACK → sweeper requeues at 10 min → restarted mock receives redelivery, journal says "seen", completes, posts result **twice**.
- **Assert:** command redelivered only after the 10-min sweep; `attempts` increments to 2, never exceeds `max_attempts`; instance ends RUNNING exactly once (never two allocations — instance was never re-placed on another host while ACKED, control-plane requeue rule); duplicate result → 200 `{recorded:true}` no-op, no double state transition in `events`; with `attempts = max_attempts` exhausted variant, instance → FAILED and GPU freed.
- **Cleanup:** global sweep.

**Global cleanup sweep (every journey, Tier B):** all test instances DESTROYED via API; on host: `virsh list --all` has no `nh-*` test domains, `/var/lib/nodehive/instances/` empty of test IDs, `nft list table inet nodehive` has no test-port rules; in DB: test GPUs `AVAILABLE`, no non-terminal test instance rows, partial-unique port index allows reallocation. Sweep failure fails the journey even if all assertions passed.

## E2E environment spec

**Topology (env-e2e):** one control-plane box (monolith + Postgres 16; dev machine acceptable), one real gateway VPS built from networking's runbook (this is also the production gateway rehearsal — gateway is cattle), **one real GPU host loop**: the first qualified prosumer host (RTX 3000/4000-class) running `nodehived`, vfio-bound GPU, golden image synced. The FX705DD dev laptop validates runbook steps and Tier-A flows only — it cannot host Tier B at any defined shape (per vm-infra; pending IOMMU verification). Until the first qualified host exists, Tier B is **blocked** and Tier A is the gate.

**Mock agent (`mockhived`) — what can be faked.** A small process implementing host-agent's wire protocol verbatim: register, heartbeat (with `running_vms`, `wg_handshake_age_s`, `disk_free_gb`, `preflight_errors`, `drift`), long-poll, result posting, journal-equivalent dedupe. VMs are in-memory records; "SSH readiness" is a configurable delay. Failure-injection modes (set per command via control file): `fail-create-once`, `fail-create-always`, `ack-then-die`, `duplicate-result`, `slow-create:<secs>`, `report-drift:<kind>`. Mockhived is conformance-pinned to host-agent.md's field tables; any protocol change must update mock + tests in the same change.

**What must be real (cannot be faked honestly):** VFIO passthrough + NVIDIA driver init in guest; cloud-init key injection timing; SSH banner readiness semantics; host DNAT/FORWARD rule precedence vs libvirt's reject rules; WireGuard MTU/keepalive/roaming behavior on a residential uplink; GPU reset across delete→create; host reboot autostart + reconcile; gateway ranged DNAT + SNAT. These are exactly the layers where the design has named traps (networking failure modes 1–2, vm-infra check 8) — mocking them would test our assumptions against themselves.

**Tier map:** Tier A = J03, J04, J06, J07, J11(partial), J12 — runs on every merge, no hardware. Tier B = J01, J02, J05, J08, J09, J10, J11(full) — runs nightly when a fixture host exists, and mandatorily per gate (below). Test data: dedicated `e2e+<run-id>@nodehive.io` accounts; one shared test SSH keypair `nh-e2e-ed25519` (private key on the runner only, 0600).

## SSH automation approach

- **Client:** stock OpenSSH from the runner, never expect/pty scripting. Standard options: `-o BatchMode=yes -o ConnectTimeout=10 -o PasswordAuthentication=no -o IdentitiesOnly=yes -i nh-e2e-ed25519 -o UserKnownHostsFile=<per-journey file>`.
- **Host-key policy:** per-journey known_hosts file **pre-seeded from the API's `host_key_fingerprints`** (J08 proves the mechanism; every other journey then runs `StrictHostKeyChecking=yes`). Ports recycle (cursor or lowest-free — see Conflicts), so known_hosts is never shared across journeys.
- **Assertions = remote command exit codes + captured stdout:** `ssh … 'nvidia-smi --query-gpu=memory.total --format=csv,noheader'`, `cloud-init status --wait`, `sudo -n true`, negative probes via `nc -w3` exit codes. A helper wraps each as `(cmd, expected_exit, stdout_regex)`.
- **Readiness/retry policy:** state polling every 5 s against the API; SSH connect attempts retried up to 5× at 10 s spacing after RUNNING (allows the 25–75 s WG roaming blip per networking — the **only** sanctioned retry in the suite); a journey that needed the retry is recorded FLAKY, not silently green.
- **Negative SSH tests:** password auth attempt (`-o PreferredAuthentications=password,PubkeyAuthentication=no`) must fail; root login must fail; connection to a DESTROYED instance's old port must refuse or time out within 15 s.

## Pass/fail reporting

- **Record per assertion:** `{journey, tier, assertion_id, verdict, duration, detail}`. Journey verdict = first failing assertion; remaining assertions still attempted where safe (cleanup always runs).
- **Artifact bundle on any failure:** full API request/response transcript (tokens redacted per security's logging rule), `events` rows for the entity (psql), agent `journal/<command_id>.json`, last 50 lines of `/var/log/libvirt/qemu/nh-<id>.log`, `nft list table inet nodehive`, `wg show` from host and gateway. Bundles named `<run-id>/<journey>/` in the ops repo.
- **Outputs:** JUnit XML (machine) + one markdown summary table per run appended to the ops journal: journey | tier | verdict | duration | first-failure | time-to-first-SSH (J01 feeds PM metric 1 directly).
- **Gates (decided):** **Gate-1** every merge: all Tier A green. **Gate-2** new host goes live: J09 + J01 + J05 + J08 + J10 green **on that host** — this subsumes and replaces ad-hoc burn-in checks (the 24 h GPU burn-in remains a founder step alongside). **Gate-3** image rollout: J01 green on the canary host with the TESTING image before the CURRENT flip (storage rollout step 3). **Gate-launch** first paying customer: all 12 journeys green + security checklist testable rows (4, 6, 7, 10, 11, 12, 13, 14) executed — several are literal subsets of J01/J07/J09/J11.
- **Flake policy:** zero retries of journeys; FLAKY count tracked per run; 3 consecutive FLAKY on the same assertion = treated as FAIL (residential links are in-scope reality, not an excuse).

## DEFERRED
- Load/perf testing (concurrent creates beyond the 2-instance race) — correctness over throughput at <20 hosts.
- Browser/UI automation of the dashboard — server-rendered pages; founder manual pass per release; tests hit the API the pages consume.
- Continuous synthetic canary instance per host — Gate-2 + heartbeat alerting covers V1; standing canary costs a GPU.
- Multi-host fleet tests (>2 hosts) — topology is per-host independent by design; two hosts prove the isolation seams.
- Automated chaos schedule (random agent/host kills) — J10/J12 are the deterministic versions; randomized chaos post-V1.
- CI hardware farm / self-hosted GPU runners — one fixture host, nightly, founder-supervised.
- Gateway failover testing — gateway is rebuild-from-runbook cattle; restore drill is the test (storage owns DB drill).
- Automated test-result dashboards — markdown table in ops journal suffices for one founder.

## Dependencies
- **Control Plane:** admin mechanism to pin an instance to a host (J09, Gate-3 — already a PM dependency, still unspecced); `REBOOT_VM` in the commands CHECK + `POST /v1/instances/:id/reboot` (J05; PM ruling needs propagation); `expected_instances[]` in heartbeat response (J10/J12 reconcile assertions depend on it; host-agent's flagged delta); `host_key_fingerprints` surfaced on `GET /v1/instances/:id` (J08); seedable test accounts via plain signup is sufficient — no test backdoors wanted.
- **Host Agent:** protocol field tables frozen as the mockhived conformance contract; journal file format stability (failure forensics + storage's restore drill both read it); human-readable `error_step` strings (J03 asserts surfacing).
- **Networking:** runner access path for `ssh-keyscan` against `gw.nodehive.io:<port>` from outside the mesh (plain internet — confirmed by design); gateway conn-log access for J08 forensics if needed.
- **VM Infra:** a scaled-down throwaway shape for dev-laptop runbook validation (Tier A adjacent, explicitly not Tier B).
- **Security:** mapping of launch-checklist rows 4/6/7/10–14 to my journey assertions accepted as their verification evidence.
- **PM / Founder:** ratify the gate definitions (esp. Gate-2 replacing ad-hoc go-live checks); provide the first qualified GPU host — Tier B is blocked until it exists; budget one gateway VPS for env-e2e (doubles as production rehearsal).

## Conflicts
1. **Availability endpoint named three ways:** PM `GET /v1/capacity`, control-plane `GET /v1/instance-types`, UX `GET /v1/classes`. Tests target control-plane's `GET /v1/instance-types` (API owner); PM/Coordinator should collapse the other two names.
2. **Reboot still DEFERRED in control-plane.md** while PM ruled it SHIPS and host-agent specced REBOOT_VM. J05 is unrunnable until the one-line amendment lands (already flagged by PM/UX/host-agent — recorded here as test-blocking).
3. **Heartbeat-response payload:** control-plane returns `{}`; host-agent requires `expected_instances[]`; J10's reconcile assertions are unverifiable without it. Same arbitration bucket host-agent opened.
4. **Stale cross-reference between networking.md and host-agent.md:** networking's Conflict #1 describes host-agent's DNAT as iptables-nft with an `-A FORWARD` bug, but host-agent.md as written uses a native nftables table `inet nodehive` at priority filter−1 with atomic replace. The documents appear to describe each other's earlier drafts. The underlying trap (FORWARD precedence vs libvirt reject) is real regardless of mechanism and is a named assertion in J09/J10; Coordinator should sync the two texts.
5. **Enrollment token TTL/prefix:** UX wizard copy says "valid 24h" and shows `nhe_…`; security mandates 72 h and `nh_enroll_…`. J09 asserts 72 h per security (token-lifecycle owner); UX copy needs the edit.
6. **Shape mismatch (already flagged by security):** PM/UX show 8 vCPU/32 GB/200 GB for RTX 4090 vs vm-infra `gpu.c1` 28/48/500. Tests deliberately parameterize shape from `GET /v1/instance-types` rather than hardcoding, so they survive either ruling.
7. **Class count:** PM ruled ONE class at launch; UX wireframes render two. Tests assume one class; no test impact, copy-level fix.
8. **Port selection:** networking specifies a per-host cursor; control-plane specifies lowest-free. The global cleanup sweep's "port reusable" assertion passes under both; J08's known_hosts isolation makes the suite indifferent — but the suite cannot assert "rare host-key-changed" until PM picks one.
