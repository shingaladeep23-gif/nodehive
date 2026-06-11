# VM Infrastructure — KVM/QEMU, Golden Image, Cloud-init, VFIO

Role: VM Infrastructure Architect. Status: V1 design, conforms to PROJECT_STATE.md (2026-06-10).

## Charter

Owns: (1) the libvirt domain XML spec every NodeHive VM is created from; (2) the golden-image build runbook and versioning rules; (3) cloud-init NoCloud seed templates (user-data / meta-data); (4) the VFIO host-preparation runbook executed once per curated host; (5) the host qualification checklist and per-host-class instance shapes.
Does NOT own: the Host Agent binary, gateway/WireGuard, DNAT rules, control-plane API, billing, host recruiting.
Outputs are consumed by: Host Agent role (templates + runbooks), Host Onboarding/Ops role (qualification checklist), PM (shape catalog).

---

## Libvirt domain spec

One domain per instance. Domain name = `nh-<instance_id>` (instance_id is the control-plane UUID; deterministic, collision-free, greppable). The agent renders this XML from a template and runs `virsh define` + `virsh start` (D3 permits virt-install instead; the XML below is the contract either way — if virt-install cannot express an element, define from XML).

| Element / setting | Value | Rationale (one line) |
|---|---|---|
| `<domain type>` | `kvm` | Hardware virt; anything else fails the GPU latency budget. |
| `<name>` | `nh-<instance_id>` | Reconcile-on-start needs a 1:1 mapping libvirt-domain ↔ control-plane instance. |
| `<uuid>` | = instance_id | Same reason; one ID everywhere. |
| `<os><type machine>` | `q35` | PCIe-native machine type; i440fx fakes PCI and breaks modern GPU passthrough. |
| `<loader>` / `<nvram>` | OVMF: `/usr/share/OVMF/OVMF_CODE_4M.fd` (readonly, `secure='no'`) + per-VM NVRAM copy of `OVMF_VARS_4M.fd` | UEFI guest required: NVIDIA vBIOS GOP init under OVMF is the reliable passthrough path; secure boot OFF so guest NVIDIA DKMS modules load without MOK enrollment friction. |
| `<memory>` + `<memoryBacking><locked/>` | per shape table; locked | VFIO DMA-maps all guest RAM; locking is mandatory and makes the pinning explicit (libvirt raises memlock limit automatically for hostdev). |
| `<vcpu placement='static'>` | per shape table | Fixed shape (D6); static placement keeps behavior predictable. |
| `<cpu mode='host-passthrough' migratable='off'>` + `<topology sockets='1' cores='N' threads='2'/>` | host-passthrough | CUDA workloads want real CPU flags (AVX2 etc.); no live migration exists (locked), so migratability costs nothing. |
| `<features>` | `<acpi/><apic/>` only — **no** `<kvm hidden>`, no Hyper-V vendor-id spoofing | Code-43 hiding is a Windows-guest relic; Linux guests + R470+ drivers officially support passthrough — cut the cargo cult. |
| `<hostdev>` #1 (GPU) | `mode='subsystem' type='pci' managed='no'`, source = GPU function `0000:BB:DD.0` | The GPU itself; `managed='no'` because D1 statically binds to vfio-pci at boot — libvirt must never attempt driver rebinding. |
| `<hostdev>` #2 (audio) | same, source = `0000:BB:DD.1` | The GPU's HDMI-audio function shares the IOMMU group; passing both is required (locked constraint). |
| hostdev guest addresses | both on one guest slot: fn `.0` with `multifunction='on'`, fn `.1` alongside | Guest sees GPU+audio as one multifunction device, mirroring bare metal; avoids driver topology surprises. |
| hostdev `<rom bar='off'/>` (both) | off | Guest re-reading a host-dirtied ROM BAR causes flaky re-init; OVMF + driver don't need it. We do NOT ship ROM files in V1. |
| `<disk>` (root) | qcow2 overlay `disk.qcow2`, `bus='virtio'` (vda), `cache='none'`, `io='native'`, `discard='unmap'` | D4 overlay-on-golden; virtio-blk is fastest simple option; cache=none for crash consistency; discard keeps host NVMe from filling with dead blocks. |
| `<disk>` (seed) | `seed.iso`, `device='cdrom'`, `bus='sata'` (sda), readonly | NoCloud datasource (locked); SATA CD-ROM is what cloud-init's NoCloud probe expects, label `cidata` lives in the ISO. |
| `<boot dev='hd'/>` | hd only | Seed ISO must never be a boot candidate. |
| `<interface type='network'>` | `network='default'`, `model='virtio'`, fixed MAC `52:54:00:` + last 3 bytes of instance UUID | Locked host networking (virbr0 NAT); deterministic MAC lets the agent install a DHCP reservation so the DNAT target IP never changes across guest reboots. |
| `<graphics>` / `<video>` | **none** (no VNC/SPICE; `<video><model type='none'/>`) | SSH-only product; an emulated VGA adapter confuses the NVIDIA driver into thinking it's a secondary GPU and is an attack surface on the host. |
| `<serial>`/`<console>` | one `pty` serial console, target `ttyS0` | Ubuntu cloud images log boot to ttyS0; `virsh console` is the founder's only debug path when SSH is dead. |
| `<memballoon model='none'/>` | none | VFIO pins all guest RAM; ballooning is impossible and the device is dead weight. |
| `<on_poweroff>` / `<on_reboot>` / `<on_crash>` | `destroy` / `restart` / `destroy` | Customer `sudo reboot` must work (D5); poweroff/crash leaves a stopped domain the agent detects and reports. |
| Explicitly absent | qemu-guest-agent channel, hugepages, CPU pinning, virtiofs, TPM, watchdog, RNG | V1 minimalism; readiness = SSH banner (locked) and the DHCP reservation makes IP discovery deterministic, so the guest agent earns nothing. |

Per-VM directory layout on host (agent contract): `/var/lib/nodehive/instances/<instance_id>/{disk.qcow2, seed.iso, nvram.fd, domain.xml}`; golden images live read-only in `/var/lib/nodehive/images/`. DELETE = `virsh destroy` → `virsh undefine --nvram` → remove directory → remove DNAT + DHCP reservation. Idempotent: every step tolerates "already gone."

---

## Golden image build procedure

Built on any Linux box with libvirt tooling (`guestfs-tools`, `qemu-utils`); no GPU required until the final smoke test. Output is immutable; new driver = new file, never mutate (D2).

Naming: `nodehive-ubuntu2404-nv<driver>-v<N>.qcow2` (e.g., `nodehive-ubuntu2404-nv550-v1.qcow2`) + `.sha256` alongside.

1. Fetch base: `wget https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img` and verify Ubuntu's published SHA256.
2. Convert + grow: `qemu-img convert -O qcow2 noble-server-cloudimg-amd64.img base.qcow2 && qemu-img resize base.qcow2 30G` (30G virtual base; per-instance disk size comes from the overlay resize at CREATE — cloud-init growpart expands the guest FS on first boot).
3. Install driver offline: `virt-customize -a base.qcow2 --network --update --install linux-headers-generic,nvidia-driver-550-server,nvidia-utils-550-server`. The `-server` driver variant: headless, no desktop pulls, long support window; DKMS builds against installed headers, so no boot needed.
4. Freeze the guest: `virt-customize -a base.qcow2 --run-command 'systemctl disable unattended-upgrades && apt-mark hold nvidia-driver-550-server'` — a rental must never surprise-upgrade its own driver mid-job; updates are the customer's explicit business.
5. Blacklist nouveau in guest: `virt-customize -a base.qcow2 --write '/etc/modprobe.d/blacklist-nouveau.conf:blacklist nouveau\noptions nouveau modeset=0' --run-command 'update-initramfs -u'`.
6. Harden SSH defaults: `virt-customize -a base.qcow2 --write '/etc/ssh/sshd_config.d/99-nodehive.conf:PasswordAuthentication no\nPermitRootLogin no'`.
7. Smoke-test boot (mandatory gate): boot the image once on the build box **headless** via a throwaway overlay domain with a test seed ISO; inside the guest verify (a) `cloud-init status --wait` → `status: done`, (b) SSH key login works, (c) `modinfo nvidia | grep ^version` → `550.x`, (d) hostname matches meta-data. Destroy throwaway; base stays clean.
8. Generalize: `virt-sysprep -a base.qcow2 --operations defaults,-ssh-userdir --run-command 'truncate -s 0 /etc/machine-id && cloud-init clean --logs'` — removes host keys, logs, machine-id; cloud-init re-arms for first boot.
9. Shrink: `virt-sparsify --compress base.qcow2 nodehive-ubuntu2404-nv550-v1.qcow2`.
10. Checksum + publish: `sha256sum ... > .sha256`; upload to the image origin (any HTTPS object store / static server — control-plane role owns where). Record `{filename, sha256, driver_version, built_at}` in the control plane's image registry (a table, not a service).
11. Host distribution: agent downloads to `/var/lib/nodehive/images/<filename>`, verifies SHA256, sets file immutable (`chattr +i`). A golden image is **never deleted while any overlay references it** (agent refuses; check via `qemu-img info --backing-chain`).
12. GPU release gate (per new image version, once): create a real instance on the dev rig or first qualified host; `nvidia-smi` inside the guest must list the GPU with correct VRAM and zero processes. Only then is the version schedulable.

Rebuild triggers: NVIDIA driver security advisory, Ubuntu point release, or a guest bug. Old versions stay on hosts until their last referencing instance is destroyed.

---

## Cloud-init templates

Seed built by the agent at CREATE time: `cloud-localds seed.iso user-data meta-data` (produces the `cidata`-labeled ISO; locked mechanism). Only two values vary per instance (D2): SSH public key, hostname.

**meta-data** (YAML, 2 fields):

| Field | Value | Notes |
|---|---|---|
| `instance-id` | `nh-<instance_id>` | Must be globally unique — cloud-init keys "first boot" semantics off this; reusing one skips key injection. |
| `local-hostname` | `nh-<short_id>` (first 8 hex of UUID) | Shows in the customer's shell prompt; matches dashboard display. |

**user-data** (`#cloud-config`):

| Field | Value | Rationale |
|---|---|---|
| `users` | single user `ubuntu`, `groups: [sudo]`, `shell: /bin/bash`, `sudo: ALL=(ALL) NOPASSWD:ALL`, `lock_passwd: true` | Locked CX: `ssh ubuntu@...`; passwordless sudo = barebones-EC2 semantics; no password ever exists. |
| `users[0].ssh_authorized_keys` | `[<customer_public_key>]` | The one customer-supplied value; validated before templating (below). |
| `ssh_pwauth` | `false` | Belt-and-suspenders with the image-level sshd config. |
| `disable_root` | `true` | No root login path. |
| `growpart` + `resizefs` | `mode: auto` / `true` (defaults, stated explicitly) | Overlay is resized to the shape's disk size at CREATE; guest FS must grow to fill it on first boot. |
| `package_update` / `package_upgrade` | `false` / `false` | First boot must be fast and deterministic; updates are the customer's business. |
| Explicitly absent | `runcmd`, `write_files`, network config, NTP, phone-home | D2: cloud-init injects key + hostname only. Network = virbr0 DHCP. |

Template variables (exactly three): `{{instance_id}}`, `{{short_id}}`, `{{ssh_public_key}}`. Anything else appearing in a rendered seed is a bug.

Key validation (injection guard, enforced by agent before templating): the key must be a single line matching `^(ssh-ed25519|ssh-rsa|ecdsa-sha2-[a-z0-9-]+) [A-Za-z0-9+/=]+( [^\r\n]*)?$`; reject otherwise. Test cases: (1) key comment containing `#cloud-config` or newlines → rejected; (2) second CREATE after a failed first gets a fresh `instance-id` → cloud-init re-runs; (3) seed with wrong volume label → no key injected → SSH readiness probe fails → CREATE fails loudly, never silently.

---

## VFIO host-prep runbook

Run once per curated host during onboarding (founder + host on a call, or founder via temporary SSH). Host OS pin: **Ubuntu Server 24.04 LTS** (one OS to support; matches guest tooling). Host must have an iGPU or second GPU for its own console (D1).

1. **BIOS/UEFI settings** (host owner, guided): enable virtualization (`Intel VT-x`/`AMD SVM`), enable IOMMU (`Intel VT-d`/`AMD IOMMU` — often under "Advanced > AMD CBS" or "Chipset"), set primary display to iGPU, disable CSM (pure UEFI boot), enable "Above 4G Decoding" (required by some RTX 40-series; harmless otherwise). Resizable BAR: leave as-is (works either way with modern QEMU; do not chase it in V1).
2. **Identify the GPU**: `lspci -nn | grep -i nvidia` → expect exactly two functions, e.g.
   `0b:00.0 VGA compatible controller [0300]: NVIDIA ... [10de:2684]`
   `0b:00.1 Audio device [0403]: NVIDIA ... [10de:22ba]`
   Record both `vendor:device` IDs and the bus address. If the host's *display* GPU is NVIDIA with the **same device ID** as the passthrough GPU, stop: host is disqualified in V1 (per-device `driver_override` scripting is DEFERRED).
3. **Kernel cmdline**: edit `/etc/default/grub`: `GRUB_CMDLINE_LINUX_DEFAULT="... iommu=pt intel_iommu=on"` (Intel) or `"... iommu=pt"` (AMD — on by default, `iommu=pt` still wanted for host-device DMA performance). Then `update-grub`.
4. **Static vfio-pci binding** (D1): write `/etc/modprobe.d/nodehive-vfio.conf`:
   ```
   options vfio-pci ids=10de:2684,10de:22ba
   softdep nvidia pre: vfio-pci
   softdep nouveau pre: vfio-pci
   softdep snd_hda_intel pre: vfio-pci
   ```
   and `/etc/modules-load.d/nodehive-vfio.conf` containing `vfio-pci`. Then `update-initramfs -u -k all`. (softdep, not blacklist: host may legitimately need snd_hda_intel/nouveau for its own iGPU/audio; vfio-pci just wins the race for the listed IDs.)
5. **Reboot.**
6. **Verify IOMMU active**: `dmesg | grep -e DMAR -e AMD-Vi | head` → expect `DMAR: IOMMU enabled` (Intel) or `AMD-Vi: Interrupt remapping enabled`. Empty output = BIOS step failed; stop here.
7. **Verify binding**: `lspci -nnk -s 0b:00` → both functions show `Kernel driver in use: vfio-pci`; `ls /dev/vfio/` shows `vfio` plus one numeric group node. Any other driver = initramfs not updated or wrong IDs; stop here.
8. **Verify IOMMU group isolation** (the feasibility gate):
   `find /sys/kernel/iommu_groups/ -type l | sort -V` — locate the group containing `0b:00.0`. PASS = group contains only the GPU function, its audio function, and (acceptable) the upstream PCIe root port. FAIL = any other endpoint (NIC, SATA, USB controller) shares the group → host is **disqualified** (we do NOT use the ACS override patch in V1: it forges isolation and breaks the honesty posture).
9. **Verify host stack**: `virt-host-validate qemu` → all `PASS` (the two "secure guest" WARNs are acceptable). `kvm-ok` → `KVM acceleration can be used`. `virsh net-list --all` → `default` active + autostart.
10. **End-to-end probe** (final gate): agent-install step creates a throwaway instance from the current golden image with the founder's key; PASS = SSH in through the host's WireGuard DNAT and `nvidia-smi` shows the GPU with correct VRAM, then DELETE leaves zero residue (`virsh list --all` empty, no leftover files/rules). This is the host's acceptance test, repeated by the agent's reconcile logic forever after.

---

## Host qualification checklist

A host must pass ALL of the following before invitation is confirmed (checked during onboarding call + runbook above):

| # | Check | Minimum / expected |
|---|---|---|
| 1 | CPU | 8 cores / 16 threads, VT-x/SVM + VT-d/AMD-Vi capable (verified in runbook step 6) |
| 2 | RAM | 32 GB (64 GB preferred) |
| 3 | Disk | NVMe SSD, ≥ 1 TB free for `/var/lib/nodehive` |
| 4 | GPU | NVIDIA Ampere/Ada (RTX 3000/4000 class), ≥ 8 GB VRAM, **exactly 2 PCI functions** (Turing RTX 20xx exposes USB-C/UCSI functions and is rejected), single whole GPU dedicated to NodeHive |
| 5 | Display path | iGPU or second GPU (different device ID) drives the host console (D1) — dedicated GPU has **nothing** plugged in |
| 6 | IOMMU isolation | GPU + audio function alone in their IOMMU group (runbook step 8); no ACS override, no exceptions |
| 7 | GPU UEFI ROM | vBIOS has UEFI GOP support — true for all RTX 3000/4000 cards from factory; flag any card with a flashed/modded vBIOS for manual check (`rom-parser` on a sysfs ROM dump shows `type 3 (EFI)`) |
| 8 | GPU reset behavior | After the end-to-end probe, run CREATE→DELETE→CREATE ×3 back-to-back; every VM's `nvidia-smi` must work without host reboot (catches reset-bug cards) |
| 9 | Uplink | ≥ 50 Mbps up/down sustained, host can hold a WireGuard tunnel to the gateway through their NAT |
| 10 | OS | Ubuntu 24.04 Server, headless, unattended-upgrades on (host is ours to patch; guests are frozen by image version), founder has break-glass SSH via WireGuard |
| 11 | Power/duty | Host commits to 24/7 power + no other heavy workloads on the machine while listed |

(Dev laptop note: the FX705DD fails checks 1–4 and is expected to — it validates runbook *steps*, not hosts.)

---

## Instance shape definition (per host class)

One shape per host class (D6). The shape is a property of the host class, recorded at host registration; customers pick a class, not knobs. Reservation rule: host keeps ≥ 2 physical cores and ≥ 8 GB RAM for itself + agent.

| Host class | Host (typical) | Shape name | vCPU | RAM | Root disk | GPU |
|---|---|---|---|---|---|---|
| `class-a` | 8c/16t, 32 GB, RTX 3060/3070 | `gpu.a1` | 12 | 24 GB | 200 GB | whole GPU + audio fn |
| `class-b` | 12c/24t, 64 GB, RTX 3080/3090 | `gpu.b1` | 20 | 48 GB | 300 GB | whole GPU + audio fn |
| `class-c` | 16c/32t, 64 GB, RTX 4090 | `gpu.c1` | 28 | 48 GB | 500 GB | whole GPU + audio fn |

Disk size is applied as `qemu-img create -f qcow2 -b <golden> -F qcow2 disk.qcow2 <size>G` at CREATE; growpart does the rest (overlay is thin — real usage grows on demand, hence check #3's free-space floor). A host that doesn't exactly match a class is assigned the largest class whose minimums it meets.

---

## DEFERRED

- **Stop/start/reboot API ops** — D5 default stands; guest-internal `sudo reboot` covers the real need.
- **CPU pinning / hugepages / NUMA tuning** — perf polish, not shippable-blocking; revisit when a customer benchmarks against EC2.
- **qemu-guest-agent in guest + virtio channel** — readiness is SSH banner and IP is DHCP-reserved; the agent channel adds a host→guest exec surface for zero V1 gain.
- **Same-device-ID dual-NVIDIA hosts** (`driver_override` boot scripting) — qualification rule sidesteps it; revisit if supply demands.
- **GPU vBIOS ROM file shipping** (`<rom file=>`) — only needed for broken vBIOSes we exclude at qualification.
- **VNC/serial-over-API console access** — SSH-only product; `virsh console` exists for founder break-glass.
- **Multiple guest OS images / CUDA-version matrix** — one Ubuntu 24.04 + one driver line; customers `apt install` what they want.
- **Multiple SSH keys / key rotation via re-seed** — one key per instance; rotation = delete+recreate.
- **Automated image-build CI + CDN distribution** — V1 host count is single digits; manual runbook + HTTPS pull + checksum is enough.
- **ACS-override support for non-isolated hosts** — forged isolation contradicts the honesty posture; disqualify instead.
- **Resizable BAR enablement** — marginal gains, per-board flakiness; not worth onboarding friction.
- **Guest secure boot + signed NVIDIA modules** — MOK enrollment friction with zero V1 customer demand.
- **Disk encryption at rest on host** — host can inspect a running VM anyway (disclosed); encryption adds key-management burden without changing the threat model.

## Dependencies

- **Host Agent role**: implements CREATE/DELETE pipelines against the per-VM directory layout, domain XML template, seed build (`cloud-localds`), the SSH-key validation regex, DHCP reservation (`virsh net-update add-last ip-dhcp-host`), and image download/verify contract defined here; tells me if `virt-install` flags can't express any element so I convert that element to define-from-XML only.
- **Control Plane role**: image registry fields `{filename, sha256, driver_version, built_at}`; instance record must carry `ssh_public_key`, `host_class`/shape, and `image_filename`; host record must carry GPU PCI address + vendor:device IDs + qualification results captured at onboarding.
- **Networking/Gateway role**: confirmation that per-VM DNAT targets the DHCP-reserved IP (my deterministic-MAC scheme) rather than lease-sniffing; WireGuard interface name the DNAT rules attach to; confirmation the guest needs nothing beyond a virtio NIC + DHCP.
- **PM**: ratify the host OS pin (Ubuntu Server 24.04), the three host classes/shapes, the Turing-rejection rule, and the "disqualify on shared IOMMU group" hard line (it will reject some otherwise-good hosts).
- **Onboarding/Ops role**: owns delivery of the BIOS step of the host-prep runbook on the call; needs the checklist above as their script.

## Conflicts

- **None** with PROJECT_STATE.md as written. Three notes for the PM, not conflicts:
  1. PROJECT_STATE locks passthrough as "GPU + its audio function" (2 functions). Turing (RTX 20xx) cards expose 4 functions (adds USB-C + UCSI) and cannot honor that constraint; I resolved this by rejecting Turing at qualification rather than amending the lock — consistent with the stated "RTX 3000/4000-class" host profile, but confirm.
  2. The dev laptop (GTX 1050 3GB, 6 GB RAM, ACS behavior unknown) cannot execute the end-to-end probe at any defined shape — already acknowledged as a learning vehicle; its value is validating runbook steps 1–9 with a scaled-down throwaway shape. The golden image's GPU release gate (build step 12) is blocked until the laptop passes live-Linux IOMMU verification or the first curated host arrives.
  3. PROJECT_STATE lists prosumer GPUs as "RTX 3000/4000-class"; my checklist sets ≥ 8 GB VRAM, which excludes RTX 3050 6GB-class cards — flagging so the supply funnel knows the floor.
