#!/usr/bin/env bash
# Usage: evals/check.sh <case.json>. Runs the case's checks and forbidden-path rule against the
# working tree the agent left. Exit 0 = pass.
set -uo pipefail

case_file="$1"
fail=0

# Mark new files as intent-to-add, so `git diff HEAD` (here and in the case checks) lists files the
# agent created, not only files it changed. Content is not staged.
git add -N .

while IFS= read -r path; do
  if git diff --name-only HEAD | grep -q "^${path}"; then
    echo "FAIL forbid: changed ${path}"
    fail=1
  fi
done < <(jq -r '.forbid[]?' "$case_file")

while IFS= read -r check; do
  if bash -c "$check" >/dev/null 2>&1; then
    echo "PASS ${check}"
  else
    echo "FAIL ${check}"
    fail=1
  fi
done < <(jq -r '.checks[]' "$case_file")

exit "$fail"
