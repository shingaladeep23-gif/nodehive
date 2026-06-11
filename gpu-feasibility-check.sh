#!/bin/bash
# GPU passthrough feasibility check - run from Ubuntu live session
# Usage:  sudo bash gpu-feasibility-check.sh
# Writes report to gpu-report.txt next to this script (falls back to /tmp)

OUT_DIR="$(cd "$(dirname "$0")" && pwd)"
OUT="$OUT_DIR/gpu-report.txt"

# Try to make the USB writable if we're running from it (Rufus FAT32 partition)
if ! touch "$OUT" 2>/dev/null; then
    mount -o remount,rw "$OUT_DIR" 2>/dev/null
fi
if ! touch "$OUT" 2>/dev/null; then
    OUT="/tmp/gpu-report.txt"
    echo "NOTE: USB not writable, writing to $OUT instead"
fi

exec > "$OUT" 2>&1

echo "==== 1. SYSTEM ===="
cat /etc/os-release | head -2
uname -r
free -h

echo ""
echo "==== 2. CPU VIRTUALIZATION ===="
grep -m1 -o 'svm' /proc/cpuinfo && echo "AMD-V: PRESENT" || echo "AMD-V: MISSING"
ls -l /dev/kvm 2>/dev/null && echo "KVM device: PRESENT" || echo "KVM device: MISSING"

echo ""
echo "==== 3. IOMMU STATUS (dmesg) ===="
dmesg | grep -iE 'iommu|amd-vi' | head -30

echo ""
echo "==== 4. IOMMU GROUPS (full map) ===="
if [ -d /sys/kernel/iommu_groups ] && [ -n "$(ls /sys/kernel/iommu_groups 2>/dev/null)" ]; then
    for g in $(ls /sys/kernel/iommu_groups | sort -n); do
        echo "--- Group $g ---"
        for d in /sys/kernel/iommu_groups/$g/devices/*; do
            lspci -nns "$(basename "$d")"
        done
    done
else
    echo "NO IOMMU GROUPS FOUND - IOMMU not active in this boot"
fi

echo ""
echo "==== 5. ALL PCI DEVICES WITH DRIVERS ===="
lspci -nnk

echo ""
echo "==== 6. NVIDIA GPU DETAIL ===="
GPU_ADDR=$(lspci -nn | grep -i 'nvidia' | grep -iE 'vga|3d' | awk '{print $1}' | head -1)
if [ -n "$GPU_ADDR" ]; then
    echo "GPU PCI address: $GPU_ADDR"
    lspci -vvv -s "$GPU_ADDR" 2>/dev/null | grep -iE 'lnkcap|lnksta|rom|reset|power|express'
    SYSFS="/sys/bus/pci/devices/0000:$GPU_ADDR"
    echo ""
    echo "Power state: $(cat $SYSFS/power_state 2>/dev/null)"
    echo "Reset support: $(ls $SYSFS/reset 2>/dev/null && echo yes || echo no)"
    echo ""
    echo "==== 7. VBIOS ROM READABILITY TEST ===="
    if [ -f "$SYSFS/rom" ]; then
        echo 1 > "$SYSFS/rom" 2>/dev/null
        if dd if="$SYSFS/rom" of=/tmp/vbios-test.rom bs=4k count=64 2>/dev/null && [ -s /tmp/vbios-test.rom ]; then
            echo "ROM READ: SUCCESS ($(stat -c%s /tmp/vbios-test.rom) bytes sampled)"
        else
            echo "ROM READ: FAILED (expected on laptops - VBIOS likely in ACPI)"
        fi
        echo 0 > "$SYSFS/rom" 2>/dev/null
    else
        echo "ROM READ: no rom file exposed in sysfs"
    fi
else
    echo "NO NVIDIA GPU FOUND IN lspci"
fi

echo ""
echo "==== DONE ===="
echo "Report complete: $(date)"
