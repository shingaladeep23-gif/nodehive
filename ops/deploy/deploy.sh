#!/usr/bin/env bash
# NodeHive control-plane deploy (T23/T24). Runs on the VPS; CI ships build/<sha>
# to /opt/nodehive/releases/<sha> over the forced-command deploy key first.
# Atomic symlink flip + restart; rollback = re-point the symlink (< 60 s).
# nodehive-api applies additive-only migrations on startup, so the OLD binary
# runs against the (forward-compatible) NEW schema — that is what makes rollback
# a symlink flip, never a migration rollback.
set -euo pipefail
SHA="${1:?usage: deploy.sh <git-sha>}"
REL="/opt/nodehive/releases/$SHA"
[[ -x "$REL/nodehive-api" ]] || { echo "FAIL: release $SHA not staged at $REL"; exit 1; }

# capture current for rollback
readlink -f /opt/nodehive/current > /opt/nodehive/.previous 2>/dev/null || true

# atomic flip
ln -sfn "$REL" /opt/nodehive/current.tmp
mv -Tf /opt/nodehive/current.tmp /opt/nodehive/current
systemctl restart nodehive-api      # ~1-2s blip; agents back off + retry, queue is in the DB

# smoke
for i in $(seq 1 20); do
  if curl -fsS http://127.0.0.1:8080/healthz | grep -q '"db":"ok"'; then echo "smoke ok"; ok=1; break; fi
  sleep 1
done
if [[ "${ok:-}" != 1 ]]; then
  echo "SMOKE FAILED — rollback: ops/deploy/rollback.sh"
  exit 78
fi

# keep last 5 releases
ls -1dt /opt/nodehive/releases/*/ 2>/dev/null | tail -n +6 | xargs -r rm -rf
echo "deployed $SHA"
