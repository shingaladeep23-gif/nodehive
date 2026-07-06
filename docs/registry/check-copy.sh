#!/usr/bin/env bash
# THE forbidden-words scanner (T18a skeleton — stands up before any copy exists,
# audit correction 7). Covers all public surfaces as they land: /site /docs
# /dashboard. Suppression: literal token `copy-ok:<id>` on the matching or
# preceding line, with <id> declared in allowlist.txt; unknown id = violation.
#
# Usage: check-copy.sh [--self-test] [PATH...]   exit 0 clean / 1 violations / 2 usage
set -uo pipefail
cd "$(dirname "$0")"

BANNED=banned.txt
ALLOW=allowlist.txt

scan() {
  local rc=0
  while IFS=$'\t' read -r id pattern; do
    [ -z "$id" ] && continue
    case "$id" in \#*) continue ;; esac
    while IFS= read -r hit; do
      [ -z "$hit" ] && continue
      file=${hit%%:*}; rest=${hit#*:}; line=${rest%%:*}
      # marker on the matching line?
      marker=$(sed -n "${line}p" "$file" | grep -oE 'copy-ok:[a-z0-9-]+' || true)
      # or the immediately preceding line
      if [ -z "$marker" ] && [ "$line" -gt 1 ]; then
        marker=$(sed -n "$((line-1))p" "$file" | grep -oE 'copy-ok:[a-z0-9-]+' || true)
      fi
      if [ -n "$marker" ]; then
        mid=${marker#copy-ok:}
        if grep -q "^${mid}\b" "$ALLOW"; then continue; fi
      fi
      echo "$file:$line:$id:$(echo "$rest" | cut -d: -f2- | head -c 120)"
      rc=1
    done < <(grep -rInE "$pattern" "$@" 2>/dev/null || true)
  done < "$BANNED"
  return $rc
}

if [ "${1:-}" = "--self-test" ]; then
  # Seeded violations must fail; allowlisted negation must pass (T18 exit test).
  if scan testdata/violations >/dev/null; then
    echo "SELF-TEST FAIL: seeded violations not caught"; exit 1
  fi
  if ! scan testdata/allowed >/dev/null; then
    echo "SELF-TEST FAIL: allowlisted negation flagged"; exit 1
  fi
  echo "copy-grep self-test passed"
  exit 0
fi

[ $# -eq 0 ] && set -- ../../site ../../docs/docs ../../controlplane/internal/server/templates
existing=()
for p in "$@"; do [ -e "$p" ] && existing+=("$p"); done
[ ${#existing[@]} -eq 0 ] && { echo "no surfaces yet; clean"; exit 0; }
if scan "${existing[@]}"; then echo "copy grep clean"; exit 0; else exit 1; fi
