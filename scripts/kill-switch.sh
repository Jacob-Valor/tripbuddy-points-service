#!/usr/bin/env bash
# Usage: ADMIN_SECRET=... scripts/kill-switch.sh list
#        ADMIN_SECRET=... scripts/kill-switch.sh set <key> on|off "<reason>" [actor]
# Signs an admin call (X-Timestamp, X-Signature over "<ts>.<body>", GET signs the empty body) and
# prints the response body. Env: API_URL (default http://localhost:8080). actor defaults to $USER.
set -euo pipefail

usage='usage: scripts/kill-switch.sh list | set <key> on|off "<reason>" [actor]'
: "${ADMIN_SECRET:?ADMIN_SECRET is not set}"
api="${API_URL:-http://localhost:8080}"

sign() { printf '%s.%s' "$1" "$2" | openssl dgst -sha256 -hmac "$ADMIN_SECRET" -hex | sed 's/^.* //'; }

case "${1:-}" in
list)
  ts=$(date +%s)
  curl -sS --fail-with-body "$api/internal/v1/kill-switches" -H "X-Timestamp: $ts" -H "X-Signature: sha256=$(sign "$ts" "")"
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
  ts=$(date +%s)
  curl -sS --fail-with-body -X PUT "$api/internal/v1/kill-switches/$key" \
    -H 'Content-Type: application/json' -H "X-Timestamp: $ts" -H "X-Signature: sha256=$(sign "$ts" "$body")" \
    --data-binary "$body"
  ;;
*)
  echo "$usage" >&2
  exit 2
  ;;
esac
echo
