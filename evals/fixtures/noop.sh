#!/usr/bin/env bash
# Stand-in agent for evals/harness_test.sh: changes nothing. Called as: noop.sh <prompt> <result.json>.
set -euo pipefail
echo '{"agent": "noop"}' > "$2"
