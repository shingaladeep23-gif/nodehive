#!/usr/bin/env bash
# In-distro cleanup: stop the dev processes, destroy dev VMs, clear dev nft/wg.
# Use --full to also drop the dev database. For COMPLETE removal of everything,
# run dev/wsl/99-teardown.ps1 from Windows (unregisters the distro). DEV ONLY.
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

log "Stopping dev processes..."
for p in agent cp; do
  if [ -f "$DEV_HOME/$p.pid" ]; then kill "$(cat "$DEV_HOME/$p.pid")" 2>/dev/null || true; rm -f "$DEV_HOME/$p.pid"; fi
done

log "Destroying dev VMs (nh-*)..."
for d in $(virsh list --all --name 2>/dev/null | grep '^nh-' || true); do
  virsh destroy "$d" 2>/dev/null || true
  virsh undefine "$d" --nvram 2>/dev/null || true
done
rm -rf "$STATE_DIR/instances"/* 2>/dev/null || true

log "Clearing the dev nft table + wg0..."
nft delete table inet nodehive 2>/dev/null || true
ip link del wg0 2>/dev/null || true

if [ "${1:-}" = "--full" ]; then
  log "Dropping the dev database..."
  psql_root -c "DROP DATABASE IF EXISTS nodehive" 2>/dev/null || true
  rm -f "$STATE_DIR/identity.json" "$STATE_DIR/agent.token"
  ok "full teardown (db dropped). Re-run from 02-provision.sh."
else
  ok "soft teardown. Re-run 03 -> 04 -> 05 to go again, or pass --full to drop the db."
fi
