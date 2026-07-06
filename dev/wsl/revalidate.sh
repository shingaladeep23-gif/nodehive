#!/usr/bin/env bash
# One-off (DEV): delete any active instance to free the GPU, then run 05 to
# validate CREATE with the now-immutable (+i) backing image under unprivileged
# qemu. Kept as a script (not inline) to avoid PowerShell quoting mangling.
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"
need jq
curl -fsS "$API/healthz" >/dev/null 2>&1 || die "control plane not up"

# Delete every non-terminal instance for the dev account so the GPU frees.
ids=$(api GET /v1/instances | jq -r '.[] | select(.state!="DESTROYED" and .state!="FAILED") | .id')
for id in $ids; do
  log "Deleting $id..."
  api DELETE "/v1/instances/$id" -o /dev/null
  for _ in $(seq 1 40); do
    s=$(api GET "/v1/instances/$id" | jq -r '.state // "gone"')
    if [ "$s" = "DESTROYED" ] || [ "$s" = "gone" ] || [ "$s" = "FAILED" ]; then break; fi
    sleep 3
  done
  ok "$id -> $s"
done

log "Creating a fresh instance against the immutable backing image..."
bash "$NH_WSL_DIR/05-create-and-ssh.sh"
