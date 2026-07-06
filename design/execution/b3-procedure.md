# B3 — FX705DD GPU-passthrough feasibility procedure (decision, not implementation)

Date: 2026-06-13. Owner: CTO (procedure) + founder (execution). Goal: the shortest path to a
definitive **PASS / CONDITIONAL PASS / FAIL** on "can the FX705DD do GPU passthrough?" Reviewed:
`gpu-feasibility-check.sh`, TE-1 execution plan, te1b-readiness-review.md. No TE-1b implementation.

The decision rests on three Linux-only facts: **(1) IOMMU group cleanliness, (2) vBIOS
readability, (3) reset support.** Everything else is already known (below). WSL2 cannot answer
these — they need a bare-metal Linux boot.

---

## Step 0 — Windows recon (DONE, definitive)

**Objective.** Resolve what Windows can show without a Linux boot.
**Result (from this machine = the FX705DD):**
- GPU: **NVIDIA GTX 1050 (GP107M, 10DE:1C91)** at `0000:01:00.0`, active.
- **HD-audio function present** (10DE:0FB9) at `0000:01:00.1` → the GPU has the **two PCI
  functions** the 2-hostdev template needs. (Unknown #4 RESOLVED ✓ — no single-function code gap.)
- iGPU: **AMD Vega 8 (1002:15D8)** present → host can render on the iGPU (D1 topology ✓).
- Upstream: GPU+audio are behind a **dedicated AMD PCIe Root Port `0000:00:01.1`** (1022:15D3).
  Favorable for a clean group; ACS isolation TBD in Linux.
**Interpretation.** 2 of 5 hardware unknowns resolved favorably; topology favorable. Proceed to
the Linux checks for the 3 decisive unknowns.

## Step 1 — BIOS configuration

**Objective.** Enable the firmware features passthrough requires.
**Actions (BIOS/UEFI setup, no shell):**
- Enable **SVM** (AMD-V) and **IOMMU / AMD-Vi** (may be "IOMMU", "AMD-Vi", or auto with SVM).
- Set boot mode **UEFI** (not Legacy/CSM); disable **Secure Boot**.
**Expected.** IOMMU + SVM enabled, UEFI mode, Secure Boot off.
**Failure modes.** No IOMMU option in BIOS → many laptop BIOSes hide it; check "Advanced"/
"North Bridge". If truly absent → **FAIL** (no passthrough without IOMMU).
**Interpretation.** No IOMMU toggle and no groups in Step 3 → hard FAIL.

## Step 2 — Boot Ubuntu 24.04 live USB

**Objective.** Get a bare-metal Linux view of the hardware (non-destructive; Windows untouched).
**Commands.** Flash Ubuntu 24.04.x Desktop to USB (Rufus, GPT/UEFI); boot it; choose **Try Ubuntu**.
Open a terminal. Get the repo's script onto the box (the USB, or `git clone`, or retype it).
**Expected.** Live desktop; `lspci | grep -i nvidia` shows the GTX 1050 + its audio.
**Failure modes.** dGPU absent from `lspci` → BIOS power-gated it (Optimus) → **FAIL** (can't pass a hidden device).
**Interpretation.** Both `01:00.0` (VGA) and `01:00.1` (Audio) visible → continue.

## Step 3 — IOMMU group cleanliness (DECISIVE #1)

**Objective.** Confirm the GPU + audio are isolated in their own IOMMU group (no foreign endpoints).
**Commands.**
```
ls /sys/kernel/iommu_groups | wc -l                      # >0 means IOMMU active
G=$(basename $(readlink -f /sys/bus/pci/devices/0000:01:00.0/iommu_group))
echo "GPU is in IOMMU group $G:"
for d in /sys/kernel/iommu_groups/$G/devices/*; do lspci -nns "$(basename "$d")"; done
```
(Or run `sudo bash gpu-feasibility-check.sh` and read section "4. IOMMU GROUPS".)
**Expected (PASS).** Group $G contains ONLY:
```
01:00.0 NVIDIA GP107M [GeForce GTX 1050]
01:00.1 NVIDIA GP107GL High Definition Audio
```
…optionally plus the root port `00:01.1` (a bridge, acceptable) — **and nothing else**.
**Failure modes.**
- `wc -l` = 0 → IOMMU not active → back to Step 1.
- Group also contains **other endpoints** (the Vega iGPU, NVMe, USB, Ethernet, Wi-Fi) → the AMD
  root port lacks ACS isolation. **No ACS-override is permitted** (H1, disqualifying).
**Interpretation.** Clean group (GPU+audio [+bridge]) → **PASS this check.** Foreign endpoints in
the group → **FAIL** (the laptop cannot isolate the GPU).

## Step 4 — vBIOS readability (DECISIVE #2)

**Objective.** Can the GPU's vBIOS be read? The guest NVIDIA driver needs it to init the card.
**Commands.**
```
cd /tmp
echo 1 | sudo tee /sys/bus/pci/devices/0000:01:00.0/rom >/dev/null
sudo dd if=/sys/bus/pci/devices/0000:01:00.0/rom of=vbios.rom bs=64k count=1 2>/dev/null
echo 0 | sudo tee /sys/bus/pci/devices/0000:01:00.0/rom >/dev/null
ls -l vbios.rom; head -c 2 vbios.rom | xxd    # expect '55 aa' (valid ROM signature)
```
**Expected (PASS).** `vbios.rom` non-empty and starts with `55aa`.
**Failure modes.** Empty/zero-byte read, or no `rom` file → laptop vBIOS lives in ACPI (`_ROM`),
not device-readable (the feasibility script warns this is "expected on laptops").
**Interpretation.** Readable `55aa` ROM → **PASS** (guest can init normally). Not readable →
**CONDITIONAL** — passthrough likely needs an extracted+patched vBIOS supplied via `<rom file>`
(a code gap + an extraction step; success not guaranteed, especially muxless laptops).

## Step 5 — Reset support (DECISIVE #3)

**Objective.** Can the GPU reset for reuse after a VM stops (no host reboot needed)?
**Commands.**
```
ls -l /sys/bus/pci/devices/0000:01:00.0/reset 2>&1            # presence = a reset method exists
cat /sys/bus/pci/devices/0000:01:00.0/reset_method 2>/dev/null # e.g. 'flr bus' (FLR preferred)
```
**Expected (PASS).** A `reset` node exists and `reset_method` lists `flr` (or `bus`).
**Failure modes.** No `reset` node / `reset_method` empty → the consumer "reset bug": the GPU
can't reset, so the 2nd CREATE on it fails until a host reboot.
**Interpretation.** FLR/bus reset present → **PASS.** No reset → **CONDITIONAL** (single-shot
per boot; fails the ×3 reset-soundness gate; acceptable only for a one-off TE-1b proof, not V1 reuse).

## Step 6 — (confirmatory) vfio-pci can claim the GPU

**Objective.** Sanity that the device can be bound to vfio-pci (full bind is TE-1b host prep).
**Commands.**
```
sudo modprobe vfio-pci && lsmod | grep vfio    # module loads
```
**Expected.** `vfio_pci` loads. (Actual bind = unbind nouveau + `vfio-pci.ids=10de:1c91,10de:0fb9`
at boot — done in TE-1b host prep, not B3.)
**Interpretation.** Loads → no blocker here; binding is a config step later.

---

## Verdict criteria (apply to the Step 3–5 results)

| IOMMU group (3) | vBIOS (4) | Reset (5) | **Verdict** |
|---|---|---|---|
| Clean | Readable `55aa` | FLR/bus | **PASS** — viable GPU host; proceed to TE-1b host prep on the laptop |
| Clean | Not readable | FLR/bus | **CONDITIONAL** — viable only with vBIOS extraction + `<rom file>` support (code gap); moderate risk |
| Clean | Readable | No reset | **CONDITIONAL** — one-shot TE-1b proof possible; fails V1 reuse (reset ×3) |
| **Dirty (foreign endpoints)** | — | — | **FAIL** — cannot isolate the GPU (no ACS override); route TE-1b GPU validation to TE-2 |
| No IOMMU at all | — | — | **FAIL** — re-check BIOS (Step 1); if unsupported, FAIL |

---

## PRELIMINARY VERDICT (pending the live-USB run): **CONDITIONAL PASS**

**Technical justification.** Windows-side evidence is favorable and removes two stoppers: the GPU
exposes the required **GPU+audio two-function pair** (`01:00.0`/`01:00.1`), and it sits behind a
**dedicated PCIe root port** (`00:01.1`) with a **separate iGPU** for the host — the topology that
*can* yield a clean IOMMU group. The decision now turns entirely on the three Linux-only checks,
of which the **IOMMU group is the gating one**: AMD Picasso (Ryzen 3550H) GPP-bridge ACS behavior
is the documented unknown and the most likely failure point for a laptop. vBIOS-in-ACPI (very
common on laptops) would downgrade to CONDITIONAL, not FAIL, but adds real risk/work.

This is the **shortest path**: one BIOS change + one live-USB boot + `gpu-feasibility-check.sh`
(or Steps 3–5 manually) produces `gpu-report.txt`, which maps mechanically to the table above.

**Recommended next action:** founder runs Steps 1–5 (≈ 1 afternoon, non-destructive) and returns
`gpu-report.txt`; the final PASS/CONDITIONAL/FAIL is then mechanical. Estimated outcome
distribution: **~45% PASS, ~30% CONDITIONAL (vBIOS/reset), ~25% FAIL (dirty IOMMU group).** A FAIL
is not a project failure — it routes GPU validation to TE-2 (a real RTX host, ~75–85% expected),
with the FX705DD remaining the proven non-GPU vehicle.
