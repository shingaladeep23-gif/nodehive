#!/usr/bin/env bash
# Internal-link resolution (launch checklist #10, CI-checkable part): every
# root-relative href/src must map to a file in /site; mailto links must all be
# the single public address (R-26). External https targets are click-tested
# manually at publish (checklist #10 remains a manual row for those).
set -euo pipefail
cd "$(dirname "$0")/.."
rc=0

while IFS= read -r link; do
  path=${link%%#*}          # drop fragment
  [ -z "$path" ] && continue
  f=${path#/}
  [ -z "$f" ] && f=index.html
  if [ -d "$f" ]; then f="${f%/}/index.html"; fi
  if [ ! -e "$f" ]; then
    echo "broken internal link: $link"
    rc=1
  fi
done < <(grep -rhoE '(href|src)="/[^"]*"' --include='*.html' . | sed -E 's/^(href|src)="//; s/"$//' | sort -u)

bad_mail=$(grep -rhoE 'mailto:[^"]+' --include='*.html' . | sort -u | grep -v '^mailto:hello@nodehive\.io$' || true)
if [ -n "$bad_mail" ]; then
  echo "non-canonical contact address (R-26 wants hello@nodehive.io only):"
  echo "$bad_mail"
  rc=1
fi

# nav contract (§2.9, R-26): NodeHive · Pricing · Docs · Hosts · [Sign in],
# on every page; the status link stays CUT.
for f in $(find . -name '*.html'); do
  for want in '>Pricing</a>' 'https://docs.nodehive.io/">Docs</a>' '/hosts/">Hosts</a>' '>Sign in</a>'; do
    if ! grep -qF "$want" "$f"; then echo "$f: nav contract broken (missing $want)"; rc=1; fi
  done
  if grep -qiE 'href="[^"]*status' "$f"; then echo "$f: status link must stay cut (R-26)"; rc=1; fi
done

# hero hostname uses the real nh-<short8> form (§2.9)
if ! grep -qE 'nh-[0-9a-f]{8}' index.html; then
  echo "index.html: hero terminal must show an nh-<short8> hostname"
  rc=1
fi

[ $rc -eq 0 ] && echo "site links + nav contract clean"
exit $rc
