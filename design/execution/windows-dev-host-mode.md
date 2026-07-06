# Windows Development Host Mode (DEV/TEST ONLY — BINDING design)

Date: 2026-06-13. Owner: CTO / Windows Platform Lead / Host Agent Lead. Precedence:
UNIFIED_DESIGN.md → PROJECT_STATE.md → TE-1 execution plan → this doc. Architecture FROZEN.

## What this is — and is NOT

This is a **development/testing substrate** that lets the REAL `nodehived` binary and the REAL
control plane run end-to-end on a single Windows laptop, against REAL libvirt + a REAL guest
VM. It is **not** production Windows host support and never becomes it.

Hard boundaries (the seven requirements):
1. Local development on Windows — yes, via WSL2.
2. nodehived testing — the real Linux binary, real `virsh`/`nft`/`wg`, no rewrite.
3. Control-plane testing — already works (env-driven HTTP + Postgres).
4. End-to-end workflow — CREATE→RUNNING→SSH proven locally (TE-1a path).
5. No architecture redesign — the host-OS layer is already behind interfaces; we change ~10 lines.
6. Not production Windows support — there is **no Windows port** of anything; everything Linux runs *inside Linux* (WSL2). nodehived never learns about Windows.
7. Removable — lives in `dev/wsl/` + two WSL2 distros + one env-gated flag (default off). Teardown = `wsl --unregister` + delete the dir.

**The one thing it CANNOT do: GPU passthrough / in-guest `nvidia-smi`.** No Windows-based
substrate can pass a laptop GPU into a nested guest. TE-1b (`nvidia-smi`) stays on bare-metal
Linux (the FX705DD live-USB path, or TE-2's curated host). Dev Host Mode proves the **software
path (TE-1a)** only. Success here must NOT be read as GPU-path confidence.

## Why a substrate is even needed

Today on Windows we already test: the control plane (vs Dockerized Postgres), and the agent's
wire/journal/executor/pipeline LOGIC (vs fake host-OS shims — the M2 unit + `TestRealAgentJourney`
suites). What is **untested** is the agent's REAL host-OS integration: does the rendered
`domain.xml` actually `virsh define`? does `cloud-localds` produce a bootable seed? does the
`inet nodehive` ruleset load in `nft`? does a guest boot and answer the SSH banner at the
reserved IP? does the wg0 DNAT carry SSH? Those need a real Linux kernel with KVM/libvirt/nft/wg.

## Option evaluation

| Dimension | **A — WSL2 + Linux nodehived** | B — Hyper-V Linux VM | C — QEMU on Windows | D — Docker Desktop |
|---|---|---|---|---|
| **Setup effort** | **Low** — WSL2 already enabled (Docker uses it); `wsl --install`, apt deps | Medium **— BLOCKED: Hyper-V role is Win 11 Pro+; this laptop is Home** | Medium — install QEMU+WHPX | Low — Docker Desktop already present |
| **Dev effort (glue)** | **Minimal** — 1 env-gated flag + setup scripts | Minimal (same as A) *if it ran* | **High** — libvirt does not exist on Windows; would require rewriting virtshim to drive `qemu.exe` (= architecture change, rejected) | Medium — privileged container, no systemd, host-nft sharing |
| **Compatibility (runs real nodehived + virsh/nft/wg unchanged)** | **High** — real Linux kernel | High | **None** — no libvirt/nft/wg on Windows | Medium — container caveats (netns, systemd-less) |
| **Performance** | Near-native Linux; nested guest fast **if AMD nested-virt available**, else TCG-slow | Near-native (if it ran) | TCG emulation only (WHPX gives no nested VT) → very slow | Near-native host; nested guest needs Moby-VM nested-virt |
| **Test VM lifecycle (real libvirt + guest)** | **YES** | YES (blocked) | Only via TCG inside a QEMU-hosted Linux | YES-ish (awkward in a container) |
| **Test networking (virbr0 + `inet nodehive` + wg0)** | **YES** — *if* WSL2 kernel ships nftables+wireguard (verify; top risk) | YES | N/A | PARTIAL — shared/limited netns |
| **Test SSH path (wg0 DNAT → guest:22)** | **YES** — two-distro (host + gateway) WG tunnel | YES | N/A | HARD |
| **Test GPU passthrough (`nvidia-smi` in guest)** | **NO** | NO | NO | NO |

Notes that decide it:
- **B is off the table on this machine** (Windows 11 Home — no Hyper-V role; full Hyper-V VMs
  and `Set-VMProcessor -ExposeVirtualizationExtensions` need Pro/Enterprise/Education). WSL2
  itself runs on Home, which is why A survives where B does not.
- **C fails requirements 2 and 5**: nodehived speaks libvirt, not raw QEMU; making it work on
  Windows QEMU means rewriting the host-OS layer — exactly the redesign we forbid.
- **D** can run the control plane (already does, as Postgres) but is a poor *host* model:
  no systemd, container netns fights the agent's nft ownership, `/var/lib/nodehive` host-path
  assumptions. Fine for CP/Postgres, wrong for the host role.

## Recommendation: Option A (WSL2), phased

WSL2 is the only option that runs the **real** nodehived + real libvirt + real nft/wg on this
**Home-edition** laptop with **no architecture change**, and it is removable. Run it in two
phases so the fastest real validation lands first:

- **Phase 1 (fastest real proof, ~an afternoon): ONE WSL2 distro.** Control plane + Postgres +
  nodehived + libvirt in one Ubuntu 24.04 distro. wg0 is brought up (interface must exist for
  the `iif "wg0"` DNAT rule to load) but the SSH check is made **directly to the guest's
  reserved IP** (`192.168.122.100:22`) over virbr0 — bypassing the gateway hop. Proves: real
  domain.xml define+start, cloud-init key injection, seed ISO, SSH-banner probe → RUNNING, nft
  table loads, journal/reconcile against a real host. This is the fastest answer to "can my
  laptop actually run a nodehived-built VM."
- **Phase 2 (full data path, +an afternoon): SECOND WSL2 distro as the gateway.** Mirrors the
  TE-1 VPS+host topology exactly: `nh-cp` (control plane + gateway WG hub + nft DNAT) and
  `nh-host` (nodehived + libvirt). Real WireGuard handshake between them; SSH from Windows →
  gateway port → DNAT → wg0 → guest:22. Proves the full §5 network path locally.

This also yields `provision-gateway.sh` (the T22 gap) as a by-product reusable for real TE-1.

Laptop-only constraint honored. If/when the €4 VPS (B4) lands, a faithful hybrid is available
(CP+gateway on the VPS, nodehived+libvirt in WSL2) — but it is not required.

## Implementation plan

### Code changes required (exactly one, env-gated, removable)

**CR-1 — `NODEHIVE_DEV_NO_PASSTHROUGH` on nodehived.** The control-plane scheduler *requires*
an AVAILABLE GPU row to place an instance (frozen behavior), and the agent normally renders a
`<hostdev>` from the allocated `gpu_pci_address`. On WSL2 there is no such PCI device, so the
domain would fail to start. The dev flag decouples the two: the agent still derives a distinct
reserved IP per configured (fake) GPU slot, but renders a **non-GPU domain** (the path the
template already supports — its comment says "TE-1 fallback / test rig").

- `agent/internal/pipeline/pipeline.go`: add `Deps.RenderGPU bool` (default false-means-render,
  i.e. keep prod behavior when true). In the `define-start` step, render with
  `GPUPCIAddress: ""` when dev mode is on. ~5 lines, guarded, commented `DEV ONLY`.
- `agent/cmd/nodehived/main.go`: set the flag from `os.Getenv("NODEHIVE_DEV_NO_PASSTHROUGH")`;
  on, log a loud `DEV NO-PASSTHROUGH MODE — NOT FOR PRODUCTION` line.
- (optional) `agent/internal/preflight`: skip the vfio-bind check for configured GPUs when the
  flag is on, to keep `preflight_errors[]` clean. Cosmetic.

Nothing else. Control plane: **zero changes** (already env-driven HTTP). Templates, wire,
journal, netshim, reconciler, imagesync: **zero changes**.

### Scripts required (new dir `dev/wsl/`, all removable)

| Script | Runs in | Does |
|---|---|---|
| `01-create-distros.ps1` | Windows PS | write `%UserProfile%\.wslconfig` (`nestedVirtualization=true`, `memory=4GB`); import `nh-cp` and `nh-host` from the Ubuntu 24.04 rootfs; set `systemd=true` in each `/etc/wsl.conf` |
| `02-provision-cp.sh` | nh-cp | apt: postgres-16; create DB; build/copy `nodehive-api`; run with `NH_DSN`/`NH_ADDR=:8080`/`NH_COOKIE_SECURE=false`; then `provision-gateway.sh` (WG hub 10.77.0.1/24 + nft per §5.3) |
| `03-provision-host.sh` | nh-host | apt: `qemu-kvm libvirt-daemon-system virtinst ovmf cloud-image-utils nftables wireguard-tools qemu-utils`; verify `/dev/kvm` + `nft` + `wg`; write dev `agent.yaml` (2 fake GPUs for IP slots, empty real passthrough); bring up wg0 (peer = nh-cp); fetch the dev golden image |
| `04-seed-and-enroll.sh` | nh-cp + nh-host | curl: signup admin (+`is_admin` via psql), `gpu.dev0` type (RAM 1–2 GB per H-RAM), `images` row CURRENT (dev image), `POST /v1/admin/hosts` → token; write token into `agent.yaml`; start nodehived (`NODEHIVE_DEV_NO_PASSTHROUGH=1`) → host DRAINING |
| `05-gateway-peer.sh` | nh-cp | append nh-host `[Peer]` (AllowedIPs /32) + ranged DNAT; `wg syncconf` + nft reload; smoke: handshake + port-counter probe |
| `06-create-instance.sh` | nh-cp | `PATCH host ONLINE`; `POST /v1/instances` (gpu.dev0); poll → RUNNING; print the `ssh ... -p <port>` line |
| `99-teardown.ps1` | Windows PS | `wsl --unregister nh-cp nh-host`; remove `.wslconfig` dev block |

Dev golden image: Phase 1/Phase 2 use a **plain Ubuntu 24.04 cloud image** (no NVIDIA driver —
the guest has no GPU). Served from nh-cp over HTTP with a computed sha256. `build-golden.sh` is
NOT needed for dev (it builds the driver image for real hosts).

### Development environment required

- Windows 11 Home + **WSL2** (Virtual Machine Platform feature — already on; Docker uses it).
- `.wslconfig`: `nestedVirtualization=true`, `memory=4GB`, `processors=4`, `swap=4GB`
  (the 6 GB-RAM mitigation — see risks).
- Ubuntu 24.04 rootfs, two instances (`nh-cp`, `nh-host`), `systemd=true` in each.
- Go toolchain (already on Windows) — build `GOOS=linux GOARCH=amd64`, or build inside WSL2.
- No Docker Desktop required (Postgres runs in nh-cp); it remains available if preferred.

### Risks (ranked)

1. **6 GB total RAM — the binding constraint.** Windows + WSL2 + a nested guest will be tight.
   Mitigate: cap WSL2 at 4 GB; guest at 1–1.5 GB; one instance at a time; expect slowness.
   This, not software, is what makes the laptop path painful. (A €4 VPS removes it later.)
2. **AMD nested-virt in WSL2 may be unavailable.** WSL2 nested virt landed Intel-first; on
   Ryzen it may be absent → QEMU falls back to **TCG (emulation)**: correct but slow. Verify
   early inside nh-host (`ls /dev/kvm`, `kvm-ok`). Pipeline still validates on TCG; only speed suffers.
3. **nftables in the WSL2 kernel.** The `inet` family + `iif "wg0"` rule must load. Verify
   `nft add table inet t` early. If the stock `microsoft-standard-WSL2` kernel lacks modules,
   build a custom WSL2 kernel with netfilter (half-day detour) and point `.wslconfig kernel=` at it.
   This is the correctness risk for the networking/SSH dimensions.
4. **WireGuard kernel module in WSL2.** Recent kernels include it; else `wireguard-go` userspace.
5. **`iif "wg0"` requires wg0 to exist before the first CREATE** — scripts bring wg0 up during
   host provisioning, before enroll/create. (Accurate to netshim: it uses `iif`, not `iifname`.)
6. **Dev flag leaking to prod.** Mitigated: env-gated, default off, loud startup log, listed in
   the removal checklist; CI builds never set it.
7. **False GPU confidence.** Dev Host Mode green ≠ GPU path works. `nvidia-smi` stays bare-metal.

### Removal checklist (requirement 7)

1. `dev/wsl/99-teardown.ps1` → `wsl --unregister nh-cp nh-host`.
2. Delete `dev/wsl/` and this doc.
3. Revert CR-1 (or leave it — it is inert unless `NODEHIVE_DEV_NO_PASSTHROUGH` is set).
4. Remove the `.wslconfig` dev block.

## Definition of done (dev mode validated)

- Phase 1: in `nh-host`, `POST /v1/instances` (gpu.dev0) reaches RUNNING; `ssh ubuntu@192.168.122.100`
  lands a shell in a real guest with the injected key; `virsh list` shows `nh-<id>` running;
  `nft list table inet nodehive` shows the DNAT rule; delete → zero residue.
- Phase 2: `ssh -p <port>` from Windows through the nh-cp gateway reaches the same guest;
  fingerprint matches the API value (R-28).
- Recorded explicitly: GPU passthrough NOT tested here (by design).
