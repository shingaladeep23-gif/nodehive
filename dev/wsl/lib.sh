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
HOST_NAME="nh-dev-host"   # the single dev host (04 creates it, 05 places onto it)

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

# dev_clear_quarantine: clear the dev host's attestation quarantine if one is set
# right now; returns 0 iff something was actually cleared, 1 otherwise. A dev host
# can't load base.nft, so it always reports attested_ok=false and the alerter
# (Track S #5) quarantines it — CORRECT in production (a host that can't attest
# isolation must get no placements), but in dev it must be cleared or the scheduler
# places nothing (its filter requires `quarantined_at IS NULL`). This is stable:
# the attestation-failed alert stays open (never recovers in dev), so the alerter's
# edge-triggered switch matches neither case and will NOT re-quarantine. Mirrors
# ops/sql/quarantine.sql proc 2. No waiting; written to not trip `set -e`.
dev_clear_quarantine() {
  local hid="" q=""
  hid=$(psql_db -tAc "SELECT id FROM hosts WHERE name='$HOST_NAME'" 2>/dev/null | tr -d '[:space:]') || return 1
  [ -n "$hid" ] || return 1
  q=$(psql_db -tAc "SELECT quarantined_at FROM hosts WHERE id='$hid'" 2>/dev/null | tr -d '[:space:]') || return 1
  [ -n "$q" ] || return 1   # not quarantined right now — nothing to do
  psql_db -c "UPDATE hosts SET quarantined_at=NULL, payout_hold=false, updated_at=now() WHERE id='$hid'" >/dev/null 2>&1 || return 1
  return 0
}

# dev_net_healthy: the libvirt default network is active AND its bridge virbr0
# actually exists — guards the cold-boot state where libvirt reports the net
# "active" but the bridge is gone. Capture then match (no `| grep -q`): under
# `set -o pipefail`, grep -q short-circuits and SIGPIPEs virsh mid-write, and that
# 141 would propagate as a false "unhealthy".
dev_net_healthy() {
  local info
  info=$(virsh net-info default 2>/dev/null) || return 1
  [[ "$info" =~ Active:[[:space:]]+yes ]] || return 1
  ip link show virbr0 >/dev/null 2>&1
}

# dev_ensure_runtime: (re)establish the RUNTIME state a create needs but that a
# WSL2 distro restart drops — dummy wg0 and the libvirt default network — plus the
# idle-exit override that keeps the modular libvirt daemons from dropping the net
# mid-session. 02b-session.sh sets this up at session start, but the FOUNDER-GUIDE
# happy path (04 -> 05) never runs 02b, so a post-reboot run used to fail
# ("wg0 does not exist" at dnat; "network is not running" at dhcp-reservation).
# Folded into 04/05 so a post-reboot run is hands-off. Idempotent, root, and
# NON-destructive to a running VM (it only touches the network when it's unhealthy).
dev_ensure_runtime() {
  # 1. libvirtd active. If we had to start it, let it settle its boot-time network
  #    autostart before we might restart the net (avoids the cold-boot race).
  local started="" i
  if ! systemctl is-active libvirtd >/dev/null 2>&1; then
    systemctl start libvirtd >/dev/null 2>&1 || true; started=1
  fi
  for i in $(seq 1 15); do systemctl is-active libvirtd >/dev/null 2>&1 && break; sleep 1; done
  systemctl is-active libvirtd >/dev/null 2>&1 || die "libvirtd not active (is systemd on? see 02-provision.sh)"
  [ -n "$started" ] && sleep 5 || true

  # 2. Persist the idle-exit override so the modular libvirt daemons don't
  #    idle-exit (~120s) and drop the default network mid-session. Write the
  #    drop-in + daemon-reload ONLY — do NOT restart the daemons here: restarting
  #    a warm virtnetworkd tears down a HEALTHY network (which then races the
  #    recovery below). The override takes effect on the next natural restart;
  #    02b-session.sh applies it aggressively at session start, when it's safe.
  local wrote="" d
  for d in virtnetworkd virtqemud; do
    if [ -x "/usr/sbin/$d" ] && [ ! -f "/etc/systemd/system/$d.service.d/no-idle.conf" ]; then
      mkdir -p "/etc/systemd/system/$d.service.d"
      printf '[Service]\nExecStart=\nExecStart=/usr/sbin/%s\n' "$d" > "/etc/systemd/system/$d.service.d/no-idle.conf"
      wrote=1
    fi
  done
  [ -n "$wrote" ] && systemctl daemon-reload >/dev/null 2>&1 || true

  # 3. dummy wg0 (Phase-1 stand-in; the agent's iif "wg0" DNAT rule needs it up).
  ip link show wg0 >/dev/null 2>&1 || ip link add wg0 type dummy || die "cannot create dummy wg0 (dummy module missing)"
  ip addr replace 10.77.0.10/24 dev wg0 || true
  ip link set wg0 up || true

  # 4. libvirt default network active + bridge present. Only intervene when it's
  #    unhealthy (so a running instance's network is never disturbed). Recovery
  #    mirrors 02-provision: destroy state, kill any leftover dnsmasq, drop a
  #    stale virbr0 (the "already in use by interface virbr0" cold-boot orphan),
  #    then start.
  if ! dev_net_healthy; then
    local n
    for n in 1 2 3 4 5; do
      virsh net-destroy default >/dev/null 2>&1 || true
      pkill -f "dnsmasq.*virbr0" >/dev/null 2>&1 || true
      ip link del virbr0        >/dev/null 2>&1 || true
      sleep 2
      virsh net-start default   >/dev/null 2>&1 || true
      sleep 1
      dev_net_healthy && break
    done
    virsh net-autostart default >/dev/null 2>&1 || true
    dev_net_healthy || die "libvirt default network will not come up (try: virsh net-start default)"
  fi
  return 0
}

# dev_reclaim_slot: reclaim the single dev GPU slot (reserved IP .100) for a fresh
# start. A dev domain is persistent + autostart (R-34), so a reboot or the
# soft-teardown (06) can leave an orphan nh-* domain AND a stale .100 dhcp-host
# reservation behind; the next CREATE then fails ("existing dhcp host entry",
# because the pipeline's reservation add runs before its own stale-lease release).
# Destroy any nh-* domains and drop whatever reservation holds .100 so 05 can
# reserve it cleanly. DESTRUCTIVE — call only from 04 (the fresh start), never 05.
# Assumes dev_ensure_runtime already ran (network active, so --live applies).
dev_reclaim_slot() {
  local d mac line
  for d in $(virsh list --all --name 2>/dev/null | grep '^nh-' || true); do
    virsh destroy  "$d"          >/dev/null 2>&1 || true
    virsh undefine "$d" --nvram  >/dev/null 2>&1 || true
  done
  line=$(virsh net-dumpxml default 2>/dev/null | grep -F "ip='$GUEST_IP'" || true)
  if [ -n "$line" ]; then
    mac=$(printf '%s\n' "$line" | grep -oE "mac='[0-9a-fA-F:]+'" | head -1 | sed "s/mac='//; s/'//" || true)
    if [ -n "$mac" ]; then
      virsh net-update default delete ip-dhcp-host "<host mac='$mac' ip='$GUEST_IP'/>" --live --config >/dev/null 2>&1 \
        || virsh net-update default delete ip-dhcp-host "<host mac='$mac' ip='$GUEST_IP'/>" --config >/dev/null 2>&1 || true
    fi
  fi
  return 0
}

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
