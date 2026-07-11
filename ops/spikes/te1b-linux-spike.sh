#!/usr/bin/env bash
# te1b-linux-spike.sh — the FX705DD GPU-passthrough PROOF, scripted and
# consent-gated (the Linux counterpart of ops/spikes/m4a0-gpu-spike.ps1).
# Verdict = `nvidia-smi` listing the GTX 1050 INSIDE a guest VM.
#
# Grounded in the B3 evidence (design/execution/te1b-execution-plan.md):
#   GPU   0000:01:00.0  NVIDIA GTX 1050 (10de:1c91)
#   audio 0000:01:00.1  (10de:0fb9)  — the two-function group, clean (group 9)
#   reset FLR+ ; vBIOS NOT device-readable -> a rom-file is MANDATORY.
#
# Phases (each read-only until you pass --apply --i-consent):
#   --check        readiness: IOMMU active? group clean? GPU present? rom-file?
#   --extract-vbios  try every Linux vBIOS route; report if a rom-file is obtained
#   --apply        bind GPU+audio to vfio-pci (dynamic, no reboot if IOMMU is on)
#   --revert       unbind vfio, return the GPU to the host
# The actual VM CREATE proof is driven by nodehived once vfio is bound + the
# host is configured with the rom-file (the runbook walks the final step).
set -euo pipefail

GPU="${NH_GPU:-0000:01:00.0}"
AUDIO="${NH_AUDIO:-0000:01:00.1}"
GPU_IDS="${NH_GPU_IDS:-10de:1c91,10de:0fb9}"
ROMDIR="/var/lib/nodehive/vbios"
ROM="$ROMDIR/fx705dd.rom"

say(){ printf '\n== %s\n' "$*"; }
warn(){ printf 'WARN: %s\n' "$*" >&2; }
die(){ printf 'BLOCKED: %s\n' "$*" >&2; exit 1; }
[[ "$(id -u)" -eq 0 ]] || die "run with sudo"

check() {
  local groups gpu_grp
  groups=$(ls /sys/kernel/iommu_groups 2>/dev/null | wc -l)
  say "IOMMU groups present: $groups"
  [[ "$groups" -gt 0 ]] || { warn "IOMMU not active — enable SVM+IOMMU in BIOS and boot with amd_iommu=on iommu=pt"; return 1; }
  [[ -e /sys/bus/pci/devices/$GPU ]] || die "GPU $GPU not found (check lspci -nn | grep -i nvidia)"
  gpu_grp=$(basename "$(readlink -f /sys/bus/pci/devices/$GPU/iommu_group)")
  say "GPU $GPU is in IOMMU group $gpu_grp:"
  local foreign=0
  for d in /sys/kernel/iommu_groups/"$gpu_grp"/devices/*; do
    local a; a=$(basename "$d")
    lspci -nns "$a" | sed 's/^/    /'
    [[ "$a" == "$GPU" || "$a" == "$AUDIO" ]] || foreign=1
  done
  [[ "$foreign" -eq 0 ]] && say "group is CLEAN (only the GPU + its audio)" || warn "FOREIGN device in the group — passthrough needs an ACS-clean group"
  say "reset: $(cat /sys/bus/pci/devices/$GPU/reset_method 2>/dev/null || echo unknown)"
  say "current GPU driver: $(lspci -nnk -s "$GPU" | awk -F': ' '/Kernel driver in use/{print $2; f=1} END{if(!f)print "none"}')"
  if [[ -s "$ROM" ]]; then say "rom-file: present ($ROM, $(stat -c%s "$ROM") bytes)"; else warn "rom-file MISSING at $ROM — run --extract-vbios (mandatory for this GPU)"; fi
}

# extract_vbios tries the Linux routes in order; the FX705DD's ROM BAR returns
# I/O error (B3), so the ACPI/VFCT and debugfs routes are the real hope. If all
# fail, the vBIOS must come from Windows GPU-Z/nvflash (see the runbook).
extract_vbios() {
  mkdir -p "$ROMDIR"
  say "route 1: PCI ROM BAR (echo 1 > rom; cat rom)"
  if echo 1 > /sys/bus/pci/devices/$GPU/rom 2>/dev/null && \
     cat /sys/bus/pci/devices/$GPU/rom > "$ROM" 2>/dev/null && [[ -s "$ROM" ]]; then
    echo 0 > /sys/bus/pci/devices/$GPU/rom 2>/dev/null || true
    say "got vBIOS via ROM BAR ($(stat -c%s "$ROM") bytes)"; validate_rom && return 0
  fi
  warn "ROM BAR unreadable (expected on this laptop)"
  say "route 2: debugfs vbios (nouveau bound)"
  local vb; vb=$(find /sys/kernel/debug/dri -name 'vbios.rom' 2>/dev/null | head -1 || true)
  if [[ -n "$vb" ]] && cp "$vb" "$ROM" 2>/dev/null && [[ -s "$ROM" ]]; then
    say "got vBIOS via debugfs"; validate_rom && return 0
  fi
  warn "debugfs vbios not available (needs nouveau bound, not vfio)"
  say "route 3: ACPI VFCT table"
  if [[ -r /sys/firmware/acpi/tables/VFCT ]]; then
    cp /sys/firmware/acpi/tables/VFCT "$ROMDIR/VFCT.bin"
    warn "VFCT dumped to $ROMDIR/VFCT.bin — VFCT is AMD-format; NVIDIA vBIOS is NOT here on this box"
  fi
  die "no Linux route yielded an NVIDIA vBIOS. Extract from Windows: GPU-Z -> Save BIOS (or nvflash64 --save), copy to $ROM, then re-run --check."
}

validate_rom() {
  local sig; sig=$(head -c2 "$ROM" | xxd -p)
  [[ "$sig" == "55aa" ]] && { say "vBIOS signature 55AA OK"; return 0; }
  warn "vBIOS does not start with 55AA (got $sig) — may need a header strip; keep it, the guest may still init"; return 0
}

bind_vfio() {
  modprobe vfio-pci || die "vfio-pci module missing"
  for dev in "$GPU" "$AUDIO"; do
    local cur; cur=$(basename "$(readlink -f /sys/bus/pci/devices/"$dev"/driver 2>/dev/null || echo none)")
    if [[ "$cur" == "vfio-pci" ]]; then say "$dev already on vfio-pci"; continue; fi
    [[ "$cur" != "none" ]] && echo "$dev" > /sys/bus/pci/devices/"$dev"/driver/unbind 2>/dev/null || true
    echo "vfio-pci" > /sys/bus/pci/devices/"$dev"/driver_override
    echo "$dev" > /sys/bus/pci/drivers/vfio-pci/bind 2>/dev/null || true
    say "$dev -> $(basename "$(readlink -f /sys/bus/pci/devices/"$dev"/driver 2>/dev/null || echo FAILED)")"
  done
  say "vfio bind done. Next: configure the host (GPUPCIAddress=$GPU, AudioPCIAddress=$AUDIO, GPUROMFile=$ROM) and nodehived CREATE a ~3GB guest; PASS = nvidia-smi lists the GTX 1050 in the guest."
}

revert() {
  for dev in "$GPU" "$AUDIO"; do
    echo "$dev" > /sys/bus/pci/drivers/vfio-pci/unbind 2>/dev/null || true
    echo "" > /sys/bus/pci/devices/"$dev"/driver_override 2>/dev/null || true
  done
  say "vfio-pci override cleared for $GPU + $AUDIO. Reboot to let the host driver reclaim the GPU."
}

case "${1:-}" in
  --check)         check ;;
  --extract-vbios) extract_vbios ;;
  --apply)
    [[ "${2:-}" == "--i-consent" ]] || die "--apply needs --i-consent (this rebinds your GPU away from the host)"
    check || die "readiness failed — fix the WARN items above first"; bind_vfio ;;
  --revert)
    [[ "${2:-}" == "--i-consent" ]] || die "--revert needs --i-consent"; revert ;;
  *) echo "usage: sudo bash te1b-linux-spike.sh {--check|--extract-vbios|--apply --i-consent|--revert --i-consent}" ;;
esac
