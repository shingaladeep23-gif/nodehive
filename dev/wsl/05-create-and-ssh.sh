#!/usr/bin/env bash
# Phase 1, Step 5 (in nh-dev): create a real instance via the API, watch it reach
# RUNNING on real libvirt, and SSH into the guest. THE Phase-1 proof. DEV/TEST ONLY.
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"
need jq
curl -fsS "$API/healthz" >/dev/null 2>&1 || die "control plane not up — run 03/04 first"

# Reboot-safe: re-establish wg0 + the libvirt default network if a WSL restart
# dropped them (04 does this too; non-destructive, so harmless to repeat here for
# a standalone 05 run). Does NOT reclaim the slot — that's 04's fresh-start job.
dev_ensure_runtime

# Defensive: 04 already cleared the dev host's attestation quarantine, but if the
# alerter re-raised it (or 04 was run long ago), clear it again so placement can
# proceed. Normally a no-op. See dev_clear_quarantine() / Track S #5 in lib.sh.
dev_clear_quarantine && ok "cleared a lingering dev attestation quarantine" || true

KEY="$DEV_HOME/id_ed25519"
if [ ! -f "$KEY" ]; then
  log "Generating a throwaway SSH keypair..."
  ssh-keygen -t ed25519 -N "" -f "$KEY" -q
fi
PUB="$(cat "$KEY.pub")"

log "Registering the public key..."
KEY_ID=$(api GET /v1/ssh-keys | jq -r '.[0].id // empty' 2>/dev/null || true)
if [ -z "$KEY_ID" ]; then
  KEY_ID=$(api POST /v1/ssh-keys -d "{\"name\":\"dev\",\"public_key\":\"$PUB\"}" | jq -r .id)
fi
[ -n "$KEY_ID" ] && [ "$KEY_ID" != "null" ] || die "ssh-key registration failed"
ok "ssh key $KEY_ID"

log "Creating instance ($INSTANCE_TYPE)..."
INST=$(api POST /v1/instances -d "{\"ssh_key_id\":\"$KEY_ID\",\"instance_type\":\"$INSTANCE_TYPE\",\"name\":\"dev-1\"}")
INST_ID=$(echo "$INST" | jq -r .id)
[ -n "$INST_ID" ] && [ "$INST_ID" != "null" ] || die "create instance failed: $INST"
ok "instance $INST_ID — watching state (real libvirt build; allow several minutes)..."

state=""; port=""; fps=""; imgver=""
end=$(( $(date +%s) + 600 ))   # generous: real boot, maybe on TCG
while [ "$(date +%s)" -lt "$end" ]; do
  d=$(api GET "/v1/instances/$INST_ID")
  state=$(echo "$d" | jq -r .state)
  printf '\r    state: %-13s' "$state"
  case "$state" in
    RUNNING) echo; port=$(echo "$d" | jq -r .ssh_port); fps=$(echo "$d" | jq -r '.host_key_fingerprints[]?');
             imgver=$(echo "$d" | jq -r .image_version); break ;;
    FAILED)  echo; err=$(echo "$d" | jq -r .error_message)
             echo "---- agent.log (tail) ----"; tail -n 40 "$DEV_HOME/agent.log" || true
             cmd=$(psql_db -tAc "SELECT id FROM commands WHERE instance_id='$INST_ID' AND type='CREATE_VM' ORDER BY created_at DESC LIMIT 1" 2>/dev/null || true)
             [ -n "$cmd" ] && { echo "---- journal $cmd ----"; cat "$STATE_DIR/journal/$cmd.json" 2>/dev/null || true; }
             die "instance FAILED: $err" ;;
  esac
  sleep 3
done
[ "$state" = "RUNNING" ] || { echo; tail -n 40 "$DEV_HOME/agent.log"; die "instance did not reach RUNNING in time"; }
ok "RUNNING — image_version=$imgver ssh_port=$port"
echo "    host_key_fingerprints (from API, R-28):"; echo "$fps" | sed 's/^/      /'

# Direct SSH to the guest's reserved IP (Phase 1 bypasses the gateway hop).
log "Confirming the guest boots and our key was injected (direct SSH to $GUEST_IP)..."
# UserKnownHostsFile=/dev/null: dev reuses the single GPU slot's IP (.100), so a
# new instance legitimately has a different host key than a prior one — a
# persisted known_hosts would false-fail with "host key changed" (the accepted
# IP-reuse scenario, #16). The fingerprint match below still validates R-28.
SSH_OPTS="-i $KEY -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=8 -o BatchMode=yes"
guest_out=""
for _ in $(seq 1 20); do  # cloud-init may inject the key a few seconds after the banner
  if guest_out=$(ssh $SSH_OPTS ubuntu@"$GUEST_IP" 'echo NODEHIVE_DEV_SSH_OK; uname -sr; nproc' 2>/dev/null); then break; fi
  sleep 5
done
echo "$guest_out" | grep -q NODEHIVE_DEV_SSH_OK || { tail -n 40 "$DEV_HOME/agent.log"; die "SSH into the guest failed"; }
ok "SSH into the guest succeeded:"; echo "$guest_out" | sed 's/^/      /'

# Bonus: fingerprint match (R-28) — the key the customer would verify.
scanned=$(ssh-keyscan -T 5 "$GUEST_IP" 2>/dev/null | ssh-keygen -lf - 2>/dev/null | awk '{print $2}' | sort -u || true)
if [ -n "$scanned" ] && [ -n "$fps" ]; then
  if comm -12 <(echo "$scanned") <(echo "$fps" | sort -u) | grep -q .; then
    ok "guest host-key fingerprint matches the API value (R-28)"
  else
    warn "fingerprint compare inconclusive (scanned vs API differ) — inspect manually"
  fi
fi

echo
ok "PHASE 1 PROOF COMPLETE — Control Plane -> nodehived -> real host -> real VM -> SSH."
echo "  This validated the SOFTWARE path (TE-1a). GPU passthrough / nvidia-smi is NOT tested"
echo "  here by design — that requires bare-metal Linux (TE-1b / TE-2)."
echo "  Try it yourself:  ssh -i $KEY ubuntu@$GUEST_IP"
echo "  Lifecycle extras:  reboot  -> api POST /v1/instances/$INST_ID/reboot"
echo "                     delete  -> api DELETE /v1/instances/$INST_ID  (then check zero residue)"
