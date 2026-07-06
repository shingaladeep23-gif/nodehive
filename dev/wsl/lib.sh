# Shared config + helpers for Windows Development Host Mode (Phase 1).
# DEV/TEST ONLY — see design/execution/windows-dev-host-mode.md. Never on a real host.
# Sourced by every dev/wsl/*.sh script. Runs inside the WSL2 distro `nh-dev`.

set -euo pipefail

NH_WSL_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$NH_WSL_DIR/../.." && pwd)"

# Everything dev-mode lives under DEV_HOME on the distro's NATIVE fs (not /mnt),
# so teardown is `wsl --unregister nh-dev` + delete this dir.
DEV_HOME="${NODEHIVE_DEV_HOME:-$HOME/.nodehive-dev}"
BIN_DIR="$DEV_HOME/bin"
# State dir is the PRODUCTION path /var/lib/nodehive (NOT under /root, which is
# 0700 and untraversable): this lets dev run UNPRIVILEGED libvirt-qemu exactly
# like a real host, so the disk-permission path is validated faithfully.
STATE_DIR="${NODEHIVE_STATE_DIR:-/var/lib/nodehive}"
IMAGES_DIR="$STATE_DIR/images"
COOKIES="$DEV_HOME/cookies.txt"
ENV_FILE="$DEV_HOME/dev.env"

# Control plane (plain HTTP, no TLS — local dev only; CookieSecure=false).
API_ADDR="127.0.0.1:8080"
API="http://$API_ADDR"
DSN="postgres://nodehive:nodehive@127.0.0.1:5432/nodehive"

# Dev golden image = a plain Ubuntu 24.04 cloud image (NO NVIDIA driver — the
# guest has no GPU in dev mode). Verified-in-place by imagesync (no HTTP needed).
IMAGE_FILE="noble-server-cloudimg-amd64.img"
IMAGE_URL_UPSTREAM="https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img"

# TE-1-only fixture (R-33), scaled DOWN for a 6 GB laptop (H-RAM mitigation):
# 2 vCPU / 1 GB / 10 GB instead of the 3 GB/20 GB design figure.
INSTANCE_TYPE="gpu.dev0"
DEV_VCPUS=2
DEV_RAM_MB=1024
DEV_DISK_GB=10
GUEST_IP="192.168.122.100"   # slot-0 reserved IP (DevNoPassthrough still derives this)

ADMIN_EMAIL="dev@nodehive.local"
ADMIN_PASS="dev-host-mode-password"

c_cyan='\033[1;36m'; c_grn='\033[1;32m'; c_red='\033[1;31m'; c_yel='\033[1;33m'; c_off='\033[0m'
log()  { printf "${c_cyan}==>${c_off} %s\n" "$*"; }
ok()   { printf "${c_grn}PASS:${c_off} %s\n" "$*"; }
warn() { printf "${c_yel}WARN:${c_off} %s\n" "$*"; }
die()  { printf "${c_red}FAIL:${c_off} %s\n" "$*" >&2; exit 1; }

# api METHOD PATH [curl-args...] — uses the shared cookie jar (admin session).
api() { local m="$1" p="$2"; shift 2; curl -sS -b "$COOKIES" -c "$COOKIES" -X "$m" \
  "$API$p" -H 'Content-Type: application/json' "$@"; }

# psql_root runs SQL as the postgres superuser (systemd-managed service).
psql_root() { runuser -u postgres -- psql -v ON_ERROR_STOP=1 "$@"; }
# psql_db runs SQL against the nodehive DB.
psql_db() { PGPASSWORD=nodehive psql -v ON_ERROR_STOP=1 -h 127.0.0.1 -U nodehive -d nodehive "$@"; }

need() { command -v "$1" >/dev/null 2>&1 || die "required tool missing: $1 (run 02-provision.sh)"; }

# wait_for "desc" SECONDS  <command...>  — polls until the command succeeds.
wait_for() {
  local desc="$1" timeout="$2"; shift 2
  local end=$(( $(date +%s) + timeout ))
  while [ "$(date +%s)" -lt "$end" ]; do
    if "$@" >/dev/null 2>&1; then return 0; fi
    sleep 2
  done
  return 1
}

mkdir -p "$DEV_HOME" "$BIN_DIR" "$STATE_DIR" "$IMAGES_DIR"
# 0711: traversable by unprivileged libvirt-qemu (mirrors the installer).
chmod 0711 "$STATE_DIR" 2>/dev/null || true
