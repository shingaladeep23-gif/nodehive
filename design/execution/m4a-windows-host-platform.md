# M4A — Windows Host Platform (production roadmap)

Date 2026-06-17. Owner: CTO. Status: roadmap (no code yet). Runs in PARALLEL with founder-ops launch
prep; does not block the Linux launch path.

**Frozen-decision note:** this milestone reverses the earlier "Windows native host support is
permanently rejected; V1 = Linux-host only" ruling (founder-authorized reversal, 2026-06-17). The
Linux host architecture is unchanged; M4A is an ADDITIVE second host backend that is
**wire-indistinguishable** from a Linux host to the control plane.

---

## 0. The decision that gates everything: "no BIOS" vs whole-GPU

The product is *a customer SSHing into a whole, dedicated GPU in a guest VM*. On Windows that is
**Hyper-V DDA (Discrete Device Assignment)** — the analogue of Linux VFIO. DDA requires **IOMMU
(VT-d / AMD-Vi) enabled in firmware**, which is **off by default on virtually all consumer/OEM
machines** and can only be turned on with a UEFI toggle. It also requires **Windows Pro+/Server**
(Home has no Hyper-V), a **DDA-supported GPU** (NVIDIA GeForce DDA is *unsupported*; pro/datacenter
cards are the supported class), and a **second GPU or headless host** (the passed GPU is removed
from the host).

**Therefore: "a normal Windows user contributes GPU compute with no BIOS changes" is not
achievable for the real product.** Out-of-the-box-qualified consumer machines are **low single-digit
percent**. This mirrors the Linux side (B3: consumer GPU passthrough is finicky even on Linux);
Hyper-V DDA is *stricter* than KVM/VFIO, not looser.

### Scope decision (founder to confirm)
- **Option A — keep "no BIOS" literally:** Windows hosts can only offer GPU-P (shared, paravirtual)
  or non-GPU. GPU-P is **NOT the product** (shared ≠ whole, immature for Linux guests). → effectively
  no real GPU product on Windows. **Not recommended.**
- **Option B (RECOMMENDED) — relax to "no Linux, no USB, no terminal; at most ONE guided firmware
  toggle":** the desktop app *detects* virtualization/IOMMU state and, when off, *guides* the user
  through the single UEFI change (it cannot toggle firmware programmatically). Windows hosts then
  serve the **real whole-GPU product** on a *qualified* profile (Pro+, IOMMU on, DDA-capable GPU,
  host keeps a GPU). This is the Windows analogue of the curated Linux TE-2 host, not "every PC."

The rest of this roadmap assumes **Option B**: build the full Windows host platform, gate hosts by a
software readiness check, and serve the real product on qualified hosts while clearly explaining to
the rest exactly why they don't qualify (and the one toggle that would fix the fixable ones).

---

## 1. Architecture

A Windows host = **`nodehived.exe` Windows Service (LocalSystem)** reusing ~two-thirds of the Go
agent verbatim, with Windows backends behind the **interfaces that already exist** in the codebase.
A separate **Electron desktop app** (user session) installs/configures/monitors the service and does
auth + self-serve onboarding. New, account-scoped control-plane endpoints enable self-serve; the
`/agent/*` wire contract is **unchanged**.

### 1a. Windows service components (each implements an existing seam)
| Component | Implements | Mechanism |
|---|---|---|
| **service shell** | (Linux `main` + systemd) | `golang.org/x/sys/windows/svc`; SCM auto-restart recovery; depends on `vmms` + WireGuard tunnel service; cancels root ctx on Stop |
| **hvshim** | `pipeline.Virt`, `reconciler.Virt` | Hyper-V via HCS / WMI `root\virtualization\v2`; Gen2 VM, differencing VHDX, cloudbase-init/unattend for guest seed, **DDA** for GPU. MUST honor `ErrDomainMissing` + the literal `"running"`/`"shut off"` state strings the reconciler matches |
| **winnet** | `pipeline.Net`, `reconciler.NetManager`, `AuditBase` | Internal vSwitch + `New-NetNat`, static guest IPs `192.168.122.(100+slot)` (preserves `config.VMIPForGPU` bit-for-bit); DNAT via `netsh portproxy` (WFP later); `ErrPortConflict` guard; reconcile = source of truth |
| **wgwin** | `wgwatch` seam (`AgeSeconds`) | WireGuardNT via `wireguard.exe /installtunnelservice` (its own dependent service); handshake age from `winipcfg` `LastHandshake`; bounce-on-stall re-installs the tunnel service |
| **winmetrics** | `heartbeat.Sources` | PDH (CPU/RAM), `GetDiskFreeSpaceExW` (`disk_windows.go`), NVML/`nvidia-smi -x`/DXGI/Level Zero (GPU) |
| **winstore** | new `enroll.Store` seam | DPAPI machine-scope token blob under ACL'd `%ProgramData%\NodeHive`; identity.json plaintext; same crash-safe commit ordering |
| **winpreflight** | `preflight.Checker` shape | the readiness gate (§GPU): Hyper-V edition, virtualization+IOMMU active (via `Get-VMHostAssignableDevice`), DDA-eligible GPU, host-keeps-a-GPU, NAT conflict, Defender exclusion, disk headroom → `preflight_errors[]` |
| **winlog** | (journald analogue) | Windows Event Log source + rotating file under ProgramData |
| **winupdate** | (control-plane version pin) | signed manifest poll over outbound HTTPS; sha256 **+ Authenticode** verify; helper-based shadow-swap of the running service with rollback |

**Data path (mirrors Linux exactly):** customer SSH → gateway VPS public port → gateway nft DNAT to
the host's WG IP:`ssh_port` → WireGuardNT adapter on the Windows host → `winnet` DNAT
(`WG-IP:ssh_port → 192.168.122.(100+slot):22`) → guest. **The gateway is unchanged**; a Windows host
is just another WG peer.

### 1b. Desktop app (Electron — recommended over Tauri)
Electron wins on the load-bearing requirements here: mature Windows **auto-update** (electron-updater,
EV/Authenticode, staged rollout) and **elevation/service/feature management**. Offset its larger
attack surface: `contextIsolation:true`, `nodeIntegration:false`, `sandbox:true`, strict CSP,
packaged-only content, tiny typed preload; renderer holds no secrets and makes no network calls.
- **Installer:** one signed per-machine NSIS exe → app + `nodehived` service + bundled official
  WireGuard; detects virtualization/Hyper-V/SKU; enables Hyper-V / VM Platform via DISM (resumable
  reboot); idempotent install state machine; reverse-order rollback; does **not** auto-disable OS
  features on rollback.
- **Auth:** device-authorization flow (RFC-8628-style) → per-device `nh_live_` token minted under a
  browser-approved session (password never enters the app); token DPAPI-encrypted per-user in
  `%AppData%`. Uses the existing bearer resolution unchanged.
- **Enroll handoff:** app calls the new `POST /v1/hosts` (user bearer) → `{host_id, enrollment_token}`;
  hands the `nh_enroll_` token to the service over an **SDDL-restricted named pipe**; the service
  registers and holds `nh_host_` in DPAPI machine scope. User token ≠ host token (trust split kept).
- **Updater:** electron-updater for the app; the service self-updates on the control-plane schedule;
  a machine-wide mutex serializes app-update vs service-swap.

### 1c. Control-plane changes (the backend gap — agent contract unchanged)
Host enrollment today is **admin-only** (`POST /v1/admin/hosts`, `requireAdmin`). Self-serve needs:
- **`hosts.account_id` owner column** (hosts are currently unowned/admin-created) — the core enabler.
- **`POST /v1/hosts`** (requireCustomer + email-verified + rate-limited): descriptive body only
  (`name`, advertised GPU); **server-side curation** allocates `port_block_start` (reuse the
  scheduler port-cursor), picks `instance_type` from a self-serve allowlist, sets a provisional
  `disk_budget_gb` (first heartbeat auto-corrects, R-15). Emits `host.enrolling` with `actor=customer`.
- **`GET /v1/hosts`, `GET /v1/hosts/:id`, `DELETE`/retire** — account-scoped projections of the
  existing admin fleet view + retire guards.
- **`POST /v1/auth/device/start` + `/device/token`** + a browser `/activate` approval page.
- **Policy:** per-account host quota, enroll-token mint rate-limit, and a **curation/approval gate**
  (new self-serve hosts land `PENDING_REVIEW` or capped) so the fleet can't be flooded.
Unchanged: `/agent/*`, `nh_host_` identity, token hashing/minting, the reconcile-expectation contract.

---

## 2. Reuse opportunities from existing code

The agent was factored along exactly this OS seam (the `run.Runner` shell-out boundary + the
consumer-defined `Virt`/`Net`/`Probe` interfaces). Estimate: **~2/3 of the agent ports as-is or with
trivial edits; ~1/3 is four bounded Windows backends behind interfaces that already exist.**

- **Reuse verbatim (~55-60%):** `wire` (the whole control-plane contract), `config` (only default
  path strings differ), `enroll` (+ a tiny `Store` seam), `heartbeat`, `journal`, `executor`,
  `reconciler` (R1 mass-orphan logic + drift), `templates/render.go` (H8 regex, MAC/hostname/PCI),
  `harness`, and the pure portions of `pipeline`, `probe` (TCP banner), `imagesync` (download/sha/
  atomic-rename).
- **Small edits (~10-15%):** `pipeline` (drop the 0711 trick), `disk` (add `disk_windows.go`),
  `probe.Keyscan` (use `golang.org/x/crypto/ssh` or Windows OpenSSH), `imagesync` injection funcs
  (chattr→read-only attr; qemu-img→differencing VHDX), `main.go` orchestration body.
- **Rewrite as Windows backends (~25-30%):** `virtshim`→hvshim, `netshim`→winnet, `wgwatch`→wgwin,
  `preflight`→winpreflight, `main.go` wiring + the Windows Service shell, `installer`.

**Only touch to currently-reused code:** add an `enroll.Store` interface so the Linux impl stays
`0600` files and Windows uses DPAPI. Everything else is additive (`*_windows.go` siblings + new
packages). The control plane, wire contract, and journal need **zero** changes.

Contract constraints a Windows backend MUST honor: `virtshim.ErrDomainMissing` + `netshim.ErrPortConflict`
sentinels; `DomState` literal `"running"`/`"shut off"`; reserved IP `192.168.122.(100+slot)`.

---

## 3. Milestones

Ordered by **risk-first** (de-risk feasibility before building UI/installer — same discipline as B3).

- **M4A-0 — Feasibility spikes (manual, no product code).** Prove on a real qualified Windows host:
  (1) **Hyper-V DDA whole-GPU passthrough** → customer SSHes into a whole-GPU Ubuntu guest (the
  "Windows B3" — the make-or-break); (2) WireGuardNT-as-service handshake + DNAT data path
  end-to-end; (3) Hyper-V VM create→SSH-banner driven from a **Session-0 LocalSystem service**.
  **Gate:** if DDA whole-GPU fails on the target GPU class, revisit §0 scope.
  **Spike matrix updated 2026-07-11 (ceilings-to-yes.md):** (1a) DDA + guest-side `RmGpuVmMode`
  registry key on GeForce (community-proven unlock; official DDA is Windows *Server* — client
  SKUs are unofficial-but-working); (1b) **GPU-P single 100% partition → Ubuntu guest** (RTX
  40-series partitions on Win11 24H2; Ubuntu officially supported on WS2025 GPU-P; dxgkrnl DKMS
  on client — CUDA-reliable, which is the product) as the laptop-friendly cell: no dismount, no
  second-GPU requirement. Also note driver 465+ removed NVIDIA's anti-VM block entirely on
  KVM — a Windows-Home gaming rig is a first-class *Linux host* lead, not a dead end.
- **M4A-1 — Windows agent core (no VM yet). DONE 2026-07-10 — live-proven on real hardware.**
  Windows Service shell (`x/sys/windows/svc` + SCM auto-restart + `service install|remove|start|stop`
  verbs) + reused Go core + winstore (DPAPI machine-scope token, crash-safe token-then-identity
  commit order via the new `enroll.Store` seam) + `disk_windows` (GetDiskFreeSpaceEx) + winlog
  (rotating file under ProgramData + event-log source) + **winpreflight** (gpudetect verdict →
  `preflight_errors[]`, plus the standing `virt_backend_missing` blocker that keeps M4A-1 nodes
  un-gateable). GPU inventory auto-populates from gpudetect when the config has no `gpus:` block.
  Acceptance run: a real Windows-Home laptop enrolled against a local control plane — DRAINING,
  15 s heartbeats, GTX 1050 registered, real disk metrics, `wg_handshake_age_s=1<<20` (honestly
  unreachable until wgwin), three truthful preflight blockers, DPAPI blob opaque on disk and
  resumed across an agent restart. Notes vs the original sketch: winmetrics PDH CPU/RAM dropped
  (the heartbeat contract has no such fields); Track S #5 attestation is OMITTED on Windows
  (legal optional field — the report is nft-specific and a false one would quarantine the host).
  **M4A-2 handoffs:** real `wg_pubkey` at (re-)register once wgwin exists; Windows attestation
  vocabulary with winnet; handshake age from winipcfg; VHDX imagesync injection funcs.
- **M4A-2 — VM lifecycle (hvshim + winnet + wgwin).** CREATE/DELETE/REBOOT → Hyper-V Gen2 VM + NAT
  + DNAT + WireGuard → real customer SSH. Non-GPU guest first, then DDA GPU. Windows analogue of
  TE-1 / TE-1b.
- **M4A-3 — Self-serve onboarding (control plane). DONE 2026-07-10** (= HOST-1 for Linux
  self-serve). `hosts.account_id` (NULL = curated, byte-identical) + `accounts.host_quota`
  (default 2) + `device_authorizations` (0009). `POST /v1/hosts` with server-side curation:
  port block allocated server-side (next free 1000-block, unique-constraint race backstop),
  instance type from the single-class catalog (R-03), provisional disk budget (R-15
  auto-corrects); `GET/GET:id/DELETE /v1/hosts` account-scoped with retire guards (active
  instances 409; ONLINE requires founder drain; retire revokes both tokens). **Approval gate
  is structural, no new status:** self-serve hosts take the exact curated lifecycle ENROLLING
  → DRAINING → founder review → admin ONLINE flip; the admin fleet view gains `owner_email`
  as the review-queue marker. Device auth (RFC-8628-style): `POST /v1/auth/device/start` +
  `/token` (unauthenticated, riding the /v1/auth rate limiter → 10 s poll interval) +
  `/approve` (session-only) + the `/activate` dashboard page; the approved poll mints a
  per-device `nh_live_` key exactly once (CONSUMED). Expired codes swept with the purges.
  e2e-proven: customer-minted token → real (mock) agent enrolls DRAINING → stranger sees
  nothing → ONLINE flip → serves a real instance → retire guards; full device-auth loop incl.
  once-only mint. Remaining from the original M4A-3 line: the SDDL named-pipe handoff is
  app-side work and moves to M4A-4.
- **M4A-4 — Desktop app.** Electron control panel + signed per-machine installer (Hyper-V enable +
  firmware-guidance flow) + device-auth login + service install/monitor + electron-updater.
- **M4A-5 — Updates, hardening, Windows go-live gate.** Service self-update (signed shadow-swap +
  rollback); the Windows equivalent of the D19 checklist + Go-Live Gate (enroll→VM→SSH→billing on a
  Windows host); LocalSystem hardening (ACLs, signing, SDDL pipe, no inbound).

---

## 4. Implementation order

1. **M4A-0 spikes** — cheapest way to kill or confirm the premise; needs a qualified Windows box, no
   product code. Output: a yes/no on DDA whole-GPU + the data-path proof.
2. **First coding package (§5)** — the GPU-detection + readiness-gate library. Pure-Go, shell-first,
   testable now, valuable regardless of the spike outcome, and it *quantifies* the qualifying
   population that M4A-0 is probing. Build this in parallel with the spikes.
3. **M4A-1 agent core** — get a Windows node onto the real fleet ASAP (highest learning, reuses the
   most code, no Hyper-V/UI risk).
4. **M4A-2 VM lifecycle** — the hard backends; depends on M4A-0 passing.
5. **M4A-3 self-serve backend** — unblocks the app; can overlap M4A-2.
6. **M4A-4 desktop app** → **M4A-5 updates/hardening/go-live.**

Rationale: prove feasibility and get a wire-real Windows node visible before investing in installer/UI;
serve VMs; then make it self-serve and consumer-friendly; then make it updatable and gated.

---

## 5. First coding package

**`agent/internal/gpudetect` — Windows GPU discovery + capability + DDA-readiness module**, plus a
thin `cmd/nodehive-hostcheck` that runs it and prints the verdict. (Real diagnostic, not a UI/mockup.)

Why this first: pure-Go, **shell-first + lazy-DLL** (no cgo required), unit-testable with captured
fixtures (the project's ethos), runnable on any Windows box today, valuable **regardless** of the
DDA verdict (it qualifies hosts and feeds `winpreflight`/`heartbeat`), and it produces the real data
that the M4A-0 feasibility decision needs.

Scope:
- Vendor-neutral enumeration: **DXGI/DXCore** (accurate `DedicatedVideoMemory`, LUID, PCI IDs),
  **SetupAPI/`Get-PnpDevice`** (PCI location path for DDA). WMI `Win32_VideoController` name/driver
  fallback only (never trust its VRAM).
- Vendor capability: **NVIDIA `nvidia-smi -q -x`** (model, true VRAM, driver, CUDA, compute
  capability, MIG mode) parsed via `encoding/xml`; AMD ADLX / Intel Level Zero behind lazy-DLL
  (degrade to "capability unknown" when absent).
- Readiness gate → verdict **SERVE-REAL / DEGRADE / REJECT** with reasons, from software-only checks:
  edition+Hyper-V (`Get-WindowsOptionalFeature`), virtualization+IOMMU active (`Get-VMHostAssignableDevice`
  is the no-false-positive proof), DDA-eligible GPU (+ GeForce-unsupported flag), host-keeps-a-GPU
  (adapter count), capability floors, not-a-MIG-slice.
- Output: a normalized `[]Adapter{Vendor,Model,PCILocationPath,DedicatedVRAMMB,DriverVersion,
  ComputeCapability,MIGCapable,DDAAssignable}` + `Readiness{Verdict, Reasons[]}`.
- Tests: fixture-driven parsers (real `nvidia-smi -x` XML, `Get-VMHostAssignableDevice` /
  `Get-WindowsOptionalFeature` output captured to testdata) + the readiness decision table, all
  cross-platform (parse fixtures on any OS); a `//go:build windows` thin layer for the live calls.

This package is self-contained, ships value immediately (run it on candidate hosts to measure the
real qualifying population), and is the foundation `winpreflight` and the `/agent/register` GPU
enumeration will consume.

---

## Open risks (carry into M4A-0)
1. **DDA whole-GPU on the target GPU class** — the premise; GeForce DDA unsupported, IOMMU is a
   firmware toggle. Quantify the qualifying population with the §5 module.
2. **WireGuardNT-as-a-service** data path + handshake-age parity with `wgwatch`.
3. **`New-NetNat` singleton conflict** (Docker/WSL2) — preflight-guard; WFP is the conflict-free
   long-term DNAT.
4. **LocalSystem blast radius** — required for Hyper-V/NAT/DPAPI/driver; mitigate with ACLs, signing,
   SDDL pipe, no inbound, payload validation.
5. **Self-serve abuse/curation** — random users flooding the fleet; needs the approval/quota gate.
