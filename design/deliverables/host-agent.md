# Host Agent — Design Deliverable (V1)

Role: Host Agent Architect. Status: V1 design, conforms to PROJECT_STATE.md (2026-06-10). Aligned with control-plane.md, networking.md, vm-infra.md, product-manager.md; deltas flagged under Conflicts.

## Charter

Design `nodehived`, the single Go binary on every curated host: enrollment, outbound-only
heartbeat + long-poll protocol, idempotent CREATE/DELETE/REBOOT pipelines (virsh shell-outs,
qcow2 overlays, NoCloud seeds, whole-GPU VFIO domains), the `inet nodehive` nftables table,
the WireGuard watchdog, and reconcile-on-start. Outputs: this spec — module map, enrollment
flow, wire protocol field tables, pipeline runbooks, failure matrix, config spec. No code.

---

## Module breakdown

One binary, one systemd unit (`Restart=always`, `RestartSec=5`), runs as root (virsh, nft, wg).

| Module | One-line responsibility |
|---|---|
| `supervisor` | Startup order: load config → preflight → imagesync → enroll-if-needed → reconcile → start heartbeater/poller/watchdog; owns the single serial executor. |
| `preflight` | Verifies KVM + virsh answer, every configured GPU pair bound to vfio-pci, golden images present + sha256 ok, wg0 up, nft usable, disk headroom; failures shipped in every heartbeat. |
| `imagesync` | At startup: for each image in config, download via HTTPS if absent, verify sha256, `chattr +i`; refuses to delete any image still referenced by an overlay (`qemu-img info --backing-chain`). |
| `enroller` | One-time: exchanges enrollment token + host facts for `host_id` + permanent agent token; persists identity atomically (temp file + rename). |
| `heartbeater` | POSTs heartbeat at the server-assigned interval (15 s per register response); reports `running_vms` + health fields; consumes `expected_instances` from the response for the reconciler. |
| `poller` | Long-polls `GET /agent/commands?wait=30`; queues delivered commands for the executor in order. |
| `executor` | Runs pipelines strictly one at a time; owns cleanup-on-failure; consults journal before executing (dedupe). |
| `journal` | Append-only `/var/lib/nodehive/journal/<command_id>.json`: received → started → result; crash-recovery and idempotency source of truth. |
| `virtshim` | Shell-outs to `virsh`/`qemu-img`/`cloud-localds` capturing exit code + 4 KB stderr tail (D3); renders domain.xml and seed files from vm-infra's templates. |
| `netshim` | Sole owner of nft table `inet nodehive` (per-VM DNAT prerouting + forward chain at priority filter−1, MSS clamp); every mutation = atomic `nft -f` replace; persists `/etc/nodehive/rules.nft`. |
| `wgwatch` | Every 60 s reads `wg show wg0 latest-handshakes`; handshake age > 180 s → bounce `wg-quick down/up wg0`; exports `wg_handshake_age_s` to heartbeat. |
| `probe` | TCP-connects `<vm_ip>:22`, reads banner; ready = starts with `SSH-2.0` (locked rule: never "domain started"); also runs `ssh-keyscan` for fingerprints. |
| `reconciler` | At start, after connectivity gaps > 10 min, and every 5 min (nft audit): diffs libvirt/nft/disk reality vs expectation; cleans orphans, repairs plumbing, reports drift. |
| `resultq` | Durable outbox: result POSTs retried with backoff until 2xx; survives restarts via journal. |

Naming contract (load-bearing for reconcile): domain + libvirt UUID = `nh-<instance_id>` / `<instance_id>`; instance dir `/var/lib/nodehive/instances/<instance_id>/{disk.qcow2, seed.iso, nvram.fd, domain.xml}`; MAC `52:54:00:` + last 3 UUID bytes; VM IP `192.168.122.(100+gpu_slot)` (gpu_slot = 0-based PCI-ordered index) via libvirt DHCP static reservation.

## Enrollment flow

Precondition: founder ran `POST /v1/admin/hosts` (gets one-time enrollment token), assigned host_index/WG IP, and runs the installer over SSH. Installer: hard-gates (IOMMU groups clean, GPUs on vfio-pci, virt-host-validate passes), installs binary + libvirt stack, generates WG keypair, writes `/etc/wireguard/wg0.conf` and `/etc/nodehive/agent.yaml`, prints the WG pubkey for the founder's gateway-peer step, enables the unit.

1. Agent starts; no `/var/lib/nodehive/identity.json` → enrollment mode.
2. Runs preflight + imagesync; collects facts: `wg_pubkey`, `agent_version`, `gpus[]` from config (`pci_address`, `model`, `vram_mb` — founder-entered at the curation call; the host cannot query a vfio-bound GPU).
3. `POST /agent/register` with `{enrollment_token, wg_pubkey, agent_version, gpus[]}`.
4. Response: `{host_id, agent_token, heartbeat_interval_s, port_block_start, port_block_size}`.
5. Writes `agent.token` (0600) + `identity.json` via temp-file + atomic rename, then enters normal operation (reconcile → heartbeat → poll). Host flips ONLINE server-side on register.

| Failure | Handling |
|---|---|
| Network error / 5xx on register | Retry, exponential backoff 1 s → 60 s cap, forever. |
| 401 `bad_enrollment_token` | Log `ENROLLMENT TOKEN REJECTED`, exit(1); systemd `RestartSec=300` prevents log spam; founder issues a new token. |
| 409 `already_registered` (crash after response, before identity write; or lost identity.json) | Log `IDENTITY LOST — RE-ENROLL REQUIRED`, exit(1); founder regenerates token (control plane's documented rotation path). Rare, manual, acceptable at curated scale. |
| Preflight failures (GPU not vfio-bound, image checksum bad…) | Register anyway; failures ride in every heartbeat; control plane never schedules onto an unhealthy host. |

## Protocol spec

Transport: HTTPS to `control_plane_url` over the public internet (NOT through WireGuard — control path survives tunnel death). Auth: `Authorization: Bearer <agent_token>` (D7). Outbound-only; the host accepts no inbound connections, ever.

### Heartbeat — `POST /agent/heartbeat`, every `heartbeat_interval_s` (15 s)

Request (control-plane base fields plus additive fields — see Conflicts):

| Field | Type | Notes |
|---|---|---|
| agent_version | string | semver |
| running_vms[] | string | all `nh-*` domain names with libvirt state `running` (control-plane reconcile report) |
| wg_handshake_age_s | int | from wgwatch; networking's tunnel-health channel |
| disk_free_gb | number | on the instances volume |
| preflight_errors[] | string | empty when healthy |
| drift[] | object | `{instance_id, kind}`: `vm-shut-off`, `vm-missing`, `orphan-cleaned`, `port-conflict` |

Response (200):

| Field | Type | Notes |
|---|---|---|
| expected_instances[] | array | `{instance_id, state, ssh_port, gpu_pci_address}` for every non-DESTROYED/non-FAILED instance placed on this host. Feeds the reconciler. **Delta vs control-plane spec (`{}`)** — flagged. |

### Long-poll — `GET /agent/commands?wait=30`

204 = nothing, reconnect immediately. 200 = JSON array `[{id, type, instance_id, payload}]`; fetch marks each ACKED server-side and increments `attempts`. Agent executes in array order, strictly serially. Sweeper redelivers ACKED-without-result after 10 min (attempts < max_attempts: CREATE_VM=2, DELETE_VM=5, REBOOT_VM=3).

Types: `CREATE_VM` | `DELETE_VM` | `REBOOT_VM` (REBOOT_VM per PM ruling on D5 — needs control-plane CHECK-constraint addition, flagged).

CREATE_VM payload (control-plane contract, verbatim):

| Field | Type | Notes |
|---|---|---|
| vm_name | string | = instance UUID; host-side idempotency key |
| image_version | string | golden image filename; must exist locally (imagesync) |
| ssh_public_key | string | agent validates: single line, `ssh-ed25519`/`ssh-rsa`/`ecdsa-*` prefix (injection guard) |
| gpu_pci_address | string | e.g. `0000:0b:00.0`; agent maps to audio function + gpu_slot from config |
| ssh_port | int | public port in this host's block; target of the per-VM DNAT rule |
| vcpus / ram_mb / disk_gb | int | shape comes from the control plane, not host config (D6) |

DELETE_VM payload: `{vm_name, ssh_port}`. REBOOT_VM payload: `{vm_name}`.

The agent derives `mac` and `vm_ip` deterministically from vm_name + gpu_slot — they are never in payloads.

### Result — `POST /agent/commands/:id/result`

| Field | Type | Notes |
|---|---|---|
| status | string | `ok` \| `error` |
| error_message | string\|null | step name + 4 KB stderr tail, e.g. `ssh-ready: deadline 180s exceeded; qemu log: …` |
| detail | object | CREATE ok: `{vm_ip, mac, host_key_fingerprints[]}` (fingerprints shown in dashboard per networking). Else `{}`. May carry `{error_step}` on error. |

Response: 200 `{recorded:true}` always, including duplicates (idempotent results, locked shape).

### Idempotency rules

1. `command_id` is the end-to-end dedupe key: journal records every id seen; control plane applies first result only, 200-no-ops repeats.
2. Redelivered/duplicate CREATE_VM: if the journal shows a prior attempt and domain `nh-<vm_name>` passes the SSH probe → report `ok` with journaled detail (no rebuild). Otherwise run the DELETE body and rebuild from scratch. Never patch a half-built VM.
3. DELETE_VM is idempotent by construction: every step is remove-if-present; deleting the already-deleted is `ok`.
4. REBOOT_VM is naturally idempotent: `virsh reset` of a running domain twice is safe.
5. Results retried until 2xx; the executor never starts the next command before the current result is journaled (resultq may still be uploading).
6. Exactly one pipeline runs at a time per host (serial executor); `vm_name = instance_id` makes all host artifacts collision-free.

## CREATE pipeline

Workspace `D=/var/lib/nodehive/instances/<vm_name>`. On ANY step failure: journal the step, run the **full DELETE body**, report `error` with step + stderr tail. No partial VM ever survives.

1. **preconditions** — `gpu_pci_address` is in config, vfio-bound (`/sys/bus/pci/devices/<addr>/driver`), and not held by another local instance; `image_version` exists + sha256 matches; `disk_free_gb ≥ disk_gb/4 + 20` (overlays are thin); `ssh_port` inside `[port_block_start, +size)`; ssh key validates; domain absent (else idempotency rule 2). *Post:* all pass. *Fail:* `error` (`gpu-not-vfio`, `image-checksum`, `insufficient-disk`, `bad-port`, `bad-ssh-key`); nothing to clean.
2. **workspace** — `mkdir -p $D`. *Post:* dir exists.
3. **overlay** — `qemu-img create -f qcow2 -b <image_dir>/<image_version> -F qcow2 $D/disk.qcow2 <disk_gb>G` (D4; golden never written, D2). *Post:* `qemu-img info` shows correct backing file.
4. **seed** — render user-data/meta-data from vm-infra templates (exactly three variables: instance_id, short_id, ssh_public_key); `cloud-localds $D/seed.iso user-data meta-data` (NoCloud, label `cidata`). *Post:* seed.iso nonzero.
5. **nvram** — copy `OVMF_VARS_4M.fd` → `$D/nvram.fd` (UEFI guest per vm-infra). *Post:* file exists.
6. **dhcp-reservation** — compute MAC + vm_ip; `virsh net-update default delete ip-dhcp-host` (ignore absent) then `add-last ip-dhcp-host "<host mac='…' ip='…'/>" --live --config`. *Post:* reservation in `virsh net-dumpxml default`. Deterministic IP — no lease sniffing, ever.
7. **define+start** — render `$D/domain.xml` from vm-infra's template (q35, OVMF, host-passthrough, both hostdev functions `managed='no'`, rom bar off, video none, memlock); `virsh define $D/domain.xml`; `virsh autostart nh-<id>`; `virsh start nh-<id>`. *Post:* `virsh domstate` = running. *Fail:* attach last 50 lines of `/var/log/libvirt/qemu/nh-<id>.log`.
8. **dnat** — netshim adds to `inet nodehive`: prerouting `iif wg0 tcp dport <ssh_port> dnat to <vm_ip>:22` + forward accept (`ct status dnat`, priority filter−1 so libvirt's reject rules never win) inside one nft transaction (delete-if-exists then add); persist rules.nft. **PORT_CONFLICT guard:** an existing rule for `ssh_port` pointing at a different IP → hard `error` (`port-conflict`), never overwrite. *Post:* rule visible in `nft list table inet nodehive`.
9. **ssh-ready** — probe `<vm_ip>:22` every 5 s for the `SSH-2.0` banner; deadline 180 s from `virsh start` (covers boot + cloud-init key injection). *Post:* banner read. *Fail:* `ssh-not-ready` + qemu log tail.
10. **keyscan** — `ssh-keyscan <vm_ip>`, compute SHA256 fingerprints. *Post:* ≥1 fingerprint. *Fail:* non-fatal — report `ok` with empty list (readiness is the banner; fingerprints are a UX bonus).
11. **report** — journal `ok` + `{vm_ip, mac, host_key_fingerprints}`; resultq posts; control plane flips instance RUNNING. Upload failure: retry forever; command is complete locally.

## DELETE pipeline

Every step tolerates absence; "not found" is success. Order chosen so a crash anywhere leaves a state that re-running fixes, and the public port is dead before the VM is.

1. **dnat-remove** — netshim rewrites `inet nodehive` without this instance's rules (atomic `nft -f`); persist rules.nft. *Post:* zero rules referencing the port/IP.
2. **destroy** — `virsh destroy nh-<id>`; ignore "not running"/"not found".
3. **undefine** — `virsh undefine nh-<id> --nvram`; ignore "not found".
4. **dhcp-unreserve** — `virsh net-update default delete ip-dhcp-host … --live --config`; ignore absent.
5. **scrub** — `rm -rf $D`. Plain rm, no secure wipe (matches disclosed honesty posture).
6. **report** — `ok`. `error` only on a non-absence failure (e.g. EBUSY); sweeper redelivers (max_attempts=5); terminal failure → control plane marks GPU FAULTY, founder intervenes.

## REBOOT pipeline (PM ruling: hard reboot ships)

1. **state check** — domain running → `virsh reset nh-<id>` (power-pull semantics); shut off → `virsh start` (also covers customer in-guest poweroff); missing → `error` (`vm-missing`).
2. **ssh-ready** — re-probe banner, 180 s deadline. *Fail:* `error` (`ssh-not-ready`) — **no cleanup**; the VM and customer disk are left alone, founder investigates.
3. **report** — `ok`, `detail:{}`. No instance state change (RUNNING → RUNNING).

## Reconcile-on-start

Runs before the poller starts; re-runs after any control-plane gap > 10 min; the nft-audit subset (step 6) also runs every 5 min.

1. **Local set**: `nh-*` from `virsh list --all --uuid --name`, instance dirs, `inet nodehive` rules, DHCP reservations.
2. **Expected set**: one heartbeat; read `expected_instances`. If the control plane is unreachable, fall back to journal-derived expectation (created minus deleted) and re-run reconcile when connectivity returns.
3. **Interrupted commands** (journal `started`, no `result`): CREATE_VM → if SSH probe passes report `ok` with journaled detail, else run DELETE body + report `error` (`agent-restart`). DELETE_VM → re-run (idempotent), report `ok`. REBOOT_VM → re-probe; `ok` if banner answers else `error`.
4. **Orphans** (local instance not expected, or expected DELETING/DESTROYED/FAILED): run DELETE body; emit `orphan-cleaned` drift.
5. **Missing** (expected RUNNING, no domain): emit `vm-missing` drift. The agent never self-recreates — desired state belongs to the control plane.
6. **Repair plumbing** for every expected instance that exists: atomically rebuild the entire `inet nodehive` table from the expected set (one `nft -f` flush+load — heals flushes and stale rules); re-assert DHCP reservations; `virsh start` shut-off domains only when the host just rebooted (uptime < agent start; autostart should have done it); re-probe SSH; failures → `vm-unreachable` drift.
7. Start poller. Drift rides every heartbeat until the control plane resolves it (events/alerts, or corrective commands).

## Failure handling matrix

| Failure | Detection | Response |
|---|---|---|
| Control plane unreachable | HTTP error/timeout | Backoff 1 s→60 s; VMs keep running; results queue; reconcile after gap >10 min |
| Agent token rejected (401) | any authed call | Log `AUTH REVOKED`, stop executing, retry every 5 min; founder re-enrolls |
| Pipeline step nonzero exit | shell-out exit code | Cleanup (DELETE body), `error` + step + stderr tail |
| SSH banner never answers | 180 s probe deadline | CREATE: cleanup + `error`; REBOOT: `error`, no cleanup |
| VM got non-reserved IP | probe targets reserved IP only; banner deadline trips | Cleanup + `error`; deterministic MAC→IP reservation prevents in practice |
| Agent crash mid-command | journal `started` w/o result at boot | Reconcile step 3 |
| Host reboot | uptime < agent start; libvirt autostart ran | Reconcile step 6: rebuild nft table, re-probe |
| Duplicate command delivery | command_id in journal | Idempotency rules 2–4; never double-execute |
| nft table flushed / mutated externally | 5-min audit diff | Atomic rebuild from expected set |
| Existing DNAT rule, wrong target | CREATE step 8 / audit | `port-conflict` hard error + drift; never overwrite, human investigates |
| GPU grabbed by wrong driver at boot | preflight reads sysfs driver link | `preflight_errors` in heartbeat; CREATE fails fast `gpu-not-vfio` |
| Golden image missing/corrupt | imagesync + CREATE step 1 | Re-download + verify; persistent failure → heartbeat error, host effectively drained |
| Disk exhausted | step-1 headroom + heartbeat `disk_free_gb` | `insufficient-disk` error; control plane stops placing |
| Customer powers VM off in-guest | heartbeat omits it from `running_vms`; drift `vm-shut-off` | No auto-restart; customer's Force-reboot button → REBOOT_VM starts it |
| WG tunnel down | wgwatch handshake age > 180 s | Bounce wg0; `wg_handshake_age_s` in heartbeat; control path unaffected (public HTTPS) |
| Host public IP change | handshake-age sawtooth | WG roaming + 25 s keepalive self-heals; watchdog catches stuck cases |

## Config file spec

`/etc/nodehive/agent.yaml` — written by the installer, edited by founder only; never written by the agent.

```yaml
control_plane_url: "https://api.nodehive.io"
enrollment_token: "nh_enroll_xxxxxxxx"   # one-time; ignored once identity.json exists

wg_interface: "wg0"          # customer SSH arrives here; nft DNAT + watchdog attach to it

state_dir: "/var/lib/nodehive"   # instances/, images/, journal/, identity.json, agent.token

# Golden images this host must carry (vm-infra publishes filename+sha256+origin URL).
images:
  - filename: "nodehive-ubuntu2404-nv550-v1.qcow2"
    sha256:   "ab12…"
    url:      "https://images.nodehive.io/nodehive-ubuntu2404-nv550-v1.qcow2"

# Rentable GPUs; both PCI functions (D1: vfio-bound at boot). Host's own iGPU is not listed.
# model/vram_mb founder-entered at curation (host cannot query a vfio-bound GPU).
gpus:
  - pci_address: "0000:0b:00.0"
    audio_pci_address: "0000:0b:00.1"
    model: "RTX 4090"
    vram_mb: 24576

log_level: "info"   # info | debug
```

No shape block: vcpus/ram/disk arrive in every CREATE_VM payload (control plane owns shapes, D6). Agent-written state (never hand-edited): `identity.json` `{host_id, port_block_start, port_block_size, heartbeat_interval_s}`; `agent.token` (0600); `journal/<command_id>.json`; `/etc/nodehive/rules.nft`.

## DEFERRED

- **Stop/start commands** — PM ruling: only hard REBOOT ships; stop/start has no economics under one-VM-per-GPU.
- **Agent self-update** — founder updates over SSH; auto-update is supply-chain risk with no V1 payoff.
- **Parallel command execution** — serial is trivially safe at 1–2 GPUs/host.
- **mTLS / per-host certs** — D7 locks static bearers; seam = token file indirection.
- **Secure disk scrubbing on DELETE** — host can read disks anyway (disclosed); `rm` suffices.
- **Metrics/observability stack** — heartbeat fields are V1 telemetry; Prometheus later.
- **GPU health probing (nvidia-smi/DCGM)** — host cannot see a vfio-bound GPU; in-guest checks post-V1.
- **Auto-restart of customer-powered-off VMs** — Force-reboot button covers it on customer demand.
- **Image garbage collection** — single-digit image count; founder deletes manually once unreferenced.
- **Continuous external path probe (gw:port end-to-end)** — onboarding smoke test + layered detection covers V1 (matches networking's deferral).

## Dependencies

- **Control Plane Architect**: (1) add `expected_instances[]` to heartbeat response (currently `{}`); (2) accept additive heartbeat request fields (`wg_handshake_age_s`, `disk_free_gb`, `preflight_errors`, `drift`); (3) add `REBOOT_VM` to the commands CHECK constraint, max_attempts=3, plus `POST /v1/instances/:id/reboot`; (4) confirm 10-min ACKED sweeper + first-result-wins as specced; (5) surface `host_key_fingerprints` from CREATE result detail on `GET /v1/instances/:id`.
- **Networking Architect**: gateway peer + DNAT-block onboarding runbook (consumes the pubkey my installer prints); confirmation of the `inet nodehive` table contract as implemented here (priority filter−1, PORT_CONFLICT, atomic replace, 5-min audit).
- **VM Infra Architect**: domain.xml + user-data/meta-data templates (I render, never author); golden image origin URL + `{filename, sha256}` publication; confirmation that define-from-XML (not virt-install) is the rendering path.
- **PM**: ratified REBOOT ruling consumed here; decide customer-poweroff policy beyond the Force-reboot button (current: drift report only); installer hard-gate list matches host-onboarding step 6.
- **Founder/Ops**: run installer + gateway onboarding per host; token reissue runbook (lost identity, leaked token).

## Conflicts

- **None with PROJECT_STATE.md.** Clarifications: (a) D3 names virt-install, but vm-infra's domain contract (kvm-hidden, vendor_id, rom bar off, video none) requires define-from-XML; still pure virsh shell-outs, within D3's intent. (b) Locked shape says virbr0 "DHCP" — implemented as static reservations inside libvirt's own dnsmasq (deterministic MAC→IP), which I read as compliant.
- **Inter-deliverable deltas for PM arbitration** (this spec decides; control plane must concur): (1) heartbeat **response** carries `expected_instances` — control-plane.md returns `{}`, but its own reconcile note ("agent's reconcile does the fixing") and networking's "re-derive nft table from control-plane expectation" both require the agent to know expected state; carrying it in the heartbeat response adds zero endpoints. (2) heartbeat **request** needs the additive fields above — networking explicitly requires `wg_handshake_age_s`. (3) `REBOOT_VM` is absent from control-plane.md's commands CHECK constraint while product-manager.md ships Force-reboot; control plane needs the one-line addition.
