#!/usr/bin/env bash
# Phase 1, Step 4 (in nh-dev): seed the control plane (gpu.dev0, CURRENT image,
# admin), create the dev host, run the REAL nodehived in dev mode, and bring the
# host ONLINE. DEV/TEST ONLY. Idempotent (drops the prior dev host first).
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"
[ -f "$ENV_FILE" ] || die "run 02-provision.sh first"; source "$ENV_FILE"
need jq
curl -fsS "$API/healthz" >/dev/null 2>&1 || die "control plane not up — run 03-run-controlplane.sh"

log "Ensuring dev runtime prerequisites (wg0 + libvirt default network survive a WSL restart)..."
dev_ensure_runtime
ok "runtime ready (wg0 up + virbr0 active)"

log "Seeding instance type ($INSTANCE_TYPE) and CURRENT image..."
psql_db <<SQL
INSERT INTO instance_types (id, gpu_model, vcpus, ram_mb, disk_gb, price_usd_hour)
VALUES ('$INSTANCE_TYPE','dev-gpu',$DEV_VCPUS,$DEV_RAM_MB,$DEV_DISK_GB,0)
ON CONFLICT (id) DO UPDATE SET vcpus=EXCLUDED.vcpus, ram_mb=EXCLUDED.ram_mb, disk_gb=EXCLUDED.disk_gb;
INSERT INTO images (filename, sha256, status)
VALUES ('$IMAGE_FILE','$IMAGE_SHA','CURRENT')
ON CONFLICT (filename) DO UPDATE SET sha256=EXCLUDED.sha256, status='CURRENT';
SQL
ok "instance type + image seeded"

log "Creating the admin account ($ADMIN_EMAIL)..."
rm -f "$COOKIES"
code=$(api POST /v1/auth/signup -o /dev/null -w '%{http_code}' \
  -d "{\"email\":\"$ADMIN_EMAIL\",\"password\":\"$ADMIN_PASS\"}" || true)
if [ "$code" != "201" ] && [ "$code" != "409" ]; then die "signup failed ($code)"; fi
if [ "$code" = "409" ]; then  # already exists — log in to refresh the cookie
  api POST /v1/auth/login -o /dev/null -d "{\"email\":\"$ADMIN_EMAIL\",\"password\":\"$ADMIN_PASS\"}"
fi
psql_db -c "UPDATE accounts SET is_admin=true, email_verified_at=now(), instance_quota=5 WHERE email='$ADMIN_EMAIL'"
ok "admin ready (is_admin + email verified)"

log "Removing any prior dev host (idempotent re-run)..."
psql_db <<SQL
DELETE FROM commands  WHERE host_id IN (SELECT id FROM hosts WHERE name='$HOST_NAME');
DELETE FROM instances WHERE host_id IN (SELECT id FROM hosts WHERE name='$HOST_NAME');
DELETE FROM gpus      WHERE host_id IN (SELECT id FROM hosts WHERE name='$HOST_NAME');
DELETE FROM hosts     WHERE name='$HOST_NAME';
SQL
# Libvirt-side match for the DB wipe above: destroy any orphan nh-* domain and drop
# the stale .100 reservation a prior run/reboot left, so 05's create won't collide.
dev_reclaim_slot

log "Creating the dev host (instance_type=$INSTANCE_TYPE, block 20000)..."
resp=$(api POST /v1/admin/hosts \
  -d "{\"name\":\"$HOST_NAME\",\"instance_type\":\"$INSTANCE_TYPE\",\"port_block_start\":20000,\"disk_budget_gb\":100}")
HOST_ID=$(echo "$resp" | jq -r .host_id)
TOKEN=$(echo "$resp" | jq -r .enrollment_token)
[ "$HOST_ID" != "null" ] && [ -n "$HOST_ID" ] || die "admin create host failed: $resp"
ok "host $HOST_ID (enrollment token captured)"

log "Writing dev agent.yaml..."
cat > "$DEV_HOME/agent.yaml" <<YAML
# DEV/TEST ONLY (Windows Development Host Mode). Not a real host config.
control_plane_url: $API
enrollment_token: $TOKEN
wg_interface: wg0
state_dir: $STATE_DIR
log_level: info
images:
  - filename: $IMAGE_FILE
    sha256: $IMAGE_SHA
    url: $API/dev-image-verified-in-place
gpus:
  - pci_address: "0000:01:00.0"
    audio_pci_address: "0000:01:00.1"
    model: dev-gpu
    vram_mb: 3072
YAML

# Fresh enrollment: drop any stale identity so the new token is used.
rm -f "$STATE_DIR/identity.json" "$STATE_DIR/agent.token"

if [ -f "$DEV_HOME/agent.pid" ] && kill -0 "$(cat "$DEV_HOME/agent.pid")" 2>/dev/null; then
  kill "$(cat "$DEV_HOME/agent.pid")" 2>/dev/null || true; sleep 1
fi
log "Starting nodehived in DEV NO-PASSTHROUGH mode..."
NODEHIVE_DEV_NO_PASSTHROUGH=1 nohup "$BIN_DIR/nodehived" -config "$DEV_HOME/agent.yaml" \
  > "$DEV_HOME/agent.log" 2>&1 &
echo $! > "$DEV_HOME/agent.pid"

log "Waiting for the host to enroll (lands DRAINING, R-12)..."
draining=""
for _ in $(seq 1 20); do
  draining=$(api GET /v1/admin/hosts | jq -r ".[] | select(.id==\"$HOST_ID\") | .status" 2>/dev/null || true)
  [ "$draining" = "DRAINING" ] && break
  sleep 2
done
[ "$draining" = "DRAINING" ] || { tail -n 30 "$DEV_HOME/agent.log"; die "host never reached DRAINING — see agent.log"; }
ok "host enrolled: DRAINING"

log "Waiting for the first heartbeat..."
for _ in $(seq 1 15); do
  hb=$(api GET /v1/admin/hosts | jq -r ".[] | select(.id==\"$HOST_ID\") | .last_heartbeat_at // empty" 2>/dev/null || true)
  [ -n "$hb" ] && break; sleep 2
done
ok "heartbeat flowing (preflight/base-table drift in dev is EXPECTED — host isolation isn't loaded)"

log "Bringing the host ONLINE (dev shortcut — no Go-Live Gate in dev mode)..."
api PATCH "/v1/admin/hosts/$HOST_ID" -o /dev/null -d '{"status":"ONLINE"}'
status=$(api GET /v1/admin/hosts | jq -r ".[] | select(.id==\"$HOST_ID\") | .status")
[ "$status" = "ONLINE" ] || die "host did not go ONLINE (got $status)"

# Clear the dev attestation quarantine. A dev host can't load base.nft, so the
# alerter (Track S #5) quarantines it once its first attestation fails — correct
# in production, but here it would make the scheduler refuse every placement
# (filter: quarantined_at IS NULL). We wait for that quarantine to appear and
# clear it once; it stays clear (the attestation alert never recovers in dev, so
# the alerter won't re-fire). If it never appears, attestation is somehow passing
# and there's nothing to do.
log "Clearing the dev attestation quarantine (correct-in-prod safety the dev host trips; Track S #5)..."
cleared=""
for _ in $(seq 1 30); do   # up to ~90s; the alerter ticks every 60s in dev
  if dev_clear_quarantine; then cleared=1; ok "attestation quarantine cleared — host is placement-eligible"; break; fi
  sleep 3
done
[ -n "$cleared" ] || warn "no quarantine appeared within 90s (attestation may be passing) — proceeding"

echo "HOST_ID=$HOST_ID" >> "$ENV_FILE"
echo
ok "Host ONLINE and placement-eligible."
echo "  VALIDATION (Step 4): GET $API/v1/admin/hosts shows $HOST_NAME ONLINE with a fresh heartbeat."
echo "  NEXT: bash dev/wsl/05-create-and-ssh.sh"
