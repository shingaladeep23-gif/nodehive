#!/usr/bin/env bash
# NodeHive gateway provisioner (T22, §2.5/§5.3). Founder-run on a fresh Ubuntu
# 24.04 VPS over SSH. Idempotent. Rebuildable < 30 min from this repo (the V1 "HA"
# story). Brings up the WireGuard hub + static nft ruleset + 30-day conn logging
# + dead-man timer. Per-host peers/DNAT are added later by add-host.sh.
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

fail() { echo "FAIL: $*" >&2; exit 1; }
info() { echo "==> $*"; }

PING_URL="${NODEHIVE_GWPING_URL:-}"   # healthchecks.io dead-man URL (optional but recommended)

[[ $EUID -eq 0 ]] || fail "run as root"

# ---- detect the public interface + the founder's current SSH source IP -------
PUB_IF="$(ip -o route get 1.1.1.1 2>/dev/null | sed -n 's/.* dev \([^ ]*\).*/\1/p' | head -1)"
[[ -n "$PUB_IF" ]] || fail "could not detect the public interface"
ADMIN_IP=""
if [[ -n "${SSH_CLIENT:-}" ]]; then ADMIN_IP="$(echo "$SSH_CLIENT" | awk '{print $1}')"; fi
info "public interface: $PUB_IF   admin SSH source: ${ADMIN_IP:-<none detected>}"
[[ -n "$ADMIN_IP" ]] || info "WARNING: no SSH_CLIENT — seed admin_allowlist manually or you lock out :22"

info "Installing packages (wireguard, nftables, rsyslog, curl)..."
export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get install -y -q wireguard-tools nftables rsyslog curl

# ---- IP forwarding (persisted) ------------------------------------------------
echo 'net.ipv4.ip_forward=1' > /etc/sysctl.d/99-nodehive-gw.conf
sysctl -q -w net.ipv4.ip_forward=1

# ---- WireGuard hub -----------------------------------------------------------
umask 077
mkdir -p /etc/wireguard
if [[ ! -f /etc/wireguard/wg0.key ]]; then
  info "Generating gateway WG keypair (record the private key in the offline keystore, R-38)..."
  wg genkey > /etc/wireguard/wg0.key
fi
chmod 600 /etc/wireguard/wg0.key
WG_PRIV="$(cat /etc/wireguard/wg0.key)"
WG_PUB="$(wg pubkey < /etc/wireguard/wg0.key)"
if [[ ! -f /etc/wireguard/wg0.conf ]]; then
  sed "s|__FROM_OFFLINE_KEYSTORE__|$WG_PRIV|" "$SCRIPT_DIR/wg0.conf.tmpl" > /etc/wireguard/wg0.conf
fi
chmod 600 /etc/wireguard/wg0.conf
umask 022
systemctl enable wg-quick@wg0 >/dev/null
systemctl restart wg-quick@wg0 || systemctl start wg-quick@wg0
echo
echo "=============================================================="
echo " GATEWAY WireGuard PUBLIC KEY (hosts use this as their peer):"
echo "   $WG_PUB"
echo "=============================================================="
echo

# ---- nftables ruleset (substitute the public interface) ----------------------
info "Installing nft ruleset (inet nodehive_gw)..."
mkdir -p /etc/nftables.d
sed "s|__PUB_IF__|$PUB_IF|g" "$SCRIPT_DIR/gateway.nft.tmpl" > /etc/nftables.d/nodehive_gw.nft
nft -c -f /etc/nftables.d/nodehive_gw.nft || fail "gateway.nft failed nft check"
if ! grep -qF 'include "/etc/nftables.d/nodehive_gw.nft"' /etc/nftables.conf 2>/dev/null; then
  echo 'include "/etc/nftables.d/nodehive_gw.nft"' >> /etc/nftables.conf
fi
systemctl enable nftables >/dev/null
nft delete table inet nodehive_gw 2>/dev/null || true
nft -f /etc/nftables.d/nodehive_gw.nft
# seed the admin allowlist with the founder's current SSH IP (lockout guard)
if [[ -n "$ADMIN_IP" ]]; then
  nft add element inet nodehive_gw admin_allowlist "{ $ADMIN_IP }" 2>/dev/null || true
  info "admin_allowlist seeded with $ADMIN_IP"
fi

# ---- 30-day connection-metadata logging (abuse attribution, risk #6) ---------
info "Configuring conn-metadata logging (nh-conn -> /var/log/nodehive/conn.log, 30-day)..."
mkdir -p /var/log/nodehive
cat > /etc/rsyslog.d/30-nodehive-gw.conf <<'RSYSLOG'
:msg, contains, "nh-conn " /var/log/nodehive/conn.log
& stop
RSYSLOG
systemctl restart rsyslog || true
cat > /etc/logrotate.d/nodehive-gw <<'LOGROTATE'
/var/log/nodehive/conn.log {
  daily
  rotate 30
  missingok
  notifempty
  compress
  delaycompress
}
LOGROTATE

# ---- timers: dead-man ping + log retention -----------------------------------
info "Installing systemd timers (gwping dead-man, log retention)..."
install -m 0644 "$SCRIPT_DIR/systemd/nodehive-gwping.service"          /etc/systemd/system/
install -m 0644 "$SCRIPT_DIR/systemd/nodehive-gwping.timer"           /etc/systemd/system/
install -m 0644 "$SCRIPT_DIR/systemd/nodehive-gwlog-retention.service" /etc/systemd/system/
install -m 0644 "$SCRIPT_DIR/systemd/nodehive-gwlog-retention.timer"  /etc/systemd/system/
if [[ -n "$PING_URL" ]]; then
  mkdir -p /etc/nodehive
  echo "$PING_URL" > /etc/nodehive/gwping.url
fi
systemctl daemon-reload
systemctl enable --now nodehive-gwlog-retention.timer >/dev/null
[[ -n "$PING_URL" ]] && systemctl enable --now nodehive-gwping.timer >/dev/null || \
  info "set NODEHIVE_GWPING_URL to enable the healthchecks dead-man ping"

echo
info "Gateway provisioned."
info "  WG pubkey printed above; wg0 = 10.77.0.1/24 :51820; nft inet nodehive_gw loaded."
info "  Add a host:  ./add-host.sh --port-block-start 20000 --host-pubkey <key>"
info "  Re-running this script is safe (idempotent)."
