#!/usr/bin/env bash
# Usage: scripts/cover-check.sh [coverage profile]
# Coverage floors for the money rules, per package (own-package tests). With a profile (CI passes the
# one from its full test run) nothing is re-run; without one, a fresh profile is made for the two
# packages only (no Docker needed).
# Floors sit just under the actual numbers (earn 100%, ledger 97.1%): ratchet them up, never down,
# without the tech lead's OK. Env: EARN_COVER_MIN (default 98), LEDGER_COVER_MIN (default 95).
set -euo pipefail

earn_min="${EARN_COVER_MIN:-98}"
ledger_min="${LEDGER_COVER_MIN:-95}"
module=$(go list -m)

profile="${1:-}"
if [ -z "$profile" ]; then
  profile=$(mktemp)
  trap 'rm -f "$profile"' EXIT
  go test -count=1 -coverprofile="$profile" ./internal/earn ./internal/ledger >/dev/null
fi
[ -s "$profile" ] || { echo "coverage profile $profile is missing or empty"; exit 1; }

# Profile lines: <import path>/<file>.go:<pos> <statements> <hit count>. A package is the file's
# directory exactly, so internal/ledger does not include internal/ledger/pgrepo.
pct() {
  awk -v dir="$module/$1" 'NR > 1 {
      file = $1; sub(/:.*/, "", file); d = file; sub(/\/[^\/]*$/, "", d)
      if (d != dir) next
      # A block appears once per test binary that loaded it (with -coverpkg, once per package):
      # count its statements once, as covered when any binary ran it.
      key = $1
      if (!(key in stmts)) { stmts[key] = $2; total += $2 }
      if ($3 > 0 && !(key in hit)) { hit[key] = 1; covered += $2 }
    }
    END { if (total) printf "%.1f", 100 * covered / total }' "$profile"
}

fail=0
for spec in "internal/earn:$earn_min" "internal/ledger:$ledger_min"; do
  pkg="${spec%%:*}" min="${spec##*:}"
  got=$(pct "$pkg")
  if [ -z "$got" ]; then echo "$pkg: no coverage data in $profile"; fail=1; continue; fi
  if awk -v g="$got" -v m="$min" 'BEGIN { exit !(g < m) }'; then
    echo "$pkg coverage ${got}% < ${min}% floor"; fail=1
  else
    echo "$pkg coverage ${got}% (floor ${min}%)"
  fi
done
[ "$fail" -eq 0 ] && echo "coverage floors met"
exit "$fail"
