#!/usr/bin/env bash
# Add a host to the NodeHive gateway (§3.4 step 6): append its WireGuard [Peer]
# and its ranged DNAT rule, then apply live. Repo-first discipline: commit the
# edited wg0.conf + gateway.nft.tmpl to the repo, THEN run this on-box.
# Idempotent. Host WG IP derives from port_block_start (§5.1, one allocator).
set -euo pipefail

fail() { echo "FAIL: $*" >&2; exit 1; }
info() { echo "==> $*"; }

PBS="" HOST_PUBKEY=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --port-block-start) PBS="$2"; shift 2 ;;
    --host-pubkey)      HOST_PUBKEY="$2"; shift 2 ;;
    *) fail "unknown arg: $1" ;;
  esac
done
[[ $EUID -eq 0 ]] || fail "run as root"
[[ -n "$PBS" && -n "$HOST_PUBKEY" ]] || fail "usage: add-host.sh --port-block-start <N> --host-pubkey <key>"
[[ "$PBS" =~ ^[0-9]+$ ]] || fail "port-block-start must be numeric"
(( PBS % 1000 == 0 )) || fail "port-block-start must be a multiple of 1000"
(( PBS >= 20000 && PBS <= 59000 )) || fail "port-block-start must be in [20000,59000] (R-11)"

N=$(( (PBS - 20000) / 1000 + 1 ))
HOST_WG_IP="10.77.0.$(( 9 + N ))"          # §5.1: host n WG IP = 10.77.0.(9+n)
BLOCK_END=$(( PBS + 999 ))
PUB_IF="$(ip -o route get 1.1.1.1 2>/dev/null | sed -n 's/.* dev \([^ ]*\).*/\1/p' | head -1)"
NFT=/etc/nftables.d/nodehive_gw.nft
WGCONF=/etc/wireguard/wg0.conf
info "host: block ${PBS}-${BLOCK_END} -> WG IP ${HOST_WG_IP} (pub-if ${PUB_IF})"

# ---- WireGuard peer (idempotent) ---------------------------------------------
if grep -q "$HOST_PUBKEY" "$WGCONF" 2>/dev/null; then
  info "WG peer already present"
else
  cat >> "$WGCONF" <<EOF

[Peer]
# host block ${PBS}-${BLOCK_END}
PublicKey = ${HOST_PUBKEY}
AllowedIPs = ${HOST_WG_IP}/32
EOF
  info "WG peer appended to $WGCONF"
fi
wg set wg0 peer "$HOST_PUBKEY" allowed-ips "${HOST_WG_IP}/32"   # apply live

# ---- DNAT rule (idempotent) --------------------------------------------------
DNAT_LINE="    iif \"${PUB_IF}\" tcp dport ${PBS}-${BLOCK_END} dnat ip to ${HOST_WG_IP}"
if grep -qF "dport ${PBS}-${BLOCK_END} dnat ip to ${HOST_WG_IP}" "$NFT" 2>/dev/null; then
  info "DNAT rule already present"
else
  # insert after the marker so a full reload keeps every host's DNAT
  sed -i "s|.*__HOST_DNAT_RULES__.*|&\n${DNAT_LINE}|" "$NFT"
  info "DNAT rule persisted to $NFT"
fi
nft -c -f "$NFT" || fail "nft check failed after edit — revert $NFT"
nft add rule inet nodehive_gw prerouting iif "$PUB_IF" tcp dport "${PBS}-${BLOCK_END}" dnat ip to "$HOST_WG_IP" 2>/dev/null || true

echo
info "Host added. Smoke test: from the host, 'wg show' shows a handshake;"
info "  'nc -vz <gateway> ${PBS}' increments the host's nft counter."
