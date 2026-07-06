# TE-2 Host Qualification Checklist — friend's RTX 4050 Laptop

Purpose: decide **GREEN / YELLOW / RED** on "can this laptop prove GPU passthrough
(host GPU → vfio → guest VM → `lspci` → driver → `nvidia-smi`) on the real NodeHive stack?"
**Do not assume it works.** This mirrors the B3 procedure; the RTX 4050 has better *reset*
than the GTX 1050 but the **same muxless-laptop vBIOS / IOMMU-grouping risk that already
forced a CONDITIONAL/RED last time.**

NON-DESTRUCTIVE: live USB only (no install, no reflash), reversible BIOS toggles. Get the
friend's explicit OK for (a) entering BIOS and toggling IOMMU/virtualization, (b) booting a
live USB. Nothing here touches their Windows install or disks.

The single decisive unknown is the **vBIOS**. Reset (FLR) and IOMMU are checkable in minutes;
the vBIOS is the one that needs the Windows GPU-Z pre-step + may still fail.

---

## 1. Exact information required

| # | Dimension | What we must know | Why it gates TE-2 |
|---|---|---|---|
| A | Laptop model + CPU | exact model; Intel (VT-d) or AMD (AMD-Vi); has iGPU | iGPU must drive the host display so the dGPU is free for vfio; some laptop BIOSes hide the IOMMU toggle |
| B | RAM | total GB | ≥16 GB comfortable; guest needs 2–4 GB |
| C | BIOS IOMMU/VT-d/SVM toggle | present? enableable? | no IOMMU = no passthrough, full stop |
| D | IOMMU isolation | the dGPU's IOMMU group contents | group must contain ONLY GPU + its audio (+ a PCI bridge). Foreign devices ⇒ needs ACS override ⇒ **forbidden (H1)** ⇒ RED |
| E | GPU reset capability | `reset` node + `reset_method` (flr/bus) | needed to reuse the GPU across instances; Ada usually FLR |
| F | GPU audio function | the `xx:xx.1` HD-audio function exists | the domain template passes GPU+audio as one multifunction device (`domain.xml.tmpl`) |
| G | MUX vs muxless | Advanced Optimus MUX, or muxless | affects display routing + whether the dGPU is ever bound to the panel |
| H | Host display routing | can the panel run off the iGPU with the dGPU idle/unbound? | the dGPU must be releasable to vfio-pci |
| I | vBIOS accessibility | ROM BAR readable (`55aa`)? else GPU-Z/ACPI dump obtainable? | guest NVIDIA driver needs the vBIOS to init; **the GTX 1050 killer** |
| J | VFIO compatibility | `vfio-pci` loads; dGPU bindable | the bind path the installer gates on (`preflight.go:50`) |

---

## 2. Windows pre-checks (5 min, before the USB — non-destructive)

1. **Model/CPU/RAM:** `Settings → System → About` (or `msinfo32`). Note Intel vs AMD + iGPU.
2. **MUX/Optimus:** NVIDIA App / GeForce Experience → look for a "Display / GPU mode / Advanced Optimus" toggle. Record whether a MUX exists.
3. **vBIOS dump (CRITICAL):** install **GPU-Z** (techpowerup.com) → main tab → click the little **chip/▼ icon next to "BIOS Version"** → **"Save to file"** → keep `rtx4050.rom`. *This is the most reliable laptop vBIOS extraction and the one that, if it works, turns the biggest RED risk into a usable `rom_file`.* If GPU-Z greys this out or errors → that's a strong RED signal (matches the GTX 1050).

## 3. BIOS settings (reversible; friend's consent)

- **Virtualization:** Intel **VT-x + VT-d** ON / AMD **SVM + IOMMU (AMD-Vi)** ON. (May be under "Advanced", "CPU Configuration", or "AMD CBS". If there is no IOMMU/VT-d entry at all → likely RED for AMD unless `amd_iommu=on` forces it; Intel needs the VT-d toggle.)
- **Secure Boot:** OFF (so the live USB + nouveau blacklist boot cleanly).
- Boot mode **UEFI**. Save & exit. (All reversible afterward.)

## 4. Live-USB run — the decisive report

Boot Ubuntu 24.04 live USB ("Try Ubuntu", do **not** install). At GRUB press `e` and append to the
`linux` line: **`amd_iommu=on intel_iommu=on iommu=pt modprobe.blacklist=nouveau`** then Ctrl-X
(blacklisting nouveau leaves the dGPU free so the ROM-BAR read isn't blocked). Open Terminal, paste:

```bash
OUT=~/te2-report.txt
{
echo "=== TE-2 qualification  $(date)  $(. /etc/os-release; echo $PRETTY_NAME) ==="
echo "--- 0. CPU / virtualization ---"; lscpu | grep -iE 'model name|Virtualization'
echo "--- 1. NVIDIA dGPU + PCI address ---"
GPU=$(lspci -Dnn | grep -iE 'VGA|3D controller' | grep -i nvidia | awk '{print $1}' | head -1)
echo "GPU=$GPU"; lspci -nnks "$GPU"
echo "--- 1b. iGPU present for host display? (want a non-NVIDIA VGA/Display) ---"
lspci -Dnn | grep -iE 'VGA|Display' | grep -iv nvidia
echo "--- 2. IOMMU active? (groups count, must be > 0) ---"; ls /sys/kernel/iommu_groups 2>/dev/null | wc -l
echo "--- 3. DECISIVE: GPU IOMMU group contents (want ONLY GPU + its audio [+ a PCI bridge]) ---"
G=$(basename "$(readlink -f /sys/bus/pci/devices/$GPU/iommu_group 2>/dev/null)"); echo "group=$G"
for d in /sys/kernel/iommu_groups/$G/devices/*; do lspci -nns "$(basename "$d")"; done
echo "--- 4. GPU audio function present? ---"; lspci -Dnn | grep -i nvidia | grep -i audio
echo "--- 5. Reset capability (want flr or bus) ---"
ls -l /sys/bus/pci/devices/$GPU/reset 2>&1
echo -n "reset_method: "; cat /sys/bus/pci/devices/$GPU/reset_method 2>/dev/null; echo
echo "--- 6. DECISIVE: vBIOS via ROM BAR? (expect '55aa'; laptops usually FAIL) ---"
echo 1 | sudo tee /sys/bus/pci/devices/$GPU/rom >/dev/null 2>&1
sudo dd if=/sys/bus/pci/devices/$GPU/rom of=/tmp/vbios.rom bs=64k count=1 2>/dev/null
echo 0 | sudo tee /sys/bus/pci/devices/$GPU/rom >/dev/null 2>&1
ls -l /tmp/vbios.rom 2>&1; echo -n "signature: "; sudo head -c 2 /tmp/vbios.rom 2>/dev/null | xxd
echo "--- 7. MUX / Optimus hint ---"
cat /sys/kernel/debug/vgaswitcheroo/switch 2>/dev/null || echo "no vgaswitcheroo (typical modern muxless / Advanced Optimus)"
echo "--- 8. vfio-pci available? ---"; sudo modprobe vfio-pci && lsmod | grep vfio
echo "=== END ==="
} 2>&1 | tee "$OUT"
echo; echo "Send back $OUT (+ the GPU-Z rtx4050.rom from Windows)."
```

---

## 5. Pass / fail criteria

| Check | PASS | FAIL |
|---|---|---|
| 2. IOMMU active | groups count > 0 | `0` even with `amd_iommu=on`/VT-d ⇒ **RED** |
| 3. IOMMU group (DECISIVE) | only dGPU + its audio (+ a PCI bridge) | any foreign device (iGPU/NVMe/USB/NIC/Wi-Fi) ⇒ ACS override needed ⇒ **RED (H1)** |
| 4. Audio function | NVIDIA HD-audio `xx:xx.1` present | absent ⇒ template needs adjustment; YELLOW |
| 5. Reset | `reset_method` = `flr` (or `bus`) + reset node | no reset ⇒ one-shot only ⇒ YELLOW/RED |
| 6. vBIOS ROM BAR | `55aa` signature | empty / I/O error ⇒ **must** rely on GPU-Z/ACPI dump (Step 2) |
| 1b. iGPU host display | a non-NVIDIA VGA/Display present | none ⇒ can't free the dGPU ⇒ RED |
| 8. vfio-pci | module loads | n/a (always loads on 24.04) |
| Step 2 GPU-Z dump | `rtx4050.rom` saved, ~512KB–1MB, starts `55aa` | greyed/errored ⇒ vBIOS likely unobtainable ⇒ RED |

---

## 6. Final classification rubric

- **GREEN — likely TE-2 candidate:** IOMMU active + **clean group** + **reset (flr/bus)** + iGPU drives host display + **a vBIOS in hand** (ROM BAR `55aa` *or* a valid GPU-Z/ACPI `rtx4050.rom`). Proceed to the actual guest-boot proof (vfio bind → `<hostdev>` with `rom_file` → `nvidia-smi`).
- **YELLOW — uncertain, requires the live guest test:** clean group + reset OK, **but vBIOS only via GPU-Z/ACPI (unverified in a guest)** or MUX/display-routing uncertainty. Most laptops land here. Resolution = one real passthrough boot using the extracted `rom_file`; `nvidia-smi` success promotes to GREEN, Code 43 / black-screen demotes to RED.
- **RED — unsuitable:** dirty IOMMU group (foreign devices) **or** no IOMMU toggle/activation **or** no reset **or** no obtainable vBIOS by any method (the GTX 1050 outcome) **or** no usable iGPU host-display path.

**Default expectation before data: YELLOW**, with a real chance of RED on the vBIOS — the RTX 4050's gain over the GTX 1050 is reset reliability, *not* the laptop vBIOS problem, which is unchanged.
