#!/usr/bin/env bash
# D5 docs-sync (R-39, mechanized): api.md's <!-- endpoint: --> annotations must
# equal the customer /v1 surface registered in server.go — no missing docs, no
# phantom docs, and never an agent/admin path (customer /v1 ONLY).
set -euo pipefail
cd "$(dirname "$0")/.."

doc=$(grep -oE '<!-- endpoint: (GET|POST|PATCH|DELETE|PUT) /v1/[^ ]+ -->' docs/api.md \
  | sed -E 's/<!-- endpoint: //; s/ -->//' | sort)
code=$(grep -oE 'mux\.HandleFunc\("(GET|POST|PATCH|DELETE|PUT) /v1/[^"]+"' \
  ../controlplane/internal/server/server.go \
  | sed -E 's/mux\.HandleFunc\("//; s/"$//' | grep -vE '^[A-Z]+ /v1/admin/' | sort)

if [ "$doc" != "$code" ]; then
  echo "api.md is OUT OF SYNC with the implemented customer /v1 surface:"
  diff <(echo "$doc") <(echo "$code") || true
  exit 1
fi
if grep -nE '(/agent/|/v1/admin/)' docs/api.md; then
  echo "api.md documents internal paths — customer /v1 only (R-39)"
  exit 1
fi
echo "api.md matches the customer /v1 surface ($(echo "$doc" | wc -l) endpoints)"
