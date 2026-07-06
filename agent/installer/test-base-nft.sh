#!/usr/bin/env bash
# Kernel-level reproduction of the base.nft probe conflict (on-box; Linux+root).
# It mirrors the REAL agent/installer/base.nft onto a throwaway test bridge and a
# network namespace acting as the "guest", then runs the host->guest SSH-readiness
# probe (exactly what probe.go does) under two rulesets:
#
#   A (broken): base.nft input chain WITHOUT the virbr0 established/related accept
#               -> the guest's banner reply is dropped -> probe FAILS  (current bug)
#   B (fixed):  base.nft as shipped, WITH the established/related accept
#               -> probe SUCCEEDS                                        (the fix)
#
# Exit 0 only if A fails AND B succeeds. Self-skips (exit 0) off Linux / non-root /
# missing tools, so it is safe to invoke anywhere; it does real work only on-box.
# Run:  sudo bash agent/installer/test-base-nft.sh
set -uo pipefail

BASE_NFT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/base.nft"
BR="nhtbr0"; NS="nhtns0"; HOSTIP="192.168.231.1"; GUESTIP="192.168.231.2"
TMP="$(mktemp -d)"; BANNER_PID=""

skip() { echo "SKIP: $*  (this test needs Linux + root + nft/ip/python3)"; exit 0; }
ok()   { printf '\033[1;32mPASS:\033[0m %s\n' "$*"; }
die()  { printf '\033[1;31mFAIL:\033[0m %s\n' "$*" >&2; cleanup; exit 1; }

[ "$(uname -s)" = "Linux" ] || skip "not Linux"
[ "$(id -u)" -eq 0 ] || skip "not root"
for t in nft ip python3; do command -v "$t" >/dev/null 2>&1 || skip "missing $t"; done
[ -f "$BASE_NFT" ] || die "base.nft not found at $BASE_NFT"

cleanup() {
  [ -n "$BANNER_PID" ] && kill "$BANNER_PID" 2>/dev/null || true
  nft delete table inet nht_base 2>/dev/null || true
  ip netns del "$NS" 2>/dev/null || true
  ip link del "$BR" 2>/dev/null || true
  rm -rf "$TMP" 2>/dev/null || true
}
trap cleanup EXIT
cleanup            # clear any leftovers from a previous run
mkdir -p "$TMP"    # cleanup() removed the mktemp dir; recreate it for this run

# ---- topology: host bridge + a netns "guest" on the same L2 segment ----------
ip link add "$BR" type bridge
ip addr add "$HOSTIP/24" dev "$BR"
ip link set "$BR" up
ip netns add "$NS"
ip link add veth_h type veth peer name veth_g
ip link set veth_h master "$BR"; ip link set veth_h up
ip link set veth_g netns "$NS"
ip netns exec "$NS" ip addr add "$GUESTIP/24" dev veth_g
ip netns exec "$NS" ip link set veth_g up
ip netns exec "$NS" ip link set lo up

# ---- the "guest sshd": emit an SSH-2.0 banner on :22 -------------------------
ip netns exec "$NS" python3 -c '
import socket
s=socket.socket(); s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
s.bind(("0.0.0.0",22)); s.listen(8)
while True:
    try:
        c,_=s.accept(); c.sendall(b"SSH-2.0-nhtest\r\n"); c.close()
    except Exception: pass
' &
BANNER_PID=$!
sleep 1

# probe(): the host->guest readiness check, mirroring probe.go bannerOnce().
probe() {
  python3 - "$GUESTIP" <<'PY'
import socket,sys
try:
    c=socket.create_connection((sys.argv[1],22),timeout=4); c.settimeout(4)
    d=c.recv(7); c.close()
    sys.exit(0 if d==b"SSH-2.0" else 2)
except Exception:
    sys.exit(1)
PY
}

# Derive test rulesets from the REAL base.nft: rename the table + swap interface
# names onto the throwaway bridge (wg0 -> a nonexistent name so it stays inert).
gen() { # $1=outfile  $2=fixed|broken
  sed -e 's/nodehive_base/nht_base/' -e "s/virbr0/$BR/g" -e 's/wg0/nht_wg0/g' "$BASE_NFT" > "$1"
  if [ "$2" = "broken" ]; then sed -i "/$BR.*ct state established/d" "$1"; fi
}

# ---- A: broken ruleset must DROP the probe -----------------------------------
gen "$TMP/broken.nft" broken
nft delete table inet nht_base 2>/dev/null || true
nft -f "$TMP/broken.nft" || die "could not load the broken test ruleset"
if probe; then die "A (broken) UNEXPECTEDLY SUCCEEDED — reproduction invalid"; fi
ok "A (no virbr0 established accept): host->guest probe correctly FAILS (banner dropped)"

# ---- B: fixed ruleset (as shipped) must PASS the probe ------------------------
gen "$TMP/fixed.nft" fixed
nft delete table inet nht_base 2>/dev/null || true
nft -f "$TMP/fixed.nft" || die "could not load the fixed test ruleset"
if ! probe; then die "B (fixed) FAILED — the established/related accept did not admit the reply"; fi
ok "B (base.nft as shipped): host->guest probe SUCCEEDS (banner received)"

# ---- H4 still holds under the fixed ruleset: guest->host:22 must be DROPPED ---
# (NEW guest-initiated connection to a host service — must time out.)
ip netns exec "$NS" python3 - "$HOSTIP" <<'PY'
import socket,sys
try:
    socket.create_connection((sys.argv[1],22),timeout=3); sys.exit(0)  # reached host -> H4 breached
except Exception:
    sys.exit(1)  # blocked -> good
PY
if [ $? -eq 0 ]; then die "H4 BREACH: guest reached host:22 under the fixed ruleset"; fi
ok "H4 preserved under the fix: guest-initiated connection to host:22 is still DROPPED"

echo
ok "REPRODUCTION COMPLETE: the established/related accept is load-bearing AND H4 holds."
