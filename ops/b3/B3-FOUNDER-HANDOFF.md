# B3 — Founder handoff (FX705DD GPU-passthrough feasibility)

Prepared from Windows on 2026-06-15. Everything that could be done from Windows is done.
Your remaining part: **one elevated click (write the USB) → BIOS → boot → paste one command block → send back `b3-report.txt`.**

---

## What is already done (Windows side, by the agent)

| ✓ | Item | Evidence |
|---|------|----------|
| ✓ | USB identified safely | Disk 2 = `\\.\PhysicalDrive2`, **SanDisk 3.2Gen1, 57 GB, USB, Healthy** (drive E:). System disk (NVMe) and 1 TB HDD explicitly excluded. |
| ✓ | Ubuntu ISO obtained | `D:\ubuntu-24.04.4-desktop-amd64.iso` (24.04 LTS Desktop, latest point release) |
| ✓ | Checksum source | Official `SHA256 = 3a4c9877b483ab46d7c3fbe165a0db275e1ae3cfe56a5657e5a47c2f99a99d1e` (from releases.ubuntu.com) |
| ✓ | Firmware mode | **UEFI** (good — required for passthrough) |
| ✓ | Virtualization (SVM) | **Enabled** (`VirtualizationFirmwareEnabled = True`; also proven by running KVM in WSL2) |
| ✓ | Write tooling | `ops\b3\write-ubuntu-usb.ps1` — self-verifies the checksum, refuses any non-SanDisk / system disk |
| — | Secure Boot state | Could not read without elevation → **check/disable in BIOS** (Step 2) |
| — | IOMMU / AMD-Vi enabled | A BIOS setting; **B3 verifies this live** (Step 4, command block) |

Why you must do the write: writing a raw disk needs Administrator, and UAC elevation is interactive — the agent cannot click it. The script makes it a single safe action.

---

## Step 1 — Write the Ubuntu USB  *(DESTRUCTIVE: erases the SanDisk; you authorized this)*

1. Plug in **only** the SanDisk (unplug any other USB sticks so the script's "exactly one USB" guard is unambiguous).
2. Open the folder `D:\NodeHive\ops\b3\`, **right-click `write-ubuntu-usb.ps1` → "Run with PowerShell"**, accept the UAC prompt.
   - Or, from an **elevated** PowerShell: `powershell -ExecutionPolicy Bypass -File D:\NodeHive\ops\b3\write-ubuntu-usb.ps1`
3. Expected output: `checksum matches…`, `Target -> Disk 2: … SanDisk … 57 GB`, a write progress %, then `DONE`. It refuses to run if the target isn't the removable SanDisk.

**Fallback (if the script reports a write problem):** install **Rufus** (rufus.ie), pick the SanDisk + the ISO at `D:\ubuntu-24.04.4-desktop-amd64.iso`, partition scheme **GPT / target UEFI**, write in **DD Image mode** if prompted.

---

## Step 2 — BIOS settings (ASUS TUF FX705DD)

Power on and **tap `F2`** to enter BIOS (hold from a cold start if it boots too fast). Set:

- **Advanced → SVM Mode → Enabled** (likely already on).
- **Advanced → IOMMU / AMD-Vi → Enabled** (may be named "IOMMU", under "AMD CBS", or only "Auto"; enable if present — if there is no toggle, the boot-time fallback in Step 4 covers it).
- **Boot → Secure Boot → Disabled** (and **Fast Boot → Disabled** so the USB shows in the menu).
- Confirm boot mode is **UEFI** (not CSM/Legacy) — it already is.
- **Save & Exit (`F10`)**.

This step is **non-destructive to Windows** — it only changes firmware toggles and boots a live USB. Your Windows install and disks are untouched.

---

## Step 3 — Boot the live USB

1. Power on and **hold `Esc`** (or tap `F8`) to open the one-time boot menu.
2. Choose the entry that starts with **`UEFI: SanDisk…`** (pick the **UEFI** one, not a non-UEFI duplicate).
3. At the GRUB menu choose **"Try or Install Ubuntu"**, then in the desktop click **"Try Ubuntu"** (do **not** install).
4. Open **Terminal** (Files/activities → search "Terminal").

---

## Step 4 — Run the B3 checks (copy-paste this whole block)

Paste this single block into the Ubuntu terminal. It writes everything to `~/b3-report.txt`.

```bash
GPU=0000:01:00.0; AUD=0000:01:00.1; OUT=~/b3-report.txt
{
echo "=== B3 report  $(date)  $(. /etc/os-release; echo $PRETTY_NAME) ==="
echo "--- 0. NVIDIA present? ---"; lspci -nnk | grep -iA3 nvidia
echo "--- 1. IOMMU active? (groups count) ---"; ls /sys/kernel/iommu_groups | wc -l
if [ "$(ls /sys/kernel/iommu_groups 2>/dev/null | wc -l)" = "0" ]; then
  echo "!! IOMMU INACTIVE — reboot, at GRUB press 'e', add  amd_iommu=on iommu=pt  to the 'linux' line, Ctrl-X, rerun."
fi
echo "--- 2. GPU IOMMU group contents (DECISIVE #1: must be ONLY 01:00.0 + 01:00.1 [+ a bridge]) ---"
G=$(basename "$(readlink -f /sys/bus/pci/devices/$GPU/iommu_group)" 2>/dev/null); echo "group=$G"
for d in /sys/kernel/iommu_groups/$G/devices/*; do lspci -nns "$(basename "$d")"; done
echo "--- 3. vBIOS readable? (DECISIVE #2: expect '55aa') ---"
cd /tmp; echo 1 | sudo tee /sys/bus/pci/devices/$GPU/rom >/dev/null 2>&1
sudo dd if=/sys/bus/pci/devices/$GPU/rom of=/tmp/vbios.rom bs=64k count=1 2>/dev/null
echo 0 | sudo tee /sys/bus/pci/devices/$GPU/rom >/dev/null 2>&1
ls -l /tmp/vbios.rom 2>&1; echo -n "signature: "; sudo head -c 2 /tmp/vbios.rom 2>/dev/null | xxd
echo "--- 4. Reset support? (DECISIVE #3: want a reset node + flr/bus) ---"
ls -l /sys/bus/pci/devices/$GPU/reset 2>&1
echo -n "reset_method: "; cat /sys/bus/pci/devices/$GPU/reset_method 2>/dev/null; echo
echo "--- 5. vfio-pci loads? ---"; sudo modprobe vfio-pci && lsmod | grep vfio
echo "=== END ==="
} 2>&1 | tee $OUT
echo; echo "Report saved to $OUT"
```

If Step 1 (IOMMU groups) prints `0`: reboot, at the purple **GRUB** menu press **`e`**, find the line starting `linux …`, append **` amd_iommu=on iommu=pt`** at its end, press **Ctrl-X** to boot, then rerun the block.

---

## Step 5 — Send back

Send the file **`~/b3-report.txt`** (copy it to the SanDisk's data area, email it to yourself, or paste the terminal output). The PASS/CONDITIONAL/FAIL verdict is then mechanical:

| GPU IOMMU group (chk 2) | vBIOS (chk 3) | Reset (chk 4) | Verdict |
|---|---|---|---|
| Only GPU+audio [+bridge] | `55aa` | flr/bus | **PASS** — proceed to TE-1b on the laptop |
| Clean | not readable | flr/bus | **CONDITIONAL** — needs vBIOS extraction (`<rom file>`) |
| Clean | `55aa` | no reset | **CONDITIONAL** — one-shot proof only |
| Group has foreign devices (iGPU/NVMe/USB/NIC) | — | — | **FAIL** — no ACS override allowed; route GPU validation to a real RTX host (TE-2) |
| No IOMMU even with `amd_iommu=on` | — | — | **FAIL** — re-check BIOS Step 2 |

A FAIL is not a project failure — the FX705DD remains the proven **non-GPU** vehicle, and GPU validation moves to a TE-2 RTX host (~75–85% expected).
