#!/usr/bin/env bash
# Phase 1, Step 3 (in nh-dev): run the REAL control-plane monolith on plain
# HTTP and wait for /healthz. DEV/TEST ONLY (no TLS; CookieSecure=false).
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

[ -x "$BIN_DIR/nodehive-api" ] || die "nodehive-api not built — run 02-provision.sh"

# Stop a previous instance if any (idempotent re-run).
if [ -f "$DEV_HOME/cp.pid" ] && kill -0 "$(cat "$DEV_HOME/cp.pid")" 2>/dev/null; then
  log "Stopping previous nodehive-api ($(cat "$DEV_HOME/cp.pid"))..."
  kill "$(cat "$DEV_HOME/cp.pid")" 2>/dev/null || true
  sleep 1
fi

log "Starting nodehive-api on $API_ADDR (migrations auto-applied)..."
NH_DSN="$DSN" \
NH_ADDR="$API_ADDR" \
NH_MIGRATIONS_DIR="$REPO/migrations" \
NH_GATEWAY_HOST="dev-gateway.local" \
NH_BASE_URL="$API" \
NH_COOKIE_SECURE="false" \
NH_MAIL_FILE="$DEV_HOME/mail.log" \
  nohup "$BIN_DIR/nodehive-api" > "$DEV_HOME/cp.log" 2>&1 &
echo $! > "$DEV_HOME/cp.pid"

log "Waiting for /healthz..."
if wait_for "healthz" 30 bash -c "curl -fsS $API/healthz | grep -q '\"status\":\"ok\"'"; then
  ok "control plane healthy: $(curl -sS "$API/healthz")"
else
  echo "---- last 30 lines of cp.log ----"; tail -n 30 "$DEV_HOME/cp.log" || true
  die "control plane did not become healthy — see $DEV_HOME/cp.log"
fi

echo
echo "  VALIDATION (Step 3): GET $API/healthz returns {\"status\":\"ok\",\"db\":\"ok\"}."
echo "  NEXT: bash dev/wsl/04-seed-and-enroll.sh"
