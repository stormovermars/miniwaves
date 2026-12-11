#!/bin/sh
# usage: scripts/check-release.sh releases/<version>.md [board.json]
# Validates front-matter keys, that every item id is known, and (version 0.3.30 and later) the template
# sections of releases/TEMPLATE.md. An item id is known when it is in the board file, in a tenant file next to
# it (.miniwaves/*.json) or in the archive; an id found nowhere is a note (it may live on another board),
# a failure only with CHECK_RELEASE_STRICT=1.
f="${1:?usage: check-release.sh release.md [board.json]}"
board="${2:-.miniwaves.json}"
bad=0
problem() { echo "$f: $1"; bad=1; }
[ -f "$f" ] || { echo "$f: not found"; exit 1; }
[ -f "$board" ] || { echo "$board: not found"; exit 1; }
fm=$(tr -d '\r' < "$f" | awk 'NR==1&&$0!="---"{exit} NR>1&&$0=="---"{exit} NR>1{print}')
[ -n "$fm" ] || { echo "$f: missing front matter"; exit 1; }
for k in version date build tested items; do
  printf '%s\n' "$fm" | grep -q "^$k:[[:space:]]*[^[:space:]]" || problem "missing key: $k"
done
# optional: evidence (when present it must not be empty)
printf '%s\n' "$fm" | grep -q "^evidence:" && ! printf '%s\n' "$fm" | grep -q "^evidence:[[:space:]]*[^[:space:]]" && problem "empty key: evidence"
items=$(printf '%s\n' "$fm" | sed -n 's/^items:[[:space:]]*//p' | tr -d '[]' | tr ',' ' ')
bdir=$(dirname "$board")
for id in $items; do
  grep -q "\"$id\"" "$board" && continue
  grep -qs "\"$id\"" "$bdir"/.miniwaves/*.json "$bdir"/.miniwaves/archive/*.json 2>/dev/null && continue
  if [ "${CHECK_RELEASE_STRICT:-0}" = 1 ]; then problem "item not in board: $id"
  else echo "$f: note: $id is not on this board (another board?)" >&2; fi
done
# template sections: required from 0.3.30
ver=$(printf '%s\n' "$fm" | sed -n 's/^version:[[:space:]]*//p' | tr -d ' \r')
newest=$(printf '%s\n0.3.30\n' "$ver" | sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)
if [ -n "$ver" ] && [ "$newest" = "$ver" ]; then
  body=$(tr -d '\r' < "$f")
  for h in "## Restart needed?" "## Defaults after upgrading" "## Side effects" "## Features by audience" "### Coordinator" "### Worker" "### Human"; do
    printf '%s\n' "$body" | grep -qx "$h" || problem "missing section: $h"
  done
  for a in Coordinator Worker Human; do
    printf '%s\n' "$body" | awk -v h="### $a" '$0==h{on=1;next} /^#{2,3} /{on=0} on&&/`[^`]+`/{found=1} END{exit !found}' || problem "no example command in backticks under: ### $a"
  done
fi
exit $bad
