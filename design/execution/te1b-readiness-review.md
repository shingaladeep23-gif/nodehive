# TE-1b GPU-Readiness Review (no implementation — assessment only)

Date: 2026-06-13. Owner: CTO / Host Platform Lead. Scope: is the architecture ready for GPU
passthrough? Reviewed: codebase, host agent, virt layer, scheduler, VM lifecycle, reconciler,
control plane. Precedence: UNIFIED_DESIGN → PM_DECISIONS. The VM provisioning (non-GPU) path is
accepted + validated; GPU passthrough is the only remaining frontier for the first real GPU VM.

---

## A. GPU functionality that ALREADY exists (code-complete, schema-valid)

| Layer | What's there |
|---|---|
| **Virt layer (templates)** | `domain.xml.tmpl` renders a full VFIO passthrough domain when `GPUPCIAddress` is set: **two** `<hostdev managed='no'>` (GPU function 0 + audio function 1) on one guest **multifunction** slot `0x05:00`, `<rom bar='off'/>`, `<video><model type='none'/></video>`, q35 + OVMF UEFI, host-passthrough CPU, memoryBacking locked, clean-traffic nwfilter. `render.go:splitPCI` parses `dddd:bb:ss.f` into the XML address fields. Validated with `virsh define --validate` on real libvirt. |
| **Host agent (pipeline)** | CREATE derives the reserved VM IP from the GPU **slot** (`config.GPUSlot` → `192.168.122.(100+idx)`); preconditions reject a `gpu_pci_address` not in agent config; define-start looks up the matching `AudioPCIAddress` and renders both hostdevs. The dev-only `DevNoPassthrough` flag suppresses hostdevs (must be OFF for TE-1b). |
| **Preflight** | Per configured GPU **and its audio function**, asserts `/sys/bus/pci/devices/<addr>/driver == vfio-pci`; asserts IOMMU active; `virt-host-validate`. Errors ride heartbeats. |
| **Installer** | Hard gates (exit non-zero): IOMMU groups **clean** (GPU + audio alone in the group; shared group disqualifies, **no ACS override ever**), both functions **vfio-bound**, `virt-host-validate`; kernel/vfio prep is operator-run per the VFIO runbook. |
| **Scheduler** | Eligibility requires ≥1 GPU `AVAILABLE`; allocation picks the lowest `pci_address`, marks it `ALLOCATED`, emits `gpu_pci_address` in `CREATE_VM`; GPU → `FAULTY` on uncleanable DELETE (never reallocate). |
| **Config / wire** | `agent.yaml gpus[]` = `{pci_address, audio_pci_address, model, vram_mb}` (founder-entered — a vfio-bound GPU can't be queried); `CREATE_VM.gpu_pci_address` in the frozen wire contract; register reports `gpus[]` → control-plane `gpus` rows. |
| **Golden image** | `build-golden.sh` installs `nvidia-driver-550-server` + headers (held, unattended-upgrades off), blacklists nouveau, `update-initramfs`. Driver 550 supports Pascal→Ada. |
| **Lifecycle / reconciler / CP** | GPU is carried through SCHEDULED→…→DESTROYED; GPU→AVAILABLE on clean delete, →FAULTY on failure (§3.2/§4.1); reconciler re-asserts the domain (incl. its hostdevs) from `expected_instances`; admin pin (R-13) lets a canary instance land on a DRAINING host for the GPU release gate. |

**Net: the entire GPU software path is present and internally consistent.** It has been
validated to schema and run end-to-end in **non-passthrough** mode (DevNoPassthrough), but the
actual hostdev-attach path has **never been executed against a physical GPU**.

## B. GPU functionality still MISSING / weak

1. **Never executed with a real GPU.** Every passthrough line above is unproven at runtime —
   hostdev attach, guest enumeration, driver init, `nvidia-smi`. This is the core gap.
2. **No vBIOS / ROM-file support.** The template hardcodes `<rom bar='off'/>` with **no
   `<rom file=…>`** option. Consumer/laptop GPUs (vBIOS in ACPI, not device-readable) frequently
   need an extracted+patched vBIOS via `<rom file>` for the guest driver to init. Not templatable today.
3. **No single-function GPU path.** The template **requires** an audio function (`RenderDomainXML`
   errors if `AudioPCIAddress` is empty when a GPU is set). A GPU exposing only one PCI function
   (possible on laptop parts) cannot be rendered.
4. **No GPU-reset handling / verification in code.** Relies on libvirt/`vfio-pci` FLR with
   `managed='no'`. Reset soundness is a QA/onboarding gate (×3), not exercised by the agent; the
   consumer-GPU "reset bug" is unhandled (accepted risk #11 covers the dead-GPU-but-RUNNING gap).
5. **GPU release gate not wired.** `build-golden.sh` installs the driver but never verifies
   in-guest `nvidia-smi`; the CURRENT-flip-after-canary gate (T42) is documented, not automated.
6. **No in-guest GPU health probe.** Readiness is the SSH banner only (locked); a wedged/Code-43
   GPU passes CREATE (accepted risk #11). Fine for V1, but means "RUNNING" ≠ "GPU works".

## C. Assumptions that remain UNVALIDATED (all hardware, all about the FX705DD)

1. The GTX 1050 sits in a **clean IOMMU group** (laptop dGPUs often share with the PCIe bridge/iGPU). — **B3 never run.**
2. The GTX 1050 **vBIOS is accessible** to the guest (the feasibility script itself warns "VBIOS likely in ACPI" on laptops).
3. The GTX 1050 **resets cleanly** ×3 for reuse.
4. The GTX 1050 exposes **a separate audio function** (the template needs two functions).
5. The dGPU can be **vfio-bound at boot while the host runs on the Vega iGPU** (muxless/Optimus laptop — the BIOS may power-gate or route the dGPU through the iGPU).
6. The BIOS exposes **IOMMU/AMD-Vi** and lets Secure Boot be disabled.
7. Modern driver 550 needs **no `kvm-hidden`/vendor-id spoof** for this card (design cut both, R-22) — true for recent drivers, unverified for this part.
8. `<rom bar='off'/>` is sufficient (no ROM file) for this GPU's compute init.

## D. Blockers that MUST be resolved before TE-1b

1. **B3 — IOMMU/vBIOS/reset feasibility on the FX705DD** (run `gpu-feasibility-check.sh` in live Linux). Gates everything; a dirty group is a hard stop (no ACS override).
2. **Bare-metal Linux on the laptop.** GPU passthrough is **impossible in WSL2** (the dev substrate). TE-1b needs the FX705DD booted into real Ubuntu (dual-boot/install) — a different environment from everything validated so far.
3. **Host VFIO prep** — BIOS (IOMMU, Secure Boot off), kernel cmdline (`amd_iommu=on iommu=pt vfio-pci.ids=<gpu>,<audio>`), host on iGPU, nouveau blacklisted on host, reboot, confirm vfio bind. (Installer gates enforce, operator performs.)
4. **Real golden image with the driver**, published, `images` row, then the **GPU release gate** (in-guest `nvidia-smi` on an admin-pinned canary) before CURRENT-flip.
5. **`DevNoPassthrough` OFF** for the real path (it was on for all dev validation).
6. **Conditional software gaps (B2/B3 outcome-dependent):** single-function GPU support (if the 1050 has no audio function) and `<rom file>` support (if the vBIOS isn't device-readable). Small, but only known-needed after B3.

## E. Exact execution path: GPU attached → guest boot → guest driver → nvidia-smi

```
1. HOST BOOT (bare-metal Linux): kernel binds GPU 0000:01:00.0 + audio 0000:01:00.1 to
   vfio-pci (vfio-pci.ids=, D1 static bind); host renders on the Vega iGPU; IOMMU active.
   [fails if: dirty IOMMU group / dGPU power-gated by BIOS / not vfio-bound]
2. CREATE (DevNoPassthrough OFF): scheduler allocates the GPU -> CREATE_VM{gpu_pci_address}.
   Agent precondition: GPU in config + vfio-bound (preflight). Render domain.xml with two
   managed='no' hostdevs (GPU fn0 + audio fn1, multifunction slot 0x05:00, rom bar off).
   virsh define --validate -> virsh autostart -> virsh start.
   [fails if: audio function absent (template) / vBIOS needed (rom) / vfio attach refused]
3. QEMU attaches the vfio devices to the guest PCI bus; OVMF UEFI POSTs.
4. GUEST BOOT: Ubuntu 24.04 (golden image) boots under UEFI; cloud-init injects the SSH key;
   sshd answers -> agent's SSH-banner probe passes -> RUNNING. (R-23 domifaddr already fixed.)
5. GUEST DRIVER: nvidia-driver-550 (held, in image) loads, binds 10de:xxxx, reads the vBIOS
   from the passed device, initializes the GPU.
   [fails if: Code 43 / vBIOS unreadable / GPU not reset since last use]
6. nvidia-smi: queries the driver -> enumerates "GeForce GTX 1050" with VRAM/util.  SUCCESS.
```
Software owns steps 2 (define/attach) and the readiness gate at 4. Steps 1, 3, 5, 6 are
hardware/firmware-dominated and are exactly where the FX705DD risk concentrates.

---

## 1. TE-1b readiness score

| Dimension | Score | Note |
|---|---|---|
| **Architecture / software** | **8 / 10** | Full GPU path present, schema-valid, non-GPU path battle-tested. −2 for: never run on real GPU, no ROM-file / single-function paths. |
| **FX705DD hardware** | **3 / 10** | Laptop NVIDIA dGPU; B3 unrun; ≥5 high-risk unknowns (IOMMU, vBIOS, reset, audio fn, muxless). |
| **Operational readiness** | **5 / 10** | Needs bare-metal Linux bring-up + real golden image + release gate — none done; installer gates exist. |
| **Composite (TE-1b on FX705DD)** | **~5 / 10 — conditional** | Software is ready to *attempt*; hardware viability unknown until B3. |

## 2. Remaining blockers (priority order)
B3 feasibility (gating) · bare-metal Linux on the laptop · host VFIO prep · real golden image +
release gate · DevNoPassthrough off · (conditional) single-function + ROM-file support.

## 3. Recommended execution order
1. **B3 first** — `gpu-feasibility-check.sh` in live Ubuntu: IOMMU groups, vBIOS readability,
   reset support, **and** whether the 1050 exposes an audio function. Cheapest, gates all else.
2. **Decision gate.** Clean group + readable/usable vBIOS → proceed. Dirty group or unreadable
   vBIOS with no extractable ROM → **TE-1b GPU rows move to TE-2** (a real RTX 4090 host); the
   laptop has already proven the non-GPU path.
3. **Conditional software prep** (only what B3 shows is needed): single-function hostdev path;
   `<rom file>` support; confirm `DevNoPassthrough` off; a real-GPU `gpu.dev0` config.
4. **Host bring-up:** install Ubuntu Server on the FX705DD; BIOS + kernel + vfio; verify bind.
5. **Golden image:** build with driver 550, publish, `images` TESTING.
6. **Enroll + canary:** installer → register (DRAINING) → admin-pinned canary CREATE → guest
   boot → driver → **`nvidia-smi`** → release gate → CURRENT.

## 4. Success probability — FX705DD

**~30%** (low–moderate). Laptop NVIDIA dGPU passthrough is the hard case: muxless/Optimus
routing, vBIOS in ACPI (not device-readable → likely needs extraction+patching), frequent
IOMMU-group sharing, and consumer reset quirks. Any one of {dirty group, unreadable vBIOS, no
audio function, BIOS power-gating} is an individual stopper. The earlier 65–75% "feasibility"
figure predates B3 and was optimistic for a *laptop* dGPU specifically. The **software** working
is ~90% likely *given* cooperative hardware; the hardware cooperating is the ~30%.

The same software on a **desktop RTX 3000/4000 host (TE-2)**: estimated **~75–85%** success.

## 5. Go / No-Go

- **NO-GO** for committing TE-1b implementation effort *on the FX705DD* before B3. Doing host
  bring-up + golden-image build for a laptop that may fail the IOMMU/vBIOS gate is wasted effort.
- **GO** to run **B3 now** (founder, ~1 afternoon, live USB) — it is the single decision input,
  and `gpu-feasibility-check.sh` already exists.
- **GO** in parallel for the *small, low-risk* software prep that's GPU-host-independent
  (DevNoPassthrough-off path confirmation; design the single-function + ROM-file options).
- **Conditional GO** for full TE-1b on the laptop **iff B3 is clean**; otherwise **route TE-1b
  GPU validation to TE-2** (first real curated GPU host) and treat the laptop as non-GPU-only.

Bottom line: the **architecture is GPU-ready; the FX705DD is the variable.** Run B3 before
anything else.
