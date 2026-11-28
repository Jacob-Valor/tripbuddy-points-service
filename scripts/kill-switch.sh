#!/usr/bin/env bash
# Usage: ADMIN_SECRET=... scripts/kill-switch.sh list
#        ADMIN_SECRET=... scripts/kill-switch.sh set <key> on|off "<reason>" [actor]
# Signs an admin call with ADMIN_SECRET (scripts/sign.sh; GET signs the empty body) and prints the
# response body. Env: API_URL (default http://localhost:8080). actor defaults to $USER.
set -euo pipefail

usage='usage: scripts/kill-switch.sh list | set <key> on|off "<reason>" [actor]'
: "${ADMIN_SECRET:?ADMIN_SECRET is not set}"
sign="$(dirname "$0")/sign.sh"

case "${1:-}" in
list)
  SIGN_SECRET="$ADMIN_SECRET" exec "$sign" GET /internal/v1/kill-switches
  ;;
set)
  key="${2:?$usage}"
  case "${3:-}" in
  on) off=false ;;
  off) off=true ;;
  *) echo "$usage" >&2; exit 2 ;;
  esac
  reason="${4:?$usage}"
  actor="${5:-${USER:-ops}}"
  body=$(python3 -c 'import json,sys; print(json.dumps({"off": sys.argv[1] == "true", "reason": sys.argv[2], "actor_id": sys.argv[3]}, separators=(",", ":")))' \
    "$off" "$reason" "$actor")
  SIGN_SECRET="$ADMIN_SECRET" exec "$sign" PUT "/internal/v1/kill-switches/$key" "$body"
  ;;
*)
  echo "$usage" >&2
  exit 2
  ;;
esac
