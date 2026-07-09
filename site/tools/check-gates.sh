#!/usr/bin/env bash
# Publish gate (T16): a production publish is blocked while any GATES.md row
# is OPEN; previews always pass — building is not gated, publishing is (R-04).
set -euo pipefail
cd "$(dirname "$0")/.."

env=""
if [ "${1:-}" = "--env" ]; then env="${2:-}"; fi
case "$env" in
  production|preview) ;;
  *) echo "usage: check-gates.sh --env production|preview"; exit 2 ;;
esac

open=$(grep -cE '^\|.+\| *OPEN *\|$' GATES.md || true)
if [ "$env" = "production" ] && [ "$open" -gt 0 ]; then
  echo "publish BLOCKED: $open gate(s) still OPEN in GATES.md:"
  grep -E '^\|.+\| *OPEN *\|$' GATES.md
  exit 1
fi
echo "gates: $open OPEN — $env deploy allowed"
