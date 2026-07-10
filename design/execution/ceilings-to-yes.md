# Ceilings → Yes: researched paths for every "no" (2026-07-11)

Owner: CTO. Status: research verdicts + action plan (founder-ordered sweep). Each ceiling gets
one of: **YES** (solved / vendor-unlocked), **GUIDED-YES** (one user step, software guides it),
**SPIKE-YES** (evidence says it works; our hardware spike confirms), **ENGINEERED** (can't be
deleted, but a product mechanism neutralizes it — stated honestly). Sources at bottom.

| # | Ceiling | Verdict | The path |
|---|---|---|---|
| C1 | GPU-in-guest unproven (TE-1b/M4A-0) | **SPIKE-YES** | Not a technical ceiling — a proof gap. TE-1b procedure is written; needs one bare-metal day. C2/C6 findings below raise the spike's prior sharply. |
| C2a | GeForce passthrough on **Linux/KVM** | **YES (vendor-unlocked)** | NVIDIA driver 465+ (2021) officially permits consumer GeForce in VMs — the Code-43 anti-VM block is GONE. Our golden image ships driver 550+. The old "GeForce is hostile to passthrough" assumption is dead on Linux; desktops with IOMMU are mainstream supply. |
| C2b | GeForce under **Hyper-V DDA** | **SPIKE-YES (workaround known)** | Guest-side `RmGpuVmMode` registry key makes GeForce work under DDA (community-proven, incl. RTX cards). Official DDA support is Windows **Server** — client SKUs are unofficial-but-working. M4A-0 spike matrix now has three cells: DDA+RmGpuVmMode on Pro; DDA on Server; GPU-P (below). |
| C2c | **GPU-P** (partitioning) with Ubuntu guests | **SPIKE-YES (new option)** | RTX 40-series partitions out-of-the-box on Win11 24H2; Ubuntu guests are OFFICIALLY supported on Windows Server 2025 GPU-P; on client Windows the dxgkrnl DKMS route is CUDA-reliable (graphics flaky — fine: our product is SSH/CUDA, not display). Changes the m4a §0 calculus: GPU-P was rejected as "shared ≠ whole", but a 100%-allocation single partition IS effectively whole-GPU for compute — spike it as the laptop-friendly fallback (no second-GPU requirement, no dismount). |
| C3 | Windows Home has no Hyper-V | **GUIDED-YES** | Two lanes: (a) hostcheck already emits the Pro-upgrade step (one-time ~$99, earn-back math belongs in host onboarding copy); (b) the Linux dual-boot/live-USB lane (a Home gaming rig is a first-class LINUX host — C2a makes that mainstream). Action: M4A-4 onboarding presents both lanes with earnings framing. |
| C4 | IOMMU off by default (BIOS toggle) | **GUIDED-YES (already built)** | gpudetect detects it and emits ordered, per-vendor steps (FixBIOS). One guided toggle is the ratified Option B posture. Nothing further to build; installer UX polish in M4A-4. |
| C5 | DDA removes the GPU from the host | **GUIDED-YES / spike-informed** | Most gaming desktops+laptops have an iGPU (gpudetect already treats iGPU as the host-display fallback). GPU-P (C2c) eliminates the problem entirely where it passes. Headless desktops: supported profile, docs task. |
| C6 | Laptop dGPUs (Optimus, unreadable vBIOS) | **SPIKE-YES on Linux** | B3 already engineered the fix: rom-file passthrough (config `rom_file` + extraction runbook exist). C2a removes the driver hostility on top. TE-1b on the FX705DD is exactly this spike. On Windows, C2c (GPU-P) sidesteps Optimus dismount pain. |
| C7 | Live RAM/VRAM readable by a determined host | **ENGINEERED (consumer) / YES (Trusted tier hardware)** | Consumer gaming silicon still has NO TEE — no vendor, no registry key changes physics; our honesty posture stays. But the Trusted tier now has a real hardware endgame: NVIDIA CC mode is GA on Hopper/Blackwell and validated on **RTX PRO 6000 Blackwell** (workstation card a prosumer host CAN own), paired with SEV-SNP/TDX CPUs. Path: (1) today — attestation+reputation+KYC (built); (2) later — a "verified-TEE" host class (RTX PRO 6000 + SEV-SNP) serving the Trusted tier with genuine encrypted-in-use compute. |
| C8 | Zero-loss failover impossible | **ENGINEERED (by design)** | Physics of ungraceful loss. Neutralized by cadence: shuttle default 30 min, renter-tunable to minutes; billing never charges the gap (metering stops at `instance.resuming`). Remaining action = pricing the cadence tiers (B1). |
| C9 | Transparent GPU checkpointing "fragile" | **YES (tooling matured)** | cuda-checkpoint + CRIU is now upstream (CRIU 4.0+, driver 550+, Podman integration); the hard constraint — identical GPU + driver on both ends — is EXACTLY what our `CompatClass` (instance_type@image_version) scheduler key already enforces. §4.2 upgrades from "deferred, fragile" to "buildable next": agent-side criu+cuda-checkpoint shuttle mode for zero-code-change resume of non-interactive jobs. Limits to state honestly: x64, no UVM/IPC/NCCL yet, same-GPU restore. |
| C10/C11 | No secret bootstrap host can't read → no unattended zero-knowledge resume | **ENGINEERED (tiered, designed)** | Unsolvable on consumer hardware without a RoT (§3 correction stands). Neutralized by the escrow tier (designed: escrow-tier.md — renter opts in from inside an unlocked session). C7's TEE host class later gives escrow a hardware-sealed home (key released only to an attested CVM), converging on zero-knowledge + unattended. |

## Automation verdicts (2026-07-11, deep pass — "spike → yes" via consented host provisioning)

The spikes were spikes only because a **human** did the host setup. Researched: nearly every
step is programmatic with host consent. `agent/internal/hostprep` is the consented
auto-provisioner that performs them (preview every change; apply only on explicit opt-in).

| Host step | Automatable? | Mechanism |
|---|---|---|
| Enable Hyper-V / VM Platform (Windows) | **YES** | DISM `/Enable-Feature` (resumable reboot) |
| GeForce-under-DDA unlock (Windows) | **YES** | write `RmGpuVmMode` registry key; `Dismount-VMHostAssignableDevice -Force` + `Add-VMAssignableDevice`; MMIO via `Set-VM -HighMemoryMappedIoSpace` |
| **IOMMU/VT-d firmware toggle** | **YES on OEM** (Dell/HP/Lenovo), **guided on non-OEM** | vendor WMI: Dell `DellBIOSProvider`/`root\dcim`, HP `root\HP\InstrumentedBIOS`, Lenovo `Lenovo_SetBiosSetting`+`SaveBiosSettings`. No interface on ASUS/MSI/Gigabyte consumer boards ⇒ one guided step (this test laptop, an ASUS FX705DD, is exactly that case). |
| IOMMU + vfio bind (Linux) | **YES** | GRUB `amd_iommu=on/intel_iommu=on iommu=pt`, `/etc/modprobe.d/vfio.conf ids=`, `update-initramfs`; dynamic libvirt-hook bind also available |
| Laptop vBIOS (unreadable ROM) | **YES** | rom-file passthrough — B3 already built (`config.rom_file` + extraction runbook) |
| Enable CPU virtualization (VT-x/SVM) | **YES on OEM** / guided else | same vendor-WMI path as IOMMU |

**The only genuine walls (told plainly, not hidden):** (1) the firmware toggle on non-OEM
consumer boards with no WMI BIOS interface — one physical UEFI step, and many enthusiasts
already have it on; (2) live-memory encryption on consumer gaming GPUs (C7) — no TEE silicon,
period, until the RTX PRO 6000 / Blackwell host class. Everything else the host clicks "allow"
once and the agent does.

**BUILT 2026-07-11 — `agent/internal/hostprep` + `cmd/nodehive-hostprep`:** the consented
auto-provisioner. Pure `Plan()` turns the gpudetect verdict + host facts (maker → firmware
reachability, CPU vendor) into typed `Action`s, each AUTOMATIC or GUIDED with an exact
"what changes" preview, reboot flag, and reversibility; golden-tested GRUB/vfio generators;
OS apply layers (DISM Hyper-V, RmGpuVmMode registry, Dell/HP/Lenovo firmware-WMI routing,
Linux GRUB+vfio+initramfs, `Revert` returns the GPU). CLI previews by default, applies only
on `--apply --i-consent`. **Live-proven on the ASUS FX705DD** (Home + GeForce): correctly
auto-plans the GeForce unlock, keeps the paid Pro upgrade guided, changes nothing without
consent. This is the "spike → yes" mechanism: on a Dell/HP/Lenovo host, every step incl. the
IOMMU firmware toggle is one consent click; the only residual is the two walls above.

## What changed in our plans today

1. **m4a §0 supply math improves twice:** GeForce-DDA has a known guest-side unlock to spike
   (not just "attempt and pray"), and GPU-P is reinstated as a spike cell for the laptop
   profile (100% single partition ≈ whole GPU for SSH/CUDA; no dismount, no second GPU).
2. **A Windows-Home gaming rig is not a dead end:** it is a *Linux host* lead (C2a) or a
   one-toggle Pro upgrade — onboarding copy task for M4A-4.
3. **§4.2 transparent checkpointing is un-deferred** (CRIU 4.0+ / driver 550+), and it slots
   into the CompatClass scheduler constraint we already built.
4. **Trusted tier gets a hardware endgame** (RTX PRO 6000 Blackwell CC + SEV-SNP host class).
5. **Unchanged and still honest:** consumer gaming GPUs have no memory encryption in 2026;
   while a job runs on a stranger's gaming PC, our layers make reading it hard, expensive and
   traceable — not impossible. That sentence stays on every surface until C7's hardware class
   exists in the fleet.

## Sources

- [NVIDIA driver 465 removes VM block (Proxmox wiki)](https://pve.proxmox.com/wiki/PCI_Passthrough) · [error-43 history](https://mathiashueber.com/fighting-error-43-nvidia-gpu-virtual-machine/)
- [Microsoft DDA deploy guide (-Force, Server requirement)](https://learn.microsoft.com/en-us/windows-server/virtualization/hyper-v/deploy/deploying-graphics-devices-using-dda) · [consumer-GPU DDA how-to (RmGpuVmMode)](https://withinrafael.com/2020/06/06/how-to-get-consumer-gpus-working-in-hyperv-virtual-machines/) · [WS2025 GPU-P](https://techcommunity.microsoft.com/blog/itopstalkblog/gpu-partitioning-in-windows-server-2025-hyper-v/4429593)
- [dxgkrnl DKMS for Linux guests](https://github.com/staralt/dxgkrnl-dkms)
- [NVIDIA cuda-checkpoint](https://github.com/NVIDIA/cuda-checkpoint) · [NVIDIA CRIU blog](https://developer.nvidia.com/blog/checkpointing-cuda-applications-with-criu/) · [CRIUgpu paper](https://arxiv.org/html/2502.16631v1) · [CRIU wiki](https://criu.org/GPU_Checkpointing)
- [NVIDIA Confidential Computing](https://www.nvidia.com/en-us/data-center/solutions/confidential-computing/) · [Secure AI whitepaper (Hopper/Blackwell)](https://docs.nvidia.com/nvidia-secure-ai-with-blackwell-and-hopper-gpus-whitepaper.pdf) · [RTX PRO 6000 Blackwell CC validation (Red Hat)](https://developers.redhat.com/articles/2026/05/22/protect-data-offloaded-gpu-accelerated-environments-openshift-sandboxed)
