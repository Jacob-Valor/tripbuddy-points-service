#!/usr/bin/env bash
# PreToolUse (Bash): the agent may act up to the production gate and never past it.
# Blocks commands that reach production unless a named release authorization is set.
set -euo pipefail

cmd=$(jq -r '.tool_input.command // empty')
[ -z "$cmd" ] && exit 0

lower=$(tr '[:upper:]' '[:lower:]' <<<"$cmd")
if [[ "$lower" =~ (^|[^a-z])(prod|production)([^a-z]|$) ]] &&
   [[ "$lower" =~ (deploy|migrate|goose|psql|kubectl|helm|rollout|docker[[:space:]]+push) ]]; then
  if [ -z "${RELEASE_APPROVAL:-}" ]; then
    echo "Production needs a release authorization: the release manager sets RELEASE_APPROVAL=<their name and ticket> for this session. Prepare the release and stop here." >&2
    exit 2
  fi
fi
exit 0
