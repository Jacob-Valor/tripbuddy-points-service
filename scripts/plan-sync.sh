#!/usr/bin/env bash
# Usage: scripts/plan-sync.sh <base>   (make plan-sync BASE=origin/develop; CI job `plan-sync`)
# A change to code (internal/, cmd/, db/; generated sqlc *db/ packages and *_test.go excluded) must
# update the plan it implements. Reads the PR body from $PR_BODY:
#   - `Intent: intent/NNNN-slug` lines: each named folder's plan.md must be in the diff;
#   - else `Plan: n/a — <reason>`: passes (small fix, dependency bump, ...);
#   - else any intent/*/plan.md in the diff passes; nothing → fail.
# The diff is <base>...HEAD (from the merge base), as GitHub shows it.
set -euo pipefail

base="${1:?usage: scripts/plan-sync.sh <base>}"
cd "$(dirname "$0")/.."

changed=$(git diff --name-only "$base...HEAD")
code=$(printf '%s\n' "$changed" | grep -E '^(internal|cmd|db)/' |
  grep -vE '^internal/(.+/)?[a-z]+db/|_test\.go$' || true)
plans=$(printf '%s\n' "$changed" | grep -E '^intent/[^/]+/plan\.md$' || true)

if [ -z "$code" ]; then
  echo "plan-sync: no code change under internal/, cmd/ or db/ vs $base; nothing to check."
  exit 0
fi

body="${PR_BODY:-}"
intents=$(printf '%s\n' "$body" | tr -d '\r' | sed -nE 's#^[[:space:]]*Intent:[[:space:]]*(intent/[0-9]{4}-[A-Za-z0-9._-]+)/?[[:space:]]*$#\1#p')
na=$(printf '%s\n' "$body" | tr -d '\r' | grep -E '^[[:space:]]*Plan:[[:space:]]*n/a[[:space:]]*(—|-|--)[[:space:]]*[^[:space:]]' || true)

fail() {
  echo "plan-sync: FAIL. $1" >&2
  echo "Code changed vs $base:" >&2
  printf '%s\n' "$code" | sed 's/^/  /' >&2
  cat >&2 <<'EOF'
Fix one of:
  - update intent/NNNN-slug/plan.md in this PR (files, steps, what changed from the plan) and put
    `Intent: intent/NNNN-slug` in the PR body;
  - or, for a change with no plan (small fix, dependency bump), put `Plan: n/a — <reason>` in the PR body.
See AGENTS.md "Pull requests".
EOF
  exit 1
}

if [ -n "$intents" ]; then
  while IFS= read -r dir; do
    [ -d "$dir" ] || fail "PR body links $dir, which does not exist."
    printf '%s\n' "$plans" | grep -qx "$dir/plan.md" || fail "PR body links $dir, but $dir/plan.md is not in the diff."
    echo "plan-sync: ok, $dir/plan.md is updated."
  done <<< "$intents"
  exit 0
fi

if [ -n "$na" ]; then
  echo "plan-sync: ok, PR body says: $(printf '%s\n' "$na" | head -1 | sed -E 's/^[[:space:]]+//')"
  exit 0
fi

if [ -n "$plans" ]; then
  echo "plan-sync: ok, plan updated: $(echo "$plans" | tr '\n' ' ')"
  echo "plan-sync: note: no \`Intent: intent/NNNN-slug\` line in the PR body; ai-review needs it to find the intent."
  exit 0
fi

fail "no intent/*/plan.md changed and the PR body has neither \`Intent: intent/NNNN-slug\` nor \`Plan: n/a — <reason>\`."
