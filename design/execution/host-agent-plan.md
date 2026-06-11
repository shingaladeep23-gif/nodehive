# Host Agent Team — Code Plan (`/agent`)

Status: implementation artifact. Architecture FROZEN per EXECUTION_CONTEXT.md. Covers T27–T34 with audit splits (T29a/T29b; reconciler as own module/task; preflight as own task). Owner: Host Agent team. Directory: `/agent` only.

## 1. File tree

```
/agent
  cmd/nodehived/main.go            # entrypoint: supervisor wiring, signal handling, module lifecycle (§2.3)
  internal/config/config.go        # load+validate /etc/nodehive/agent.yaml; no shape block (§2.3)
  internal/enroll/enroll.go        # POST /agent/register; identity.json + agent.token (0600); 401 exit paths (§3.4)
  internal/heartbeat/heartbeat.go  # 15 s reporter, assembles all R-08 fields; receives expected_instances
  internal/poll/poll.go            # GET /agent/commands?wait=30 long-poll loop
  internal/executor/executor.go    # strictly serial dispatch; journal dedupe gate before any side effect
  internal/journal/journal.go      # append-only /var/lib/nodehive/journal/<command_id>.json; 90-day GC (R-35)
  internal/resultq/resultq.go      # POST result, retry until 2xx; survives restart via journal
  internal/virtshim/virtshim.go    # D3 shell-outs: virsh/qemu-img/cloud-localds wrappers, stderr capture
  internal/netshim/netshim.go      # builds + atomically applies `inet nodehive`; base-table audit (R-20)
  internal/reconciler/reconciler.go# SEPARATE safety-critical module: R1 cap, drift, rebuild (audit #3)
  internal/wgwatch/wgwatch.go      # 60 s handshake read; >180 s bounce; exports wg_handshake_age_s
  internal/probe/probe.go          # SSH-2.0 banner probe, domifaddr cross-check (R-23), ssh-keyscan
  internal/imagesync/imagesync.go  # .partial + Range resume + sha256 + atomic rename + chattr +i (R-35)
  internal/preflight/preflight.go  # SEPARATE module (audit #4): runtime gate re-checks → preflight_errors[]
  internal/pipeline/create.go      # CREATE_VM 11-step pipeline (§3.1 step 4)
  internal/pipeline/delete.go      # DELETE_VM tolerant teardown (§3.2 step 3)
  internal/pipeline/reboot.go      # REBOOT_VM reset/start/missing + re-probe, no cleanup (§3.3)
  internal/templates/render.go     # domain.xml + cloud-init render, exactly 3 variables, H8 regex (§2.6)
  internal/templates/domain.xml.tmpl
  internal/templates/user-data.tmpl
  internal/templates/meta-data.tmpl
  installer/install-host.sh        # T33 founder-run installer: hard gates, sha256 verify, WG, base.nft
  installer/base.nft               # verbatim §5.5 nodehive_base ruleset (installer-written file)
  installer/wg0.conf.tmpl          # PersistentKeepalive 25, AllowedIPs 10.77.0.1/32
  installer/agent.yaml.tmpl        # config template incl. founder-entered gpus[] block
  systemd/nodehived.service        # Restart=always, RestartSec=5, root
  image/build-golden.sh            # T34 D2 build: noble → driver held → sshd drop-in → sysprep → publish
  image/sshd-nodehive.conf         # drop-in: no password/root, ClientAliveInterval 60 / CountMax 10 (R-24)
  testrig/rig.go                   # T29a libvirt rig: non-GPU domain fixtures, residue scanner
  testrig/fixtures/gpu.dev0.yaml   # TE-1 scaled shape 2vCPU/3GB/20GB (R-33)
```

## 2. Module specs

**config (§2.3).** `type Config { ControlPlaneURL, EnrollmentToken, WGInterface, StateDir, LogLevel string; Images []ImageSpec{Filename, SHA256, URL}; GPUs []GPUSpec{PCIAddress, AudioPCIAddress, Model string; VRAMMB int} }`. `Load(path string) (Config, error)` — hard-fail on unknown keys or a shape block (shapes arrive only in CREATE_VM, D6). Invariant: agent never writes agent.yaml.

**enroll (§3.4, R-12/R-18).** `Register(ctx, cfg) (Identity, error)`; `Identity{HostID, AgentToken string; HeartbeatIntervalS, PortBlockStart, PortBlockSize int}` persisted to `identity.json` + `agent.token` (0600). Register 401 → log `ENROLLMENT TOKEN REJECTED`, exit. Steady-state 401 anywhere → log `AUTH REVOKED`, halt executor, retry auth every 5 min (§2.3). 409 already_registered → exit with manual re-enroll message.

**heartbeat (§2.1 tables, R-08/R-17).** `type Report{AgentVersion string; RunningVMs []string; WGHandshakeAgeS int; DiskFreeGB, DiskTotalGB float64; PreflightErrors []string; Drift []DriftEntry; ImagesOK []string}`; `DriftEntry{InstanceID, Kind string}` with kinds exactly `vm-shut-off|vm-missing|vm-unreachable|orphan-cleaned|port-conflict|mass-orphan-blocked`. `Send(ctx, Report) ([]ExpectedInstance, error)`; `ExpectedInstance{InstanceID, State string; SSHPort int; GPUPCIAddress string}`. Invariant: response is always the full expectation list — treat `{}` as protocol error, never as "empty fleet" without the JSON key present.

**poll/executor (§2.3, §4.3).** `Next(ctx) ([]Command, error)`; `Command{ID, Type, InstanceID string; Payload json.RawMessage}`. Executor is strictly serial; before any side effect it consults `journal.Lookup(cmd.ID)` — completed → re-report stored result; in-progress CREATE → idempotency rule: SSH probe pass ⇒ journaled `ok`, else full DELETE body + rebuild (never patch a half-built VM).

**journal (§2.3, R-35).** `Open(dir) (*Journal, error)`; `(*Journal) Record(commandID, phase string, payload any) error` — phases `received|started|step:<name>|ok|error`; `received` written (fsync'd) BEFORE the first side-effecting step; full CREATE_VM payload retained; append-only; `Lookup(commandID) (Entry, bool)`; `GC(olderThan 90d)`. File format is published/stable (consumed by the D17 restore runbook). Error handling: journal write failure = command failure (we never act un-journaled).

**resultq (§2.1).** `Post(ctx, commandID string, r Result)` — `Result{Status "ok"|"error"; ErrorMessage string; Detail any}` — retries until 2xx; server replies `{recorded:true}` always; duplicates are server-side no-ops (first-result-wins).

**virtshim (D3, §2.6).** Thin exec wrappers returning trimmed stderr (4 KB tail for error reports): `DefineValidate`, `Start`, `Autostart` (R-34), `Destroy`, `UndefineNVRAM`, `DomState`, `DomIfAddr`, `NetUpdateDHCPHost(add|del, mac, ip)` (`--live --config`), `QemuImgOverlay(backing, dst, sizeGB)`, `BackingChain(path)`, `CloudLocalds(seedISO, userData, metaData)`. Never parses leases (R-22).

**netshim (§5.4, R-20).** `BuildRuleset(expected []ExpectedInstance) (string, error)` — per-VM DNAT `iif wg0 tcp dport <p> dnat to <vm_ip>:22` + forward accept `ct status dnat` at priority filter−1 + MSS clamp; `Apply(ruleset)` via one atomic `nft -f`; `AddInstance/RemoveInstance` implemented as full-table rebuilds (atomicity by construction); `CheckPortConflict(port, ip) error` — existing DNAT for the port at a different IP ⇒ `ErrPortConflict` hard error + `port-conflict` drift; never overwrite, never re-pick. `AuditBase() error` asserts `inet nodehive_base` exists and matches §5.5 (F-HA-2). Invariant: NO on-disk persistence; reconcile is the persistence mechanism.

**reconciler (§3.5 step 4, R-16 R1) — separate module, separate review.** `Pass(ctx, expected []ExpectedInstance, j *Journal) ([]DriftEntry, error)`: (1) resume interrupted commands via journal; (2) orphan domains (`nh-*` not in expectation): clean AT MOST 1 per pass, and ZERO if >1 candidates OR expectation timestamp predates the journal's newest CREATE → emit `mass-orphan-blocked`, ride every heartbeat until founder ack; (3) expected-RUNNING but shut-off → `virsh start` + `vm-shut-off` drift; missing → `vm-missing` drift, never self-recreate; (4) atomic rebuild of `inet nodehive` from expectation; (5) re-assert DHCP reservations; (6) re-probe SSH (failure → `vm-unreachable` drift — see Q5). Runs at start and every 5 min (the audit). Budget: all VMs SSH-reachable ≤ 5 min after power-back.

**wgwatch (§2.3).** `Run(ctx)` 60 s ticker reading `wg show wg0 latest-handshakes`; age > 180 s → single `wg-quick down/up wg0` bounce (debounced — one bounce per stall); `AgeSeconds() int` feeds heartbeat.

**probe (§2.3, R-23).** `WaitSSHReady(ctx, vmIP string, deadline time.Duration) error` — TCP `SSH-2.0` banner at reserved `vm_ip:22`, 5 s interval, 180 s deadline; cross-checks `virsh domifaddr` and hard-fails on mismatch. `Keyscan(vmIP) []string` — SHA256 fingerprints, non-fatal if empty.

**imagesync (§2.3/§2.7, R-35).** `Sync(ctx, specs []ImageSpec) error`: download → `<filename>.partial` (HTTP Range resume) → fsync → sha256 vs config → atomic rename → `chattr +i`; stale `.partial` > 24 h GC'd; `OK() []string` feeds `images_ok[]`. `SafeDelete(filename) error` refuses if any overlay backing chain references it (`qemu-img info --backing-chain`).

**preflight (§2.3, audit #4).** `Check(ctx, cfg) []string` — runtime re-check of installer gates: configured GPUs vfio-bound, IOMMU active, `virt-host-validate`, libvirt default network active with `<port isolated='yes'/>`, `inet nodehive_base` loaded, state_dir writable, image config sane (exact list: Q1). Errors ride every heartbeat; agent registers anyway (§3.4 failure handling) — host never passes the gate while non-empty.

**pipeline/create (§3.1 step 4, T29a/T29b).** `Create(ctx, d Deps, p CreatePayload) (CreateDetail, error)`; `CreatePayload{VMName, ImageVersion, SSHPublicKey, GPUPCIAddress string; SSHPort, VCPUs, RAMMB, DiskGB int}`; `CreateDetail{VMIP, MAC string; HostKeyFingerprints []string}`. Eleven named steps exactly per §3.1.4 (preconditions incl. H8 re-check + `disk_free_gb ≥ disk_gb/4 + 20` + port-in-block; workspace; overlay; seed; nvram; dhcp-reservation MAC `52:54:00:`+UUID tail → `192.168.122.(100+gpu_slot)`; define+autostart+start; atomic DNAT; ssh-ready; keyscan; report). Failure contract (T29b): ANY step failure ⇒ journal step → run the FULL delete body → report `error` + step name + 4 KB stderr tail. No partial VM ever survives. Hostname derivation `nh-<first-8-hex-of-vm_name>` IS the contract (R-09).

**pipeline/delete & reboot (§3.2–§3.3).** `Delete(ctx, d, DeletePayload{VMName string; SSHPort int}) error` — every step tolerates absence, order fixed: dnat-remove → destroy → undefine --nvram → dhcp-unreserve → `rm -rf` workspace → ok; idempotent by construction. `Reboot(ctx, d, RebootPayload{VMName string}) error` — running→`virsh reset`; shut-off→`virsh start`; missing→`error vm-missing`; re-probe 180 s; probe failure = `error ssh-not-ready` with NO cleanup.

**templates (§2.6, T27).** `RenderDomainXML(p DomainParams) ([]byte, error)` — q35/OVMF, per-VM NVRAM, memoryBacking locked, host-passthrough, both GPU functions managed='no' multifunction one slot, rom bar off, video none, nwfilter clean-traffic (R-23), `error_policy='enospc'` (R-24), seed SATA cdrom, serial pty, destroy/restart/destroy. `RenderSeed(instanceID, shortID, sshKey) (userData, metaData []byte, err)` — exactly 3 variables. `ValidateSSHKey(s string) error` — H8 regex, enforced agent-side (API enforces too).

**installer (§2.4, T33).** Bash, founder-run over SSH. Hard gates (exit non-zero): IOMMU groups clean (shared group = disqualify, no ACS override), GPUs vfio-bound, `virt-host-validate`. Verifies CI-published sha256 before install (R-37). Writes wg0.conf + keypair (prints pubkey), `base.nft` enabled at boot via `nftables.service`, libvirt default network with `<port isolated='yes'/>`, agent.yaml from template + founder-entered gpus[]. Idempotent re-run safe.

**image/build-golden.sh (§2.6, T34, D2).** Non-GPU build steps verbatim; output `nodehive-ubuntu2404-nv550-v<N>.qcow2` + `.sha256` sidecar; publish to R2; images row lands TESTING never CURRENT (GPU release gate deferred to T42/B3). Mechanism for the row insert: Q2.

## 3. Interfaces

**Consumed from Backend (wire — contracts/wire-v1.md, S1.0 extract of §2.1; our field tables are the source of truth per R-08, mirrored verbatim):** `POST /agent/register`, `POST /agent/heartbeat` (full `expected_instances` response), `GET /agent/commands?wait=30` (204/200 array), `POST /agent/commands/:id/result`. Auth: `nh_enroll_` then `nh_host_` bearer; token IS the host identity. Command payloads CREATE_VM/DELETE_VM/REBOOT_VM exactly per §2.1 (no `hostname`, R-09).

**Consumed from Infrastructure:** `images.nodehive.io` (R2 public bucket) for golden image download (T23); CI artifact pipeline publishing nodehived binary + sha256 (T24, R-37); gateway WG peer + ranged DNAT at onboarding (T22, founder-run).

**Exposed by us:** journal file format doc (published, stable — R-35; consumed by Infrastructure's D17 restore runbook and QA CP-8; location Q4); heartbeat/command field tables for wire-v1 and mockhived (T14) conformance; `agent.yaml`, `identity.json`, `base.nft` file formats; installer CLI contract for runbooks D13/D20 (T41); golden-image naming + sidecar convention; `gpu.dev0` fixture (R-33) for QA TE-1; drift-kind enum (alerter T12 consumes); `nh-<id>` naming + instance-dir layout (zero-residue checks, AC-11).

**Not consumed:** no DB tables (agent is DB-blind), no dashboard, no docs-site surfaces.

## 4. Test plan

| Test | Type | Proves | Maps to |
|---|---|---|---|
| journal_crash_safety | unit | kill -9 at any write point loses no entry; `received` precedes side effects | T28 exit |
| h8_key_regex | unit | only single-line valid keys pass agent-side | §2.6 H8 / T29 preconditions |
| netshim_ruleset_golden | unit | BuildRuleset output byte-identical to §5.4 shape for fixture expectations | T31a / F-HA-2 |
| port_conflict_guard | unit | existing DNAT at different IP ⇒ hard error, no overwrite, drift emitted | §2.3 / T31a |
| template_render_3vars | unit | rendered XML/seed contain no variables beyond the 3; H8 enforced | T27 exit |
| domain_xml_validate | integration | `virsh define --validate` accepts rendered XML on libvirt box | T27 exit |
| enroll_staging_draining | integration | real register against staging lands host DRAINING; token burned | T28 exit (R-12) |
| create_happy_rig | integration | 11-step CREATE on non-GPU rig domain → SSH banner + fingerprints | T29a exit / AC-3 |
| create_fail_each_step | integration | injected failure at each of 11 steps → zero residue (domain/dir/rule/reservation) | T29b exit / AC-11 |
| delete_absent_ok | integration | DELETE on absent VM → ok (idempotent) | T30 exit |
| create_redelivery_probe | integration | redelivered CREATE on healthy VM → journaled ok, no rebuild | T30 exit |
| reboot_probe_fail_no_cleanup | integration | failed re-probe leaves domain + disk untouched | T30 exit / §3.3 |
| r1_stale_expectation | integration | 2 orphans + stale fixture → ZERO deletions + mass-orphan-blocked drift | T31b exit / CP-8, R-16 R1 |
| base_table_flush_detect | integration | flushed `nodehive_base` detected ≤ 5 min by audit | T31a exit / F-HA-2 |
| wg_stall_single_bounce | integration | handshake stall → exactly one bounce; age exported | T31a exit |
| imagesync_resume_corrupt_refuse | integration | mid-download kill resumes; bad sha rejected pre-rename; referenced-image delete refused | T32 exit |
| installer_gates_tamper | e2e | clean Ubuntu 24.04: gates enforced, tampered binary refused, base.nft survives reboot, H4/H5 pass from scratch guest | T33 exit |
| golden_headless_boot | e2e | image boots headless with cloud-init key injection on any KVM box; sidecar verifies | T34 exit |
| power_loss_recovery | e2e | autostart + reconcile: SSH-reachable ≤ 5 min post power-back | §3.5.4 / CP-1a (with QA) |

## 5. Task board (owner = Host Agent for all)

| Task | Scope + acceptance criteria | Sprint-1 | Deps |
|---|---|---|---|
| T27 | VM templates + gpu.dev0 fixture. AC: `virsh define --validate` passes; no vars beyond 3 | YES | T05 |
| T28 | Skeleton: config/enroll/heartbeat/poll/executor/resultq/journal + systemd. AC: enrolls vs staging → DRAINING; journal matches published format; kill -9 loses nothing | YES (code vs frozen wire spec + mockhived; staging-enroll AC lands when T23 deploys) | T05, T10, T23 |
| T28b (audit #4) | preflight module. AC: each induced gate failure appears in `preflight_errors[]` next heartbeat; register still succeeds | partial (module skeleton) | T28, T33 (gate parity) |
| T29a | CREATE happy path + libvirt test rig. AC: rig CREATE → SSH banner on non-GPU domain | no | T27, T28 |
| T29b | Per-step failure/cleanup contract. AC: failure at every step ⇒ full DELETE body, zero residue, error+step+stderr tail | no | T29a |
| T30 | DELETE/REBOOT pipelines + idempotency. AC: per T30 exit row | no | T29a |
| T31a | netshim + wgwatch + 5-min two-table audit. AC: per T31 exit row (flush detect, single bounce) | no | T29a |
| T31b (audit #3) | R1 reconciler, own module + OWN REVIEW. AC: stale fixture deletes zero + drift rides heartbeats | no | T31a |
| T32 | imagesync. AC: per T32 exit row | no | T28 |
| T33 | Installer. AC: per T33 exit row | no | T28 |
| T34 | Golden image non-GPU. AC: per T34 exit row; row TESTING never CURRENT | no | T23, T27 |

Sprint-1 scope (explicit): S1.0 wire-v1 review (we are heartbeat/command field-table source of truth, R-08); T27 complete; T28 coded against frozen wire spec + mockhived. Nothing else — Sprint-1 demo is zero-hardware by design.

## 6. Parallel-safety

**Zero coordination (start now):** T27 templates; journal module + format doc draft; netshim ruleset builder (pure string assembly, golden tests); all three pipelines against fake virtshim/netshim interfaces; imagesync against a local HTTP server; preflight; installer script body; golden-image script body; testrig.

**Waits on others:** T28 staging-enroll AC → Backend T10 deployed + Infra T23; T32/T34 real downloads/publish → Infra T23 (R2); any real WG test → Infra T22 gateway; mockhived conformance → QA T14 (both build from frozen wire-v1 — divergence is a contracts bug, not a sync meeting); T34 images-row insert → mechanism ruling (Q2); T41 onboarding → external B2.

## 7. Blockers

1. **No libvirt-capable test environment identified.** T27/T29a/T29b exit tests require a real libvirt box ("any libvirt box", non-GPU). Dev machine is Windows; CI runner capability (nested virt?) is Infrastructure-owned (T06/T24). Need a designated rig host or CI runner decision before T29a's exit test can gate anything.
2. **contracts/wire-v1.md does not exist yet** (S1.0 deliverable). T28 coding can start from §2.1 verbatim, but the freeze must land before mockhived conformance is meaningful.
3. External, tracked: B2 (first host) gates T41 only; B3 gates GPU rows only; B4 gates T23/T22 upstream.

## 8. Questions (for CTO ruling)

1. **Preflight check list is not enumerated** in §2.3/§3.4. We plan: vfio bind of configured GPUs, IOMMU active, virt-host-validate, default network active+isolated, base.nft loaded, state_dir writable, image config sanity. Confirm or amend — we will not invent beyond this without a ruling.
2. **Who inserts the `images` row TESTING for T34?** §2.7 says "registry INSERT TESTING" but no admin endpoint exists and /migrations + DB are Backend-owned. Options: documented psql runbook step (founder), or Backend-provided admin endpoint/script. T34's exit test depends on the answer.
3. **CI gating for libvirt-bound tests (T29a/T29b/T30/T31):** merge-gating in CI (needs nested-virt runner, Infrastructure decision) or a scripted on-box suite run before TE-1 (T35)? Affects DoD wording for four tasks.
4. **Where does the published journal format doc live?** We propose `/contracts/journal-v1.md` (frozen with the same same-PR tax, since D17/CP-8 depend on it). Alternative: /ops. Ruling requested — affects the shared-surface rules.
5. **Drift kind `vm-unreachable`** appears in the §2.1 heartbeat enum but no flow text assigns its emitter. We plan: reconciler emits it when an expected-RUNNING VM fails the reconcile SSH re-probe. Confirm.
6. **Task numbering for audit splits beyond T29a/T29b:** we used T31a (netshim+wgwatch), T31b (reconciler), T28b (preflight). Confirm so cross-team references (QA T37 cites the reconciler task) stay stable.
