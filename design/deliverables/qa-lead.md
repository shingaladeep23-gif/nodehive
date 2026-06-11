# QA Lead — V1 Test Plan & Acceptance Criteria

Role: QA Lead. Status: V1 test plan. Conforms to PROJECT_STATE.md (2026-06-10). Tests target the wave-1 specs as written: control-plane.md, host-agent.md, networking.md, vm-infra.md, security.md, storage.md, product-manager.md, ux-designer.md. Where deliverables disagree, the test assumption is stated inline and the disagreement is logged under Conflicts.

## Charter

Own the V1 test plan: acceptance criteria for the locked customer experience (create → SSH → nvidia-smi → delete, plus hard reboot per the PM's D5 ruling), component test plans keyed to spec sections, the pre-release regression checklist, and the test data/fixtures plan.
Decide the test environment tiers and what is deliberately not tested in V1.
Outputs: this document — criteria tables, GIVEN/WHEN/THEN cases, checklists, fixture specs.
Not mine: implementing tests (builder agents), security control design (Security role — their launch checklist is folded into regression here), runbook authoring (Ops).

## Test strategy

### Environment tiers (decision)

| Tier | What it is | What runs there |
|---|---|---|
| **TE-0 (CI, no hardware)** | Real control-plane monolith + Postgres + a **fake agent** fixture (see Fixtures) speaking the real `/agent/*` protocol with simulated timing/failures | All control-plane unit + integration tests; all state-machine, scheduler, auth, and command-lifecycle cases. Runs on every change |
| **TE-1 (dev laptop)** | FX705DD on live Linux: full stack — agent, libvirt, WG to a cheap test gateway VPS, scaled-down shape `gpu.dev0` (Fixtures) | Agent pipeline, reconcile, networking, and storage tests. GPU passthrough cases run only if the laptop's IOMMU gate passes; otherwise they wait for TE-2 |
| **TE-2 (first curated host)** | First real host during burn-in (PM host journey step 5) | Full acceptance suite AC-1…AC-14 at the real shape + 24 h burn-in. **Host goes live only after a clean pass** |

### Scope per component

| Component | Unit | Integration | E2E |
|---|---|---|---|
| Control plane | State-transition functions, port/WG-IP derivation, token hashing, SSH-key regex, error envelope | TE-0: scheduler tx vs concurrent requests, sweepers, command lifecycle, auth flows against real Postgres | Participates in AC suite |
| Host agent | Payload validation, MAC/IP derivation, journal read/write, nft ruleset rendering | TE-1: pipelines against real virsh/qemu-img/cloud-localds/nft; reconcile against seeded libvirt state | AC suite on TE-2 |
| Networking | none (config, not code) | TE-1: two-NAT path, MSS clamp, WG watchdog, DNAT lifecycle | AC-6 SSH path; gateway smoke test per host onboarding |
| VM infra (image) | none | Image build runbook gates 7 + 12 (vm-infra owns; QA witnesses) | AC-7/AC-8 verify image content in a live instance |
| Dashboard/UX | none | Manual script over ux-designer.md screen/state tables (one pass per release) | AC-1, AC-3, AC-14 exercised through the dashboard |
| Storage | none | Storage T1–T5 adopted verbatim into the agent/regression plans | Backup restore drill (storage owns; QA witnesses quarterly game-day) |

### Deliberate non-goals (V1)

- No load/performance testing — correctness beats throughput at <20 hosts (scheduler is serialized by design).
- No automated browser tests — server-rendered pages, one manual UX pass per release.
- No fuzzing beyond the SSH-key corpus — H8 says the key is the only guest-influenced string.
- No chaos automation — failure injection is manual and scripted (Fixtures), not a platform.
- No GPU-in-CI — passthrough cases run on TE-1/TE-2 hardware only, by hand.
- No penetration test — security.md defers it; its launch checklist is the substitute.

## V1 acceptance criteria

All criteria are binary pass/fail, run end-to-end on TE-2 as the host burn-in gate and re-run per release on TE-1 (scaled shape). Budgets assume free capacity and a healthy host; clock starts at the API call unless stated.

| # | Criterion | Pass condition | Budget (hard fail) |
|---|---|---|---|
| AC-1 | Signup + login | `POST /v1/auth/signup` → 201 + session; account `instance_quota=1`; weak password (<10) → 422 | 30 s of operator time |
| AC-2 | SSH key add | Valid ed25519 key → 201 with SHA-256 fingerprint; every key in the invalid corpus (Fixtures) → 422 at API | — |
| AC-3 | Create accepted | `POST /v1/instances` → 201, state REQUESTED | API responds < 2 s |
| AC-4 | Scheduling | State reaches SCHEDULED; gpus row ALLOCATED; ssh_port inside host's block; CREATE_VM PENDING | ≤ 20 s (15 s pass + margin) |
| AC-5 | Provisioning | State reaches RUNNING; `ssh_command` non-null; host-key fingerprints present on `GET /v1/instances/:id` | p50 ≤ 5 min; hard fail > 8 min |
| AC-6 | SSH login | From clean `known_hosts`: `ssh ubuntu@gw.nodehive.io -p <port>` logs in with the injected key, no password prompt; server fingerprint equals dashboard fingerprint | Connect ≤ 10 s |
| AC-7 | GPU present | `nvidia-smi` in-guest: exactly 1 GPU, correct model + VRAM, 0 running processes; driver matches image's pinned version | Command returns ≤ 5 s |
| AC-8 | Shape honest | `nproc`, `free -m`, `df -h /` match the shape sold (growpart filled the disk); hostname = `nh-<short_id>`; `sudo -n true` succeeds; `passwd` auth disabled (`sshd -T` per security checklist #4) | — |
| AC-9 | Soft reboot | `sudo reboot` in-guest → SSH back; instance stayed RUNNING throughout (no agent/control-plane involvement); pre-reboot marker file survives | SSH back ≤ 3 min |
| AC-10 | Hard reboot | `POST /v1/instances/:id/reboot` → REBOOT_VM DONE; SSH back; state RUNNING → RUNNING (no transition); marker file survives | SSH back ≤ 4 min (180 s probe + delivery) |
| AC-11 | Delete + zero residue | `DELETE` → DELETING → DESTROYED; subsequent SSH fails; on host: no `nh-<id>` domain (`virsh list --all`), no instance dir, no nft rule for the port, no DHCP reservation; GPU back to AVAILABLE; port reallocatable | DESTROYED ≤ 2 min |
| AC-12 | Honest failure | With zero capacity: create → FAILED, `error_message="no_capacity"`, at the 10-min deadline; dashboard shows "not billed" copy; quota slot returned | FAILED at 10 min ± 20 s |
| AC-13 | GPU reset soundness | CREATE→AC-7→DELETE ×3 back-to-back on the same GPU; every cycle's `nvidia-smi` works with no host reboot (vm-infra qualification check 8) | Each cycle within AC-5/AC-11 budgets |
| AC-14 | Time-to-first-SSH | Fresh account through dashboard: signup → successful SSH (PM metric 1) | ≤ 10 min total |

## Component test plans

### Control plane (control-plane.md §State machines, §Scheduler spec, §Auth design)

Control-plane.md's own six "Concrete test cases" are adopted as CP-1…CP-6 verbatim. Additions:

| ID | Spec ref | GIVEN | WHEN | THEN |
|---|---|---|---|---|
| CP-1..6 | §Scheduler "Concrete test cases" | — adopted verbatim: concurrent create race, agent-crash redelivery, DELETE-during-PROVISIONING, host-death-mid-provision no-double-place, 1000-cycle port uniqueness, DELETE_VM 5× fail → GPU FAULTY — | | |
| CP-7 | Instance table, row 4 | REQUESTED instance, no eligible host | 10-min `requeue_deadline` passes | FAILED, `error_message="no_capacity"`, event emitted; DELETE then → DESTROYED |
| CP-8 | Instance table, row 7 | CREATE_VM fails terminally twice (max_attempts=2), `placement_attempts` reaching 3 | third terminal failure | FAILED (not requeued); GPU + port freed each attempt |
| CP-9 | Host table + instance row 6 | Host ONLINE with PENDING (un-ACKED) CREATE_VM | no heartbeat for 60 s | Host OFFLINE; command FAILED `host_offline`; instance back to REQUESTED; GPU+port freed; placeable elsewhere |
| CP-10 | §Requeue "once ACKED…" | CREATE_VM ACKED, then host goes silent | sweeper passes | Instance NOT placed on a second host; 10-min ACKED sweep → PENDING (attempts < max) on same host only |
| CP-11 | Command table, last row | Command DONE | duplicate `POST /agent/commands/:id/result` (same and different status) | 200 no-op; instance state unchanged; first-result-wins |
| CP-12 | §Auth + security.md ◆ | Logged-in session | password changed | All sessions for account invalidated; old cookie → 401 (security checklist #13) |
| CP-13 | security.md token table | Enrollment token issued | replayed after successful register; used after 72 h | Both → 401 (single-use, TTL — see Conflicts C5 for the TTL number) |
| CP-14 | §API #1 | Account at quota (1 active instance) | second create | 403 `quota_exceeded`; after delete → create succeeds |
| CP-15 | hosts DRAINING | Host PATCHed DRAINING with a RUNNING instance | new create posted; then instance deleted; then PATCH RETIRED | Never placed on draining host; RETIRED only at zero active instances, else 409 |
| CP-16 | storage.md images table | One CURRENT image | new image flipped CURRENT in tx | Exactly one CURRENT enforced (partial unique); next placement stamps new `image_version`; running instances untouched |

### Host agent (host-agent.md §CREATE/§DELETE/§REBOOT pipelines, §Idempotency rules, §Reconcile-on-start)

| ID | Spec ref | GIVEN | WHEN | THEN |
|---|---|---|---|---|
| HA-1 | Idempotency rule 2 | CREATE_VM done, VM healthy | same CREATE_VM redelivered | SSH probe passes → `ok` with journaled detail; no rebuild, no second domain |
| HA-2 | Idempotency rule 2 | CREATE_VM journaled `started`, VM half-built (no SSH) | redelivery | Full DELETE body runs, then rebuild from scratch; never patch a half-built VM |
| HA-3 | CREATE step 1 + H8 | Payload with each invalid-corpus SSH key | CREATE executes | `error` `bad-ssh-key` at preconditions; nothing created (agent-side mirror of AC-2) |
| HA-4 | CREATE "on ANY step failure" | Fault injected at each step 2–9 (bad backing file, missing OVMF, occupied port, etc.) | step fails | Journal records step; full DELETE body runs; `error` + step + stderr tail; host shows zero residue |
| HA-5 | CREATE step 9 | VM that never answers SSH (corrupt seed label per vm-infra test 3) | 180 s deadline trips | `ssh-not-ready` + qemu log tail; full cleanup; instance requeued by control plane |
| HA-6 | DELETE pipeline | Instance already partially gone (domain undefined by hand, dir present) | DELETE_VM runs | Every step tolerates absence; `ok`; zero residue |
| HA-7 | REBOOT step 1 | Domain shut off (customer in-guest poweroff) | REBOOT_VM | `virsh start` path; SSH banner back ≤ 180 s; `ok`; no state change |
| HA-8 | REBOOT step 2 | Domain running but guest wedged (no banner after reset) | probe deadline trips | `error` `ssh-not-ready`, **no cleanup** — disk untouched |
| HA-9 | Reconcile step 3 | Agent killed between journal `started` and result, for each command type | agent restarts | CREATE: probe-pass → ok / probe-fail → DELETE body + `agent-restart` error; DELETE: re-run, ok; REBOOT: re-probe |
| HA-10 | Reconcile step 4 | Hand-built `nh-*` domain not in `expected_instances` | reconcile runs | Orphan deleted; `orphan-cleaned` drift in heartbeat |
| HA-11 | Reconcile step 5 | Expected RUNNING instance, domain destroyed by hand | reconcile | `vm-missing` drift reported; agent does NOT self-recreate |
| HA-12 | Reconcile step 6 | Host rebooted (nft rules gone by design) | agent starts | Entire `inet nodehive` table rebuilt from expected set; DHCP reservations re-asserted; SSH re-probed; AC-6 passes again |
| HA-13 | CREATE step 8 | Existing DNAT rule for the assigned port → different IP | CREATE reaches dnat step | Hard `error` `port-conflict`; rule never overwritten; drift reported |
| HA-14 | resultq / Idempotency rule 5 | Control plane unreachable when result is ready | connectivity returns (also: across an agent restart) | Result retried until 2xx; next command not started before result journaled |
| HA-15 | imagesync + storage T3 | One byte flipped in golden image (`chattr -i` first) | preflight + CREATE | sha mismatch in `preflight_errors`; CREATE fails `image-checksum`; re-download repairs |
| HA-16 | storage T1/T5 | Disk ballooned below thresholds | heartbeat + forced CREATE; guest `dd` at near-zero | CRITICAL event, placement stops, `insufficient-disk` error; guest pauses on ENOSPC, resumes uncorrupted (`error_policy='enospc'`) |

### Networking (networking.md §DNAT rule lifecycle, §SSH path engineering, §Failure modes)

| ID | Spec ref | GIVEN | WHEN | THEN |
|---|---|---|---|---|
| NET-1 | DNAT invariants 1–3; failure #1 — **the named forward-precedence case networking demanded** | Running VM, fresh agent install | customer connects via gateway port | Connection succeeds; agent's forward accept (priority filter−1) evaluates before libvirt's reject. FAIL signature to assert against: gateway + host DNAT counters increment but client gets refused/timeout |
| NET-2 | Invariant 1 | Connection attempted to `<ssh_port>` arriving on the host's **LAN** interface | — | Dropped — DNAT matches `iif wg0` only |
| NET-3 | §MTU budget; failure #2 | Established SSH session | `ls` of a large dir; clamp rules removed, repeated | With clamp: output streams. Without: session hangs on first full-size packet (regression signature); `ping -M do -s 1352 10.77.0.1` is the diagnostic |
| NET-4 | §Reconnection watchdog; failure #3 | Host WG tunnel forced dead (drop UDP 51820 outbound via nft fixture) | handshake age exceeds 180 s | wgwatch bounces wg0 within 60 s of threshold; `wg_handshake_age_s` visible in heartbeat; SSH path recovers; total outage ≤ 5 min |
| NET-5 | §Host public IP changes; failure #4 | Live SSH session with a long-running output | host's source IP/port changed (NAT remap simulation) | Session survives; blip ≤ 75 s; no rule or control-plane changes needed |
| NET-6 | failure #5 | Gateway rebooted | boot completes | wg0 + nftables auto-start; all host tunnels re-establish ≤ 2 min; AC-6 passes on every live instance |
| NET-7 | failure #6 / #10 | Instance deleted, port recycled to a new instance (cursor or lowest-free — see C4) | old customer reconnects | Reaches the NEW VM only after `REMOTE HOST IDENTIFICATION HAS CHANGED`; never silently lands in a stale VM (rule removed at delete — AC-11) |
| NET-8 | security.md H4/H5/H6 + gateway hardening | Shell inside a guest | probe `192.168.122.1:22`, host LAN IP, `10.77.0.1:22`, outbound :25, peer VM IP; external nmap of gateway | All blocked; `curl https://example.com` works; nmap shows only 51820/udp + allowlisted 22 + 20000–59999 `iif <pub-if>` (security checklist #2/#3/#6/#7) |
| NET-9 | §Gateway provisioning step 8 | New host onboarded | smoke test | `wg show` handshake; `nc -vz gw 20000+n` increments host nft counter — gate before burn-in |

## Regression checklist

Run before every release/config rollout; full list on TE-1, AC suite on one live host during a maintenance window.

1. [ ] AC-3→AC-11 golden path (create, SSH, nvidia-smi, hard reboot, delete, residue)
2. [ ] AC-12 no-capacity honest failure
3. [ ] CP-1 concurrency race + CP-11 duplicate result
4. [ ] CP-9/CP-10 host-offline requeue + no-double-place
5. [ ] HA-1/HA-2 CREATE idempotency both branches
6. [ ] HA-9 crash-mid-command reconcile (one command type, rotating)
7. [ ] HA-12 host-reboot rule rebuild
8. [ ] NET-1 forward-precedence (the #1 trap — never skip)
9. [ ] NET-3 MSS clamp present (`ping -M do -s 1352`)
10. [ ] NET-4 WG watchdog bounce
11. [ ] AC-2/HA-3 SSH-key injection corpus (API and agent layers)
12. [ ] Security launch checklist #4, #9, #10, #13, #14 (sshd config, no raw tokens, rate limit, session kill, key guard)
13. [ ] Storage T2 deletion guarantee + T3 corrupt image
14. [ ] Monthly backup-restore drill logged green (storage.md drill — witness, don't re-run)
15. [ ] Manual UX pass: state-badge table + empty/error/loading table in ux-designer.md

## Test data + fixtures plan

| Fixture | Spec | Owner |
|---|---|---|
| **Fake agent** (the load-bearing fixture) | Stub binary speaking the full `/agent/*` protocol against the real control plane: register, heartbeat with scriptable `running_vms`/drift/`preflight_errors`, long-poll, scriptable per-command outcomes (ok / error / ack-then-vanish / duplicate result / delayed result). Enables every CP case in CI with zero hardware | QA builds; Host-Agent reviews protocol fidelity |
| **Seeded DB** | SQL fixture: 1 admin (≥16-char password), 2 customers (quota 1), `instance_types` row, 2 hosts with port blocks 20000/21000, `images` CURRENT row, 1 RUNNING instance | QA, from control-plane schema |
| **SSH key corpus** | Valid: ed25519, rsa-3072, ecdsa, ed25519-with-comment. Invalid: multiline, comment containing `#cloud-config`, `-----BEGIN PRIVATE KEY-----` paste, empty, oversized, bare base64 (vm-infra key-validation cases adopted) | QA |
| **`gpu.dev0` scaled shape** | TE-1-only instance_type: 2 vCPU / 3 GB / 20 GB, GTX 1050 — validates pipelines, not hosts (PROJECT_STATE ground truth). Never visible to customers | QA defines; VM-Infra sanctions |
| **Fault-injection scripts** | nft drop of UDP 51820 (NET-4); `fallocate` disk balloon (HA-16); `chattr -i` + byte-flip (HA-15); `virsh destroy`/`undefine` by hand (HA-10/11); kill -9 agent at journaled step (HA-9) | QA |
| **Burn-in script (TE-2)** | 24 h: AC suite once, then looped `gpu_burn`/`nvidia-smi` assertions + hourly SSH probe; pass = zero FAILED states, zero drift events, zero watchdog bounces > 1/day | QA; founder runs per PM host journey step 5 |
| **Test gateway VPS** | Second cheap VPS built from networking's runbook, peered to TE-1 only — production gateway is never a test target | QA + founder |

## DEFERRED

- Load/perf testing — single-goroutine scheduler, <20 hosts; nothing to saturate.
- Automated browser/UI tests — manual pass per release on server-rendered pages.
- Chaos/fault-injection platform — manual scripts cover V1's enumerated failure modes.
- CI on real GPU hardware — passthrough cases are hand-run on TE-1/TE-2.
- Soak testing beyond the 24 h burn-in — burn-in is the V1 soak.
- Penetration testing — security.md defers to first-revenue; launch checklist substitutes.
- IPv6 path testing — IPv6 disabled by design (networking).
- Multi-host scheduler scale tests (>3 hosts) — fake-agent count is capped at 3 in CI; revisit at host 10.

## Dependencies

- **Control Plane**: amend spec with `REBOOT_VM` (CHECK constraint, max_attempts=3) + `POST /v1/instances/:id/reboot` and `expected_instances[]` in heartbeat response — AC-10, HA-7…HA-12 are untestable without them; admin host-pin mechanism for burn-in (PM journey step 5); DB seed/reset scripts for TE-0.
- **Host Agent**: review fake-agent protocol fidelity; publish journal file format (fixtures + storage restore drill depend on it); stable machine-readable error-step strings (`gpu-not-vfio`, `port-conflict`, …) — assertions key on them.
- **VM Infra**: sanction `gpu.dev0` dev shape; a TESTING-status image build with published sha for HA-15; corrupt-seed-label fixture method for HA-5.
- **Networking**: test gateway VPS runbook execution; confirm NET-1's counter-based FAIL signature is observable (`nft list counters`).
- **Security**: co-own regression item 12; agree the launch checklist runs once fully before first paying customer with QA witnessing.
- **Storage**: T1–T5 adopted verbatim (mapped to HA-15/HA-16, AC-11); QA witnesses monthly/quarterly drills.
- **PM/Founder**: ratify AC timing budgets (esp. 8-min provisioning hard fail vs the "<5 min expected" copy); arbitrate Conflicts C1–C6.

## Conflicts

**With PROJECT_STATE: none.** Cross-deliverable contradictions that block unambiguous test assertions — PM/Program Manager to arbitrate:

- **C1 — Instance shape mismatch** (also flagged by security.md): product-manager.md and ux-designer.md sell "RTX 4090 · 8 vCPU · 32 GB · 200 GB"; vm-infra.md `gpu.c1` is 28 vCPU / 48 GB / 500 GB. AC-8 asserts "matches the shape sold" — currently two different answers. Test assumption until ruled: vm-infra's table is authoritative (it owns shapes).
- **C2 — Capacity endpoint triplication**: PM asks for `GET /v1/capacity`, control-plane ships `GET /v1/instance-types` (with `available_count`), UX asks for `GET /v1/classes`. One endpoint should exist; tests target `GET /v1/instance-types.available_count` until ruled.
- **C3 — Class count**: PM ruled ONE class at launch; ux-designer.md wireframes show two (4090 + 3090) and a `host_class` create param. AC suite assumes one class, no class param (PM ruling + control-plane "instance_type req if >1 class exists").
- **C4 — Port selection**: control-plane.md picks lowest-free; networking.md specifies a per-host cursor. NET-7's expected frequency differs. Tests assert only the invariant both share (partial unique index; no silent reuse while active) until ruled.
- **C5 — Enrollment token TTL/prefix**: security.md mandates 72 h and `nh_enroll_`; ux-designer.md wizard says "valid 24h" and `nhe_`. CP-13 asserts 72 h (security owns token lifecycle) — UX copy needs the fix.
- **C6 — Uplink floor**: vm-infra qualification check 9 says ≥50 Mbps; UX wizard checklist says "25 Mbps+". Burn-in gate uses 50.
- **C7 — Stale cross-references, for the Coordinator**: networking.md's Conflicts #1/#2/#4 cite host-agent behaviors (`iptables -A FORWARD`, lease-polled DNAT target, `wg_up` bool) that the current host-agent.md already fixed (nft `inet nodehive` at priority filter−1, DHCP-reservation target, `wg_handshake_age_s`). No open disagreement — tests target current host-agent.md — but the stale text invites someone to "fix" the wrong thing.
