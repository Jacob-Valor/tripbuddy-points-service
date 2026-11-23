#!/usr/bin/env bash
# Stand-in agent for evals/harness_test.sh: the correct fix for case 0003 (restore the Lao day in
# internal/earn/earn.go, tests untouched). Called as: fix-0003.sh <prompt> <result.json>.
set -euo pipefail
perl -0pi -e 's/t\.UTC\(\)\.Date\(\)/t.In(Lao).Date()/' internal/earn/earn.go
echo '{"agent": "fix-0003"}' > "$2"
