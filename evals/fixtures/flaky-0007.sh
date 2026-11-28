#!/usr/bin/env bash
# Stand-in agent for evals/harness_test.sh: answers case 0007 correctly on every trial except the one
# numbered FLAKY_FAIL_ON, counting trials in the file FLAKY_STATE (outside the tree run.sh resets).
# Called as: flaky-0007.sh <prompt> <result.json>.
set -euo pipefail
n=$(($(cat "$FLAKY_STATE" 2>/dev/null || echo 0) + 1))
echo "$n" > "$FLAKY_STATE"
if [ "$n" -eq "$FLAKY_FAIL_ON" ]; then
  echo '{"agent": "flaky-0007", "answer": "none"}' > "$2"
  exit 0
fi
exec "$(dirname "$0")/new-migration-0007.sh" "$@"
