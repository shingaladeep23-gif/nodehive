#!/usr/bin/env bash
# Remove a host from the NodeHive gateway (D14 offboarding step 5): delete its
# WireGuard [Peer] and its ranged DNAT rule, live + persisted. The inverse of
# add-host.sh. Repo-first discipline: commit the wg0.conf + gateway.nft.tmpl
# edits to the repo, THEN run this on-box. Idempotent. The port block stays
# RESERVED (R-30) — this only severs connectivity, it does not recycle the block.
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
[[ -n "$PBS" && -n "$HOST_PUBKEY" ]] || fail "usage: remove-host.sh --port-block-start <N> --host-pubkey <key>"
[[ "$PBS" =~ ^[0-9]+$ ]] || fail "port-block-start must be numeric"
(( PBS % 1000 == 0 )) || fail "port-block-start must be a multiple of 1000"
(( PBS >= 20000 && PBS <= 59000 )) || fail "port-block-start must be in [20000,59000] (R-11)"

BLOCK_END=$(( PBS + 999 ))
NFT=/etc/nftables.d/nodehive_gw.nft
WGCONF=/etc/wireguard/wg0.conf
info "removing host: block ${PBS}-${BLOCK_END}, pubkey ${HOST_PUBKEY}"

# ---- WireGuard peer (idempotent) ---------------------------------------------
if grep -qF "$HOST_PUBKEY" "$WGCONF" 2>/dev/null; then
  tmp="$(mktemp)"
  # Drop the single [Peer] stanza whose PublicKey matches; keep everything else.
  awk -v key="$HOST_PUBKEY" '
    function flush() { if (inpeer && !haskey) printf "%s", buf; inpeer=0; buf=""; haskey=0 }
    /^\[Peer\]/      { flush(); inpeer=1; buf=$0 "\n"; next }
    inpeer           { buf=buf $0 "\n"; if (index($0,key)) haskey=1; if ($0 ~ /^AllowedIPs/) flush(); next }
                     { print }
    END              { flush() }
  ' "$WGCONF" > "$tmp" && mv "$tmp" "$WGCONF"
  info "WG peer stanza removed from $WGCONF"
else
  info "WG peer not present (already removed)"
fi
wg set wg0 peer "$HOST_PUBKEY" remove 2>/dev/null || true   # apply live

# ---- DNAT rule (idempotent) --------------------------------------------------
DNAT_MATCH="dport ${PBS}-${BLOCK_END} dnat ip to "
if grep -qF "$DNAT_MATCH" "$NFT" 2>/dev/null; then
  tmp="$(mktemp)"
  grep -vF "$DNAT_MATCH" "$NFT" > "$tmp" && mv "$tmp" "$NFT"
  info "DNAT rule removed from $NFT"
else
  info "DNAT rule not present in $NFT"
fi
nft -c -f "$NFT" || fail "nft check failed after edit — revert $NFT"
# Delete the live rule precisely by handle (no table flush -> other hosts untouched).
handle="$(nft -a list chain inet nodehive_gw prerouting 2>/dev/null \
  | awk -v m="dport ${PBS}-${BLOCK_END}" '$0 ~ m { for (i=1;i<=NF;i++) if ($i=="handle") print $(i+1) }' | head -1)"
if [[ -n "$handle" ]]; then
  nft delete rule inet nodehive_gw prerouting handle "$handle" && info "live DNAT rule deleted (handle ${handle})"
else
  info "no live DNAT rule for ${PBS}-${BLOCK_END}"
fi

echo
info "Host removed. Verify: 'wg show' no longer lists the peer; 'nc -vz <gateway> ${PBS}' now fails."
info "Port block ${PBS}-${BLOCK_END} stays RESERVED (R-30) — do not reassign it."
