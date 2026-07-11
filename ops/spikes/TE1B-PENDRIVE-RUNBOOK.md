# TE-1b tomorrow — pendrive → Linux → new Claude session → GPU proof

Prepared 2026-07-11 from Windows. This is the **only remaining hardware gap**: proving
`nvidia-smi` lights up the GTX 1050 **inside a guest VM**. Everything software is already built
and tested. Follow this top-to-bottom; each step says who does it (you vs the Linux "new me").

---

## 0. Honest status first (so you decide with the truth)

| | Linux (this laptop) | Windows |
|---|---|---|
| VM boots + SSH through the full stack | ✅ proven (TE-1a) | ❌ VM lifecycle (M4A-2) NOT built |
| GPU-in-guest (`nvidia-smi`) | ❌ **this is what tomorrow proves** | ❌ not proven (M4A-0) |
| Agent enrol/heartbeat/detect | ✅ proven | ✅ proven (M4A-1, live on this laptop) |

**So: Windows is NOT "everything proven" — it has more left than Linux.** Linux is the shortest
path to a GPU proof because the VM path already works there; only the GPU step remains.

Realistic odds on THIS box: **~60%** (clean IOMMU group + FLR already confirmed by B3; residual
risk is the vBIOS and the 6 GB RAM / worn-USB reliability flag). A miss is not failure — it
routes GPU validation to a TE-2 RTX host. It does **not** endanger anything already built.

---

## 1. Choose the pendrive approach — PERSISTENT INSTALL, not live USB

Last time a **live** Ubuntu USB threw SQUASHFS read errors on this 6 GB laptop, and passthrough
needs at least one reboot (kernel `amd_iommu=on`). A live USB loses everything on reboot and is
flaky here. So:

- **Do:** install Ubuntu 24.04 **onto the pendrive itself** (persistent; survives reboots; does
  NOT touch your Windows disk). Use a good **USB 3.0 stick ≥ 32 GB** (the SanDisk 57 GB is fine).
- **Don't:** "Try Ubuntu" live mode for the real run — only use it briefly if you must.
- Two USB sticks is easiest: one = Ubuntu **installer**, one = the **install target**. If you
  have only the SanDisk, install onto it after booting the installer from it (Ubuntu supports
  installing to a second USB; or reuse the same stick if you can free it).
- **Before trusting any result:** run **memtest86+** for 1 pass (bad RAM caused the SQUASHFS
  errors). Ubuntu's GRUB has a memtest entry. Clean pass → proceed.

---

## 2. TONIGHT from Windows (optional but saves tomorrow): extract the vBIOS

This GPU's ROM is **not readable from Linux** (B3 confirmed I/O error), so a rom-file is
**mandatory** and the reliable source is Windows:

1. Download **GPU-Z** (techpowerup.com/gpuz).
2. Open it → main tab → click the little chip icon next to "BIOS Version" → **Save to file** →
   `fx705dd.rom`. (If it refuses on the mobile GPU, download **nvflash** and run
   `nvflash64 --save fx705dd.rom`.)
3. Copy `fx705dd.rom` somewhere you can reach from Linux (a FAT32 partition, or the pendrive's
   data area, or email it to yourself). Tomorrow it goes to `/var/lib/nodehive/vbios/fx705dd.rom`.

If you skip this, the Linux "new me" will still *try* debugfs/ACPI routes, but they usually fail
on this laptop — so doing it tonight de-risks the whole run.

---

## 3. Tomorrow — BIOS settings (you; I can't press these keys)

Reboot, tap **F2/Del** at the ASUS logo to enter BIOS. Set:
- **SVM / AMD-V** → Enabled (CPU virtualization).
- **IOMMU / AMD-Vi** → Enabled (may be under *Advanced → North Bridge*, or auto-on with SVM;
  some ASUS BIOSes hide it — if truly absent, that's the one hard blocker).
- **Secure Boot** → Disabled.
- **Boot mode** → UEFI (not CSM/Legacy).
Save & exit (F10). Boot the pendrive (tap **Esc/F8** for the boot menu, pick the USB).

---

## 4. Tomorrow — install Ubuntu to the pendrive, then bootstrap (you)

1. In the Ubuntu installer choose **Install** (not "Try"), target = the **pendrive** (double-check
   the disk — do NOT pick the internal NVMe/Windows disk). Minimal install is fine.
2. Boot into the new Ubuntu. Open a terminal.
3. Get the setup script + repo and run the bootstrap (installs KVM/libvirt, Go, clones NodeHive,
   builds the agent):
   ```bash
   curl -fsSL https://raw.githubusercontent.com/shingaladeep23-gif/nodehive/main/ops/spikes/ubuntu-bootstrap.sh -o /tmp/bootstrap.sh
   sudo bash /tmp/bootstrap.sh
   ```
   (If the box has no internet yet, tether your phone — it just needs apt + the repo once.)
4. Put the vBIOS in place (from step 2):
   ```bash
   sudo mkdir -p /var/lib/nodehive/vbios && sudo cp /path/to/fx705dd.rom /var/lib/nodehive/vbios/fx705dd.rom && sudo chmod 644 /var/lib/nodehive/vbios/fx705dd.rom
   ```
5. Log out and back in once (so libvirt/kvm group membership applies).

---

## 5. Tomorrow — install Claude Code and start the "new me" (you)

```bash
# Node (Claude Code needs it) + Claude Code:
curl -fsSL https://deb.nodesource.com/setup_20.x | sudo -E bash -
sudo apt-get install -y nodejs
sudo npm install -g @anthropic-ai/claude-code
cd ~/NodeHive
claude            # sign in when prompted
```

Then paste this **verbatim** as the first message to the new session:

> I'm the NodeHive founder. This is a bare-metal Ubuntu 24.04 session on the ASUS FX705DD
> (AMD Ryzen, GTX 1050) booted off a pendrive, for the **TE-1b GPU-passthrough proof** — the
> one remaining hardware gap. Read, in order: `design/execution/te1b-execution-plan.md`,
> `design/execution/ceilings-to-yes.md`, and `ops/spikes/te1b-linux-spike.sh`. The rom-file is
> at `/var/lib/nodehive/vbios/fx705dd.rom` (verify it exists). Goal: `nvidia-smi` listing the
> GTX 1050 **inside a guest VM**. Start with `sudo bash ops/spikes/te1b-linux-spike.sh --check`,
> tell me exactly what you see, and drive the spike step by step — bind vfio, then bring up
> `nodehived` and CREATE a ~3 GB GPU instance, confirming the GPU appears in the guest. Nothing
> destructive to my Windows disk; ask before each state change. If the vBIOS route fails, try a
> header-strip once, then declare CONDITIONAL-unresolved rather than burning a day on it.

The new me will have the full repo, the built agent, and every script. It CAN work across the
reboots that passthrough needs, because the Ubuntu install is persistent — just relaunch
`claude` in `~/NodeHive` after any reboot and say "continue the TE-1b spike."

---

## 6. What I (this Windows session) cannot do, and why

- **Press BIOS keys / pick the boot device** — that's pre-OS firmware; no OS = no me.
- **Survive the reboot into Linux** — this session ends when the machine restarts; a *new*
  Claude session inside Ubuntu is a fresh me. That's the handoff in step 5.
- **Flash the pendrive from here now** — it isn't plugged in, and raw-writing/installing is a
  physical, interactive step (UAC / the Ubuntu installer). The `ops/b3/write-ubuntu-usb.ps1`
  script makes the *installer* stick in one elevated click if you want the live installer route.

Everything a keyboard-bound agent can pre-stage is in this repo. Tomorrow is: your hands on the
hardware for steps 1–5, then the Linux me drives the actual proof.
