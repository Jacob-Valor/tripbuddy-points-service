#!/usr/bin/env bash
# PostToolUse (Edit|Write|MultiEdit): formats the Go file that changed, so drift never builds up.
set -euo pipefail

file=$(jq -r '.tool_input.file_path // empty')
case "$file" in
  *.go) [ -f "$file" ] && command -v gofmt >/dev/null && gofmt -w "$file" ;;
esac
exit 0
