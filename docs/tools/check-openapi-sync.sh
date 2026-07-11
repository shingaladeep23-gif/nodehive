#!/usr/bin/env bash
# OpenAPI sync (5.6): docs/openapi.yaml must parse AND its (method, path) set must
# exactly equal api.md's <!-- endpoint: --> annotations — which check-api-sync.sh
# already ties to server.go. Result: server.go <=> api.md <=> openapi.yaml.
set -euo pipefail
cd "$(dirname "$0")/.."

# Pick a python whose --version actually runs (python3 is a broken Store alias
# on some Windows dev boxes; CI's python3 is real).
py=""
for cand in python3 python py; do
  if command -v "$cand" >/dev/null 2>&1 && "$cand" --version >/dev/null 2>&1; then py="$cand"; break; fi
done
[ -n "$py" ] || { echo "no working python found"; exit 1; }

# 1. Validate the YAML parses (and is an OpenAPI doc).
$py - <<'PY'
import sys, yaml
with open("docs/openapi.yaml") as f:
    spec = yaml.safe_load(f)
assert spec.get("openapi", "").startswith("3."), "not an OpenAPI 3.x document"
assert spec.get("paths"), "no paths"
PY

# 2. (method, path) pairs from openapi.yaml, normalized to "METHOD /v1/...".
spec_pairs=$($py - <<'PY'
import yaml
spec = yaml.safe_load(open("docs/openapi.yaml"))
out = []
for path, item in spec["paths"].items():
    for method in item:
        if method.lower() in ("get","post","put","patch","delete"):
            out.append(f"{method.upper()} {path}")
print("\n".join(sorted(out)))
PY
)
spec_pairs=$(echo "$spec_pairs" | tr -d '\r')

# 3. Endpoint annotations from api.md (the source of truth vs server.go).
doc_pairs=$(grep -oE '<!-- endpoint: (GET|POST|PATCH|DELETE|PUT) /v1/[^ ]+ -->' docs/api.md \
  | sed -E 's/<!-- endpoint: //; s/ -->//' | tr -d '\r' | sort)

if [ "$spec_pairs" != "$doc_pairs" ]; then
  echo "openapi.yaml is OUT OF SYNC with api.md endpoints:"
  diff <(echo "$doc_pairs") <(echo "$spec_pairs") || true
  exit 1
fi
echo "openapi.yaml matches api.md ($(echo "$spec_pairs" | wc -l) operations)"
