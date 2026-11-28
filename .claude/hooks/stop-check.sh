#!/usr/bin/env bash
# Stop: when the working tree changes Go, SQL or go.mod (vs HEAD, untracked included), run the fast
# gate `make vet lint test-short` (no Docker) before Claude may stop. Exit 2 with the failing output
# keeps Claude working (Claude Code caps consecutive Stop-hook continuations). STOP_CHECK=off skips.
set -euo pipefail

cat >/dev/null # hook input (unused)
[ "${STOP_CHECK:-}" = "off" ] && exit 0

root="${CLAUDE_PROJECT_DIR:-$(pwd)}"
cd "$root"

changed=$(git status --porcelain --untracked-files=all 2>/dev/null |
  sed -E 's/^.{3}//; s/.* -> //' | grep -E '(\.go|\.sql|(^|/)go\.mod)$' || true)
[ -z "$changed" ] && exit 0

# Tools come from PATH, or from the nix dev shell when PATH lacks them.
run=(make vet lint test-short)
if ! command -v golangci-lint >/dev/null 2>&1 && command -v nix >/dev/null 2>&1; then
  run=(nix develop -c "${run[@]}")
fi

if ! out=$("${run[@]}" 2>&1); then
  {
    echo "Stop check failed: 'make vet lint test-short' on your changes ($(wc -l <<<"$changed" | tr -d ' ') Go/SQL files). Fix it before finishing (STOP_CHECK=off skips):"
    tail -n 60 <<<"$out"
  } >&2
  exit 2
fi
exit 0
