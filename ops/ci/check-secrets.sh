#!/usr/bin/env bash
# Secret-pattern grep (§2.11 PR gate). Exits non-zero on any hit outside
# allowlisted fixture paths.
set -euo pipefail
cd "$(dirname "$0")/../.."

PATTERNS='nh_live_[0-9A-Za-z]{20,}|nh_host_[0-9A-Za-z]{20,}|nh_enroll_[0-9A-Za-z]{20,}|BEGIN (RSA|OPENSSH|EC) PRIVATE KEY|AKIA[0-9A-Z]{16}|password\s*=\s*"[^"]{8,}"'

hits=$(grep -rInE "$PATTERNS" \
  --include='*.go' --include='*.sql' --include='*.yml' --include='*.yaml' \
  --include='*.sh' --include='*.md' --include='*.conf' \
  --exclude-dir=.git --exclude-dir=design --exclude-dir=testdata . \
  | grep -v 'check-secrets.sh' \
  | grep -v '_test\.go:.*PRIVATE KEY' || true)

if [ -n "$hits" ]; then
  echo "SECRET PATTERN HITS:"
  echo "$hits"
  exit 1
fi
echo "secret grep clean"
