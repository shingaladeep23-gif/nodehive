#!/usr/bin/env bash
# NodeHive golden image build (T34, D2) -- NON-GPU steps per UNIFIED_DESIGN 2.6:
#   noble cloud image -> 30G qcow2 -> nvidia-driver-550-server + headers (held;
#   unattended-upgrades disabled in guest; nouveau blacklisted) -> sshd drop-in (R-24)
#   -> headless smoke-boot gate -> virt-sysprep -> virt-sparsify -> sha256 sidecar
#   -> upload to R2 (nodehive-images) -> PRINT founder psql INSERT (TESTING, HA-Q2).
# The GPU release gate (real instance + in-guest nvidia-smi) is a SEPARATE step (T42/B3).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

usage() { echo "Usage: build-golden.sh <version-N> [workdir]   e.g. build-golden.sh 1" >&2; exit 2; }
[[ $# -ge 1 ]] || usage
N="$1"
[[ "$N" =~ ^[0-9]+$ ]] || usage
WORKDIR="${2:-$(pwd)/golden-build-v${N}}"

DRIVER_PKG="nvidia-driver-550-server"
DRIVER_VER="$(printf '%s' "$DRIVER_PKG" | grep -oE '[0-9]+' | head -1)"  # 550 (single source)
IMG_NAME="nodehive-ubuntu2404-nv550-v${N}.qcow2"
NOBLE_URL="https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img"
# Pinned digest of the base cloud image. Bump deliberately when refreshing the
# base: a mismatch (corruption, or an upstream 'current' roll) fails the build.
NOBLE_SHA256="53fdde898feed8b027d94baa9cfe8229867f330a1d9c49dc7d84465ee7f229f7"
DISK_SIZE="30G"
DISK_SIZE_GB="${DISK_SIZE%G}"
R2_REMOTE="${R2_REMOTE:-r2}"          # rclone remote name for Cloudflare R2
R2_BUCKET="nodehive-images"
SMOKE_SSH_PORT="${SMOKE_SSH_PORT:-2299}"

fail() { echo "FAIL: $*" >&2; exit 1; }
info() { echo "==> $*"; }

for tool in qemu-img qemu-system-x86_64 virt-customize virt-sysprep virt-sparsify \
            cloud-localds ssh-keygen sha256sum rclone curl; do
  command -v "$tool" >/dev/null || fail "required tool missing: $tool"
done

mkdir -p "$WORKDIR"
cd "$WORKDIR"

# ---- 1. Ubuntu noble cloud image -> 30G qcow2 ---------------------------------
if [[ ! -f noble-server-cloudimg-amd64.img ]]; then
  info "Downloading noble cloud image..."
  curl -fL --proto '=https' --tlsv1.2 -o noble-server-cloudimg-amd64.img.partial "$NOBLE_URL"
  mv noble-server-cloudimg-amd64.img.partial noble-server-cloudimg-amd64.img
fi
# Verify ALWAYS (also catches a stale/corrupt cached download).
echo "${NOBLE_SHA256}  noble-server-cloudimg-amd64.img" | sha256sum -c - \
  || fail "base cloud image sha256 mismatch (expected ${NOBLE_SHA256}); refresh NOBLE_SHA256 to accept a new base"
info "Creating ${IMG_NAME} (${DISK_SIZE})..."
qemu-img convert -O qcow2 noble-server-cloudimg-amd64.img "build-${IMG_NAME}"
qemu-img resize "build-${IMG_NAME}" "$DISK_SIZE"

# ---- 2. Driver + hold + no unattended-upgrades + nouveau blacklist + sshd drop-in
info "Installing ${DRIVER_PKG} + headers, holding, hardening guest..."
virt-customize -a "build-${IMG_NAME}" \
  --update \
  --install "${DRIVER_PKG},nvidia-dkms-${DRIVER_VER}-server,linux-image-generic,linux-headers-generic,cryptsetup-bin,age,rclone" \
  --run-command "apt-mark hold ${DRIVER_PKG} nvidia-dkms-${DRIVER_VER}-server linux-image-generic linux-headers-generic" \
  --run-command "systemctl disable --now unattended-upgrades.service || true" \
  --run-command "apt-get remove -y --purge unattended-upgrades || true" \
  --write '/etc/modprobe.d/blacklist-nouveau.conf:blacklist nouveau
options nouveau modeset=0' \
  --run-command "update-initramfs -u" \
  --run-command "modinfo nvidia >/dev/null || { echo 'nvidia kernel module not built (DKMS failed)' >&2; exit 1; }" \
  --copy-in "${SCRIPT_DIR}/sshd-nodehive.conf:/etc/ssh/sshd_config.d/" \
  --run-command "mv /etc/ssh/sshd_config.d/sshd-nodehive.conf /etc/ssh/sshd_config.d/60-nodehive.conf" \
  --copy-in "${SCRIPT_DIR}/nodehive-datavol:/usr/local/bin/" \
  --run-command "chmod 0755 /usr/local/bin/nodehive-datavol" \
  --copy-in "${SCRIPT_DIR}/nodehive-checkpoint:/usr/local/bin/" \
  --run-command "chmod 0755 /usr/local/bin/nodehive-checkpoint" \
  --copy-in "${SCRIPT_DIR}/nodehive-checkpoint.service:/etc/systemd/system/" \
  --copy-in "${SCRIPT_DIR}/nodehive-checkpoint.timer:/etc/systemd/system/"

# ---- 3. Headless smoke-boot gate (cloud-init test key, expect SSH banner) ------
info "Smoke-boot gate: booting headless with throwaway cloud-init key..."
rm -f smoke_key smoke_key.pub smoke-seed.iso smoke-overlay.qcow2
( umask 077; ssh-keygen -t ed25519 -N "" -f smoke_key -q )
cat > smoke-user-data <<EOF
#cloud-config
users:
  - name: ubuntu
    ssh_authorized_keys:
      - $(cat smoke_key.pub)
    lock_passwd: true
ssh_pwauth: false
EOF
cat > smoke-meta-data <<EOF
instance-id: nodehive-smoke-v${N}
local-hostname: nodehive-smoke
EOF
cloud-localds smoke-seed.iso smoke-user-data smoke-meta-data
# Boot a throwaway overlay so the smoke boot never dirties the golden file.
qemu-img create -f qcow2 -F qcow2 -b "build-${IMG_NAME}" smoke-overlay.qcow2 >/dev/null

KVM_FLAG=""; SMOKE_TRIES=60
if [[ -w /dev/kvm ]]; then KVM_FLAG="-enable-kvm -cpu host"
else info "WARNING: /dev/kvm absent -- slow TCG smoke boot"; SMOKE_TRIES=180; fi
# shellcheck disable=SC2086
qemu-system-x86_64 $KVM_FLAG -m 2048 -smp 2 -display none -daemonize \
  -pidfile smoke.pid \
  -drive file=smoke-overlay.qcow2,if=virtio,format=qcow2 \
  -drive file=smoke-seed.iso,if=virtio,media=cdrom,readonly=on \
  -netdev user,id=n0,hostfwd=tcp:127.0.0.1:${SMOKE_SSH_PORT}-:22 \
  -device virtio-net-pci,netdev=n0

cleanup_smoke() {
  if [[ -f smoke.pid ]]; then kill "$(cat smoke.pid)" 2>/dev/null || true; rm -f smoke.pid; fi
}
trap cleanup_smoke EXIT

banner_ok=0
for _ in $(seq 1 "$SMOKE_TRIES"); do
  banner="$( { exec 3<>/dev/tcp/127.0.0.1/${SMOKE_SSH_PORT} && head -c 7 <&3; } 2>/dev/null || true)"
  if [[ "$banner" == "SSH-2.0" ]]; then banner_ok=1; break; fi
  sleep 5
done
cleanup_smoke
trap - EXIT
[[ $banner_ok -eq 1 ]] || fail "smoke-boot gate: no SSH-2.0 banner on 127.0.0.1:${SMOKE_SSH_PORT} within smoke timeout"
info "Smoke-boot gate PASSED (SSH banner received)."
rm -f smoke-overlay.qcow2 smoke-seed.iso smoke-user-data smoke-meta-data smoke_key smoke_key.pub

# ---- 4. sysprep -> sparsify -> sha256 sidecar ----------------------------------
info "virt-sysprep..."
virt-sysprep -a "build-${IMG_NAME}"
info "virt-sparsify..."
virt-sparsify --compress "build-${IMG_NAME}" "$IMG_NAME"
rm -f "build-${IMG_NAME}"
info "sha256 sidecar..."
sha256sum "$IMG_NAME" > "${IMG_NAME}.sha256"
SHA256="$(awk '{print $1}' "${IMG_NAME}.sha256")"
FILE_SIZE_MB="$(( ($(stat -c %s "$IMG_NAME") + 1048575) / 1048576 ))"

# ---- 5. Upload to R2 ------------------------------------------------------------
info "Uploading to R2 bucket ${R2_BUCKET} via rclone remote '${R2_REMOTE}'..."
if rclone lsf "${R2_REMOTE}:${R2_BUCKET}/" | grep -qx "${IMG_NAME}"; then
  fail "${IMG_NAME} already in R2 -- refusing to overwrite an immutable artifact (bump <version-N>)"
fi
rclone copyto "$IMG_NAME"          "${R2_REMOTE}:${R2_BUCKET}/${IMG_NAME}"        --immutable --progress
rclone copyto "${IMG_NAME}.sha256" "${R2_REMOTE}:${R2_BUCKET}/${IMG_NAME}.sha256" --immutable --progress

# ---- 6. Founder psql step (HA-Q2: documented runbook step -- print, NEVER execute)
cat <<DONE

==========================================================================
BUILD COMPLETE: ${IMG_NAME}
  sha256: ${SHA256}
  size:   ${FILE_SIZE_MB} MB
  url:    https://images.nodehive.io/${IMG_NAME}

FOUNDER STEP (HA-Q2 ruling -- run this psql one-liner yourself; this script
does NOT touch the database). Row lands TESTING, never CURRENT; the CURRENT
flip happens only after the GPU release gate (canary + in-guest nvidia-smi):

psql "\$NODEHIVE_DB_URL" -c "INSERT INTO images (filename, sha256, driver_version, virtual_size_gb, file_size_mb, status, built_at, notes) VALUES ('${IMG_NAME}', '${SHA256}', '${DRIVER_VER}', ${DISK_SIZE_GB}, ${FILE_SIZE_MB}, 'TESTING', now(), 'built by build-golden.sh v${N}');"
==========================================================================
DONE
