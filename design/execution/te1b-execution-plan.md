# TE-1b — FX705DD GPU passthrough execution plan (post-B3)

Date: 2026-06-15. Owner: CTO (plan/code) + founder (hardware). Supersedes the preliminary B3
verdict with **actual evidence**. No production GPU work that depends on hardware we don't have;
this is the FX705DD **proof** path. Production GPU shapes remain a TE-2 (real RTX host) concern.

## B3 verdict (final, from live evidence)

| Decisive check | Evidence | Result |
|---|---|---|
| (1) IOMMU group cleanliness | Group 9 = **only** `01:00.0` (GTX 1050) + `01:00.1` (audio); AMD-V on; groups present | **PASS** — the AMD Picasso GPP bridge isolates cleanly; no ACS-override needed (H1 satisfied) |
| (2) vBIOS readability | `echo 1 > rom` ok, `cat rom` -> **Input/output error** | **FAIL (expected on laptops)** — vBIOS not device-readable; lives in ACPI |
| (3) Reset support | **FLReset+** | **PASS** — Function-Level Reset; supports VM reuse + the x3 reset gate |

**VERDICT: CONDITIONAL PASS.** The two hard stoppers cleared — the gating check (clean IOMMU
group, the ~25% FAIL risk) and reset (FLR). The only gap is the vBIOS, which is the *common,
solvable* laptop case: extract the vBIOS and feed it to the guest via libvirt `<rom file>`. This is
the best of the CONDITIONAL outcomes — close to PASS, blocked only by one code gap + one extraction.

## Separate finding: live-USB SQUASHFS errors (hardware reliability flag)

The live USB later threw SQUASHFS read errors. This does **not** invalidate B3 — checks 1-3 read
kernel/sysfs state (PCI/IOMMU/reset) populated at boot, before any squashfs access, and the values
are internally consistent (group 9 = exactly the 2 functions; FLR matches GP107). But it is a
reliability flag for TE-1b on this box. Likely causes, in order: marginal/worn USB stick or a
glitched raw write; **6 GB RAM** (SQUASHFS decompression errors can stem from bad RAM); USB
controller/cable. Must be cleared before trusting any TE-1b result.

## Constraints this imposes

- **`<rom file>` is mandatory, not optional**, for this GPU — the host can't read the ROM either, so
  vfio must hand QEMU an extracted vBIOS or the guest driver can't init the card.
- **Bare-metal Linux required.** GPU passthrough cannot run in WSL2 (no VFIO/IOMMU passthrough into
  the WSL VM). TE-1a's WSL2 proof does not extend to TE-1b — we need Ubuntu 24.04 on the metal.
- **6 GB RAM** is tight: a proof guest (~3 GB) can fit; production shapes cannot. Fine — proof only.

## Execution order (gated, lowest-risk first)

### WS-A  Clear the hardware (founder, before anything else)
- Run **memtest86+** (1-2 passes) — rule RAM out as the SQUASHFS cause. Bad RAM -> stop, this box
  is not a viable proof host; route GPU validation to TE-2.
- Re-write the USB (or use a different stick); re-boot the live session and confirm no SQUASHFS
  errors before proceeding.

### WS-B  Extract the vBIOS (founder, Windows — can start now)
- **GPU-Z** -> graphics card -> "save BIOS" -> `vbios.rom`. If it refuses (Optimus/mobile common),
  use **`nvflash64 --save vbios.rom`**.
- Validate: file ~ tens-of-KB to ~256 KB, starts with `55 AA`. Keep the raw dump; a header
  strip/patch may be needed if the guest fails to init (see WS-E risk).
- Deliver `vbios.rom` to the host (will live at e.g. `/var/lib/nodehive/vbios/<host>.rom`, qemu-readable).

### WS-C  `<rom file>` code gap  **[DONE 2026-06-15]**
- `render.go`: added `DomainParams.GPUROMFile` + validation (rom file requires a GPU).
- `domain.xml.tmpl`: GPU hostdev renders `<rom bar='on' file='…'/>` when set, else the prior
  `<rom bar='off'/>`; audio function stays `bar='off'`.
- `config.go`: added `GPUSpec.ROMFile` (`yaml: rom_file`); load rejects a non-absolute path.
- `pipeline.go`: plumbs `gpu.rom_file` -> render (suppressed under `DevNoPassthrough`).
- `preflight.go`: a configured `rom_file` must exist, be non-empty, world-readable (qemu is
  unprivileged) — else it rides every heartbeat and blocks the gate.
- `install-host.sh` + `agent.yaml.tmpl`: optional 5th `--gpu` CSV field `rom_file`.
- Tests added (all green): config parse + relative-path reject; render present/absent/audio-unaffected
  + rom-without-gpu reject; preflight present/missing/empty. Full agent suite green, gofmt clean.

### WS-D  Bare-metal install + vfio bind (founder + installer)
- Install Ubuntu 24.04 to the internal disk (dual-boot or dedicated). Headless host config per S2.6.
- Kernel cmdline: `amd_iommu=on iommu=pt`. Blacklist `nouveau`. Bind vfio:
  `vfio-pci.ids=10de:1c91,10de:0fb9` + rebuild initramfs; reboot.
- Verify: GPU + audio bound to `vfio-pci`; group 9 still clean post-bind.

### WS-E  GPU instance proof (CTO + founder)
- Configure the host with `GPUPCIAddress=0000:01:00.0`, `AudioPCIAddress=0000:01:00.1`,
  `GPUROMFile=<path>`.
- `nodehived` CREATE a small GPU instance (~3 GB guest). Pass criteria: guest reaches RUNNING + SSH;
  **`nvidia-smi` in the guest lists the GTX 1050**.
- Reset soundness: stop + re-create x2-3 (FLR supports it; RAM-bounded for the proof).
- **Risk gate:** if the guest can't init the GPU with the raw vBIOS, try a header-stripped/patched
  vBIOS. If it still fails after reasonable patch attempts -> declare **CONDITIONAL-unresolved** and
  route GPU validation to a TE-2 RTX host. Do not burn more than ~1 day on vBIOS patching.

## Recommendation

**Proceed to TE-1b on the FX705DD as a proof**, in order WS-A -> WS-B -> WS-C -> WS-D -> WS-E.
WS-B and WS-C can run in parallel now (founder extracts vBIOS while CTO writes the rom-file CR).
WS-A (memtest + clean USB) gates the bare-metal steps. Expected probability of a full GPU proof on
this box: **~60%** (clean IOMMU + FLR already in hand; residual risk is vBIOS-patch + the 6 GB/RAM
reliability flag). A miss is not a project failure — it routes GPU validation to TE-2 while the
FX705DD stays the proven non-GPU vehicle.
