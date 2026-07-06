# TE-2 Host Qualification — Lab Procedure (RTX 4050 Laptop)

Lead Validation Engineer runbook. Objective: decide **GREEN / YELLOW / RED** on "can this
laptop be the GPU-passthrough validation platform?" — **safely, non-destructively, evidence-based.**
This is a *test*, not an install. Nothing is written to the laptop's disk at any point.

PRINT THIS. Tick every box. Save every artifact into `TE2_Qualification/`.

---

## Safety contract (read first)
- **Live USB only** — Ubuntu runs entirely from the USB stick in RAM. The friend's Windows,
  files, and disk are never touched.
- **BIOS changes are reversible** — you photograph each setting *before* changing it and restore
  it afterward.
- **GPU-Z is read-only** — saving the vBIOS does not modify the card.
- **Friend present + consenting** for BIOS entry + live-USB boot.
- If anything feels wrong: remove the USB, power off, restore BIOS from your photos, reboot to
  Windows. Section "Rollback" makes this exact.

---

## Phase overview

| Phase | Goal | Time | Where | Decisive? |
|---|---|---|---|---|
| 0 Information collection | Identify model/CPU/RAM/GPU | 5 min | Windows | no |
| 1 Windows inspection | Confirm dGPU + iGPU + driver + MUX/Optimus | 5 min | Windows | no |
| 2 GPU-Z + vBIOS extraction | **Save the vBIOS `.rom`** | 10 min | Windows | **YES** |
| 3 BIOS configuration | Enable VT-d/IOMMU + SVM; Secure Boot off | 10 min | BIOS | gate |
| 4 Live USB preparation | Make the Ubuntu 24.04 USB | 25 min | **home, beforehand** | no |
| 5 Linux boot | Boot live USB with IOMMU kernel args | 10 min | Linux | gate |
| 6 Hardware qualification | IOMMU group, reset, audio, ROM BAR, iGPU | 15 min | Linux | **YES** |
| 7 VFIO readiness | Bind dGPU to vfio-pci and release | 15 min | Linux | **YES** |
| 8 Final verdict | Collate evidence → GREEN/YELLOW/RED | 10 min | desk | — |

**Total: ~1.5 hours at the friend's house** (+ ~25 min USB prep at home beforehand).

---

## PHASE 0 — Information collection  (Windows, 5 min)
**Goal:** record exactly what hardware we're testing.
**Do:** press `Win+R` → type `msinfo32` → Enter. Note: *System Model*, *Processor*, *Installed
Physical Memory (RAM)*, *BIOS Mode* (want **UEFI**), *Secure Boot State*.
**Also:** `Win+R` → `dxdiag` → "Display" tabs → note the iGPU (Intel/AMD) and the NVIDIA RTX 4050.
**Save:** screenshot `TE2_Qualification/00_msinfo32.png`, `00_dxdiag_display.png`. Type the key
facts into `00_system_info.txt`.
**Success:** model + CPU (Intel→VT-d / AMD→AMD-Vi) + RAM (≥16 GB ideal) + both GPUs recorded,
BIOS Mode = UEFI.
**Failure:** BIOS Mode = Legacy/CSM (note it — UEFI needed). RAM < 12 GB (tight; note it).

## PHASE 1 — Windows inspection  (Windows, 5 min)
**Goal:** confirm the iGPU can drive the display and check Optimus/MUX.
**Do:** right-click Start → *Device Manager* → expand *Display adapters*. You should see **two**
entries: the iGPU (Intel/AMD) **and** NVIDIA RTX 4050 Laptop GPU. Open NVIDIA Control Panel /
NVIDIA App → look for a "Display GPU activity / GPU mode / Advanced Optimus" toggle; note whether
a **MUX** exists and what mode it's in.
**Save:** `01_device_manager.png`, `01_nvidia_mux_mode.png` (if present).
**Success:** both GPUs present; NVIDIA driver healthy (no yellow ⚠).
**Failure:** only the NVIDIA GPU shows as a display adapter (no usable iGPU path) → host-display
risk, flag for the verdict.

## PHASE 2 — GPU-Z + vBIOS extraction  (Windows, 10 min) — **MOST IMPORTANT**
**Goal:** obtain a usable vBIOS file. This is the single check most likely to decide the verdict.
**Do:**
1. Download GPU-Z: https://www.techpowerup.com/gpuz/ → "GPU-Z" (no install needed; run the .exe).
2. In GPU-Z top-left, the *card dropdown* (bottom) → select **NVIDIA GeForce RTX 4050 Laptop GPU**.
3. Find **"BIOS Version"** row → click the small **chip icon with a green ▼ arrow** beside it →
   **"Save to file…"** → save as `TE2_Qualification/02_rtx4050.rom`.
4. Screenshot the GPU-Z **Graphics Card** tab (`02_gpuz_main.png`) and **Advanced → NVIDIA BIOS**
   (`02_gpuz_advanced.png`).
**Expected (good):** a `~512 KB–1 MB` `.rom` file is written, no error.
**Save:** `02_rtx4050.rom`, `02_gpuz_main.png`, `02_gpuz_advanced.png`.
**Success:** `.rom` saved, non-zero size.
**Failure:** the save icon is greyed out, or errors ("not available on this GPU"). **This is a
strong RED predictor** (same failure family as the GTX 1050). Record the exact error screenshot.

## PHASE 3 — BIOS configuration  (BIOS, 10 min, reversible)
**Goal:** enable virtualization + IOMMU so Linux can do passthrough.
**Do:** restart → tap the BIOS key on the vendor logo (ASUS/Acer `F2` or `Del`; Lenovo `F2`/`Fn+F2`
or Novo button; HP `Esc`→`F10`; MSI `Del`). **Before changing anything, photograph each screen you
touch** (`03_bios_before_*.jpg`). Set, if present:
- Intel: **VT-x / Virtualization Technology = Enabled**, **VT-d = Enabled**.
- AMD: **SVM Mode = Enabled**, **IOMMU / AMD-Vi = Enabled** (often under *Advanced* or *AMD CBS*).
- **Secure Boot = Disabled** (and *Fast Boot = Disabled* so the USB shows in the boot menu).
- Confirm **UEFI** boot mode.
Save & Exit (usually `F10`). **Photograph each screen again after** (`03_bios_after_*.jpg`).
**Success:** the toggles exist and are set; settings saved.
**Failure:** **no VT-d / IOMMU / AMD-Vi option anywhere** → note it; Phase 6 will tell us whether a
kernel flag can still force it; if not → RED.

## PHASE 4 — Live USB preparation  (HOME, beforehand, 25 min)
**Goal:** a bootable Ubuntu 24.04 USB. **Do this at home** — it needs a 6 GB download.
**Do:**
1. Download Ubuntu **24.04.x Desktop** ISO: https://ubuntu.com/download/desktop (LTS).
2. Download **Rufus**: https://rufus.ie (portable .exe).
3. Insert a **≥8 GB USB stick (WILL BE ERASED — use a spare)**.
4. Rufus → *Device* = the USB → *Boot selection* = the Ubuntu ISO → *Partition scheme* = **GPT**,
   *Target* = **UEFI** → **START** → if asked, "Write in **ISO Image mode**". Wait for "READY".
**Save:** note the USB is ready in `04_usb_ready.txt`.
**Success:** Rufus says READY; the USB shows an "Ubuntu" volume.
**Failure:** write error → try a different USB port/stick, or use balenaEtcher (etcher.balena.io).

## PHASE 5 — Linux boot  (Linux, 10 min)
**Goal:** boot the live environment with IOMMU enabled, GPU free of nouveau.
**Do:**
1. Insert the USB. Power on, tap the one-time **boot menu** key (ASUS/MSI `Esc`/`F8`; Lenovo
   `F12`; HP `F9`; Acer `F12`). Pick the entry starting **`UEFI: <USB>`**.
2. At the purple **GRUB** menu, highlight **"Try or Install Ubuntu"**, press **`e`**.
3. Find the line starting `linux` … ending in `quiet splash ---`. With arrow keys, place the
   cursor right before `---` and type a space then:
   `amd_iommu=on intel_iommu=on iommu=pt modprobe.blacklist=nouveau`
4. Press **`Ctrl+X`** (or `F10`) to boot. Choose **"Try Ubuntu"** (NOT Install).
5. Connect Wi-Fi (top-right) — needed for Phase 7 package installs.
**Save:** photo of the edited GRUB line `05_grub_cmdline.jpg`.
**Success:** Ubuntu desktop loads; `Files`/terminal usable.
**Failure:** black screen → reboot, repeat without `modprobe.blacklist=nouveau`; if still failing,
try `nomodeset` added — note which combination booted.

## PHASE 6 — Hardware qualification  (Linux, 15 min) — **DECISIVE**
**Goal:** the three make-or-break facts: IOMMU group cleanliness, reset, vBIOS-on-bus.
**Do:** open **Terminal** (`Ctrl+Alt+T`). Run the report block from
`ops/te2/TE2-HOST-QUALIFICATION.md` §4 (I will paste it to you live, one block). It writes
`~/te2-report.txt`.
**Then also capture raw evidence:**
```
mkdir -p ~/TE2_Qualification
cp ~/te2-report.txt ~/TE2_Qualification/06_te2-report.txt
lspci -nnk            > ~/TE2_Qualification/06_lspci.txt
for d in /sys/kernel/iommu_groups/*/devices/*; do \
  echo "group $(basename $(dirname $(dirname $d))): $(lspci -nns $(basename $d))"; \
done | sort -h > ~/TE2_Qualification/06_iommu_groups.txt
sudo dmesg          > ~/TE2_Qualification/07_dmesg.txt
```
**Save:** the four files above.
**Success:** IOMMU groups > 0; dGPU group = **only GPU + its audio (+ a PCI bridge)**;
`reset_method` = `flr` (or `bus`); a non-NVIDIA iGPU present for host display.
**Failure (→ RED):** group contains foreign devices (iGPU/NVMe/USB/Wi-Fi) — ACS override is
**forbidden (H1)**; or IOMMU groups = 0 even with the kernel flags; or no reset node.

## PHASE 7 — VFIO readiness  (Linux, 15 min) — **DECISIVE**
**Goal:** prove the dGPU can actually be handed to `vfio-pci` and released (the bind the agent
gates on).
**Do (Terminal):**
```
GPU=$(lspci -Dnn | grep -iE 'VGA|3D controller' | grep -i nvidia | awk '{print $1}' | head -1)
AUD=$(lspci -Dnn | grep -i nvidia | grep -i audio | awk '{print $1}' | head -1)
echo "GPU=$GPU AUD=$AUD"
sudo modprobe vfio-pci
# Detach from whatever holds them (nouveau is blacklisted, so likely 'no driver'):
for d in "$GPU" "$AUD"; do echo "$d" | sudo tee /sys/bus/pci/devices/$d/driver/unbind 2>/dev/null; done
# Bind to vfio-pci by overriding the driver:
for d in "$GPU" "$AUD"; do echo vfio-pci | sudo tee /sys/bus/pci/devices/$d/driver_override; \
  echo "$d" | sudo tee /sys/bus/pci/drivers/vfio-pci/bind; done
lspci -nnks "$GPU"   # expect: "Kernel driver in use: vfio-pci"
lspci -nnks "$AUD"
```
Capture: `lspci -nnk | sudo tee ~/TE2_Qualification/07_vfio_bind.txt` and
`journalctl -k -b > ~/TE2_Qualification/07_journalctl.txt`.
**Success:** both functions show **`Kernel driver in use: vfio-pci`**.
**Failure:** bind errors / device busy (display still on the dGPU) → note it; if it can't be freed,
that's a host-display/muxless problem (YELLOW→RED depending on cause).

## PHASE 8 — Final verdict  (desk, 10 min)
**Goal:** collate `TE2_Qualification/` and classify on **evidence only**.
Apply the decision matrix (below). Copy the whole folder off the laptop (USB data area, email, or
cloud). Then run **Rollback**.

---

## Decision matrix (evidence-based; pick exactly one)
- **GREEN** — IOMMU active + **clean dGPU group** + **reset (flr/bus)** + iGPU host-display +
  **vBIOS in hand** (GPU-Z `.rom` saved, OR ROM-BAR `55aa`) + **vfio-pci bind succeeded**.
  → real TE-2 candidate; next session = guest-boot proof to `nvidia-smi`.
- **YELLOW** — clean group + reset + vfio bind OK, **but vBIOS only via GPU-Z (unverified in a
  guest)** or display-routing uncertainty. → one more experiment: a real passthrough boot using
  the `.rom` as `rom_file`; `nvidia-smi` ⇒ GREEN, Code 43 ⇒ RED.
- **RED** — dirty IOMMU group, or no IOMMU activation, or no reset, or no obtainable vBIOS by any
  method, or the dGPU can't be released from the display.

## If RED → cheapest alternative (do not stop at RED)
Pivot to a **used desktop + used desktop GeForce** (desktop cards have a readable ROM BAR and a
real display output — the laptop vBIOS problem disappears): used iGPU desktop (Intel non-F i5
8th/9th gen or Ryzen + B450) ≈ ₹12–18k + used **GTX 1060 6GB / 1650** ≈ ₹5–9k. ~₹20–28k, ~85–90%
success, becomes the permanent rig. (Full rationale in the prior TE-2 strategy.)

---

## Required software downloads (get at home)
| Tool | Where | Size | For |
|---|---|---|---|
| GPU-Z | techpowerup.com/gpuz | ~8 MB | Phase 2 vBIOS save |
| Ubuntu 24.04 Desktop ISO | ubuntu.com/download/desktop | ~6 GB | live USB |
| Rufus | rufus.ie | ~1.5 MB | flash USB |

## Bring to your friend's house
- [ ] **Pre-flashed Ubuntu USB** (made at home, Phase 4) — ≥8 GB.
- [ ] A **2nd USB stick** (or use the Ubuntu USB's data area / email) to carry `TE2_Qualification/` home.
- [ ] **Laptop charger** (long boots + tests drain battery; plug in throughout).
- [ ] **Phone** for BIOS photos.
- [ ] This **printed checklist** + pen.
- [ ] (Optional) wired USB mouse.
- [ ] The **friend**, present and consenting.

## Rollback — return the laptop EXACTLY as found
1. Remove the Ubuntu USB. Power off.
2. Enter BIOS → restore every setting to your `03_bios_before_*.jpg` photos — **especially set
   Secure Boot back to its original state** (re-enable if it was on). VT-d/IOMMU/SVM may be left
   as-is or reverted; restore to match the photos to be safe. Save & Exit.
3. Boot into Windows; confirm it loads normally and Device Manager shows the RTX 4050 with no ⚠.
4. (Optional) delete GPU-Z.exe. Nothing else was installed; no disk/partition/driver changes were
   made. The laptop is byte-for-byte as it was.
```
```
