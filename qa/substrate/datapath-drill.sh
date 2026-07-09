#!/usr/bin/env bash
# datapath-drill.sh — Track S 2.6 data-plane proof (renter's-eye view).
#
# Proves, on real crypto primitives, the §6 renter promise end to end:
#   1. encrypted data volume (nodehive-datavol: LUKS2/argon2id on a blank device)
#   2. work written under /data, checkpointed encrypted OFF-box
#      (nodehive-checkpoint: tar | age -> "remote" store; R2 stand-in is an
#      rclone local path — the wire format and tooling are identical)
#   3. HOST LOSS: the volume device and local spool are DESTROYED
#   4. resume on a "new host": fresh blank device, datavol init, restore from
#      the remote with the renter-held age identity -> data intact
#   5. at-rest honesty: the raw device ciphertext never contains the plaintext
#      marker; neither does the shipped checkpoint object.
#
# The control-plane half of 2.6 (host-loss -> re-REQUEST -> PlaceResume ->
# RUNNING on the second host) is proven per-merge by qa/e2e (TestResumeHostLoss
# EndToEnd). Together they are the 2.6 exit. This script needs root + loop
# devices + dm-crypt: run in a --privileged container or the nh-dev WSL2 rig:
#
#   docker run --rm --privileged -v "$PWD:/repo" ubuntu:24.04 \
#     bash -ec 'apt-get update -qq && apt-get install -y -qq age rclone cryptsetup-bin >/dev/null && bash /repo/qa/substrate/datapath-drill.sh'
set -euo pipefail

say()  { printf '\n== %s\n' "$*"; }
fail() { echo "DRILL FAILED: $*" >&2; exit 1; }
[[ "$(id -u)" -eq 0 ]] || fail "run as root (privileged container / nh-dev)"

REPO="${REPO:-/repo}"
DATAVOL="$REPO/agent/image/nodehive-datavol"
CHECKPOINT="$REPO/agent/image/nodehive-checkpoint"
[[ -f "$DATAVOL" && -f "$CHECKPOINT" ]] || fail "run from the repo mount (REPO=$REPO)"

WORK=/drill; REMOTE=/drill/remote-store   # the R2 stand-in (rclone local backend)
mkdir -p "$WORK" "$REMOTE"
MARKER="nodehive-drill-secret-$(date +%s)"
PASS="a-strong-drill-passphrase"

# Renter-side age identity (never enters the "guest" until restore).
age-keygen -o "$WORK/renter-key.txt" 2>/dev/null
PUB="$(grep 'public key:' "$WORK/renter-key.txt" | awk '{print $4}')"

new_host_device() { # fresh blank "vdb" on a fresh "host"
  local img="$1"
  dd if=/dev/zero of="$img" bs=1M count=200 status=none
  losetup -f --show "$img"
}

say "HOST 1: blank device -> renter encrypts it (nodehive-datavol init)"
DEV1="$(new_host_device "$WORK/host1-vdb.img")"
printf '%s' "$PASS" | NH_DATA_DEV="$DEV1" bash "$DATAVOL" init

say "renter writes work + configures the checkpoint shuttle"
mkdir -p /data/checkpoint
echo "$MARKER" > /data/checkpoint/weights.txt
bash "$CHECKPOINT" init
echo "$PUB" >> /data/.nodehive/recipients
sed -i "s|^REMOTE=$|REMOTE=$REMOTE|" /data/.nodehive/checkpoint.conf
bash "$CHECKPOINT" save
bash "$CHECKPOINT" list

say "at-rest honesty: raw device + shipped object are ciphertext-only"
NH_DATA_DEV="$DEV1" bash "$DATAVOL" close
grep -aq "$MARKER" "$WORK/host1-vdb.img" && fail "plaintext marker found on raw device"
grep -aq "$MARKER" "$REMOTE"/*.age && fail "plaintext marker found in shipped checkpoint"
echo "ok: marker absent from raw device and checkpoint object"

say "HOST LOSS: destroy host 1's device and local spool"
losetup -d "$DEV1"; rm -f "$WORK/host1-vdb.img"
rm -rf /var/lib/nodehive-checkpoints /data/.nodehive /data/checkpoint

say "HOST 2: fresh blank device -> renter re-inits -> restore from remote"
DEV2="$(new_host_device "$WORK/host2-vdb.img")"
printf '%s' "$PASS" | NH_DATA_DEV="$DEV2" bash "$DATAVOL" init
bash "$CHECKPOINT" init
echo "$PUB" >> /data/.nodehive/recipients
sed -i "s|^REMOTE=$|REMOTE=$REMOTE|" /data/.nodehive/checkpoint.conf
NH_AGE_IDENTITY="$WORK/renter-key.txt" bash "$CHECKPOINT" restore

say "verify: data intact on the new host"
grep -q "$MARKER" /data/checkpoint/weights.txt || fail "restored data does not match"
echo "ok: $(cat /data/checkpoint/weights.txt)"

NH_DATA_DEV="$DEV2" bash "$DATAVOL" close; losetup -d "$DEV2"
say "DATAPATH DRILL PASSED — encrypted at rest, checkpointed off-box, resumed on a new host, data intact"
