#!/usr/bin/env bash
# Roll back the control plane to the previous release (< 60 s; symlink flip +
# restart). Safe because migrations are additive-only — the previous binary runs
# against the current schema.
set -euo pipefail
PREV="$(cat /opt/nodehive/.previous 2>/dev/null || true)"
[[ -n "$PREV" && -x "$PREV/nodehive-api" ]] || { echo "FAIL: no usable previous release recorded"; exit 1; }
ln -sfn "$PREV" /opt/nodehive/current.tmp
mv -Tf /opt/nodehive/current.tmp /opt/nodehive/current
systemctl restart nodehive-api
for i in $(seq 1 20); do
  curl -fsS http://127.0.0.1:8080/healthz | grep -q '"db":"ok"' && { echo "rolled back to $PREV"; exit 0; }
  sleep 1
done
echo "FAIL: healthz not ok after rollback"; exit 78
