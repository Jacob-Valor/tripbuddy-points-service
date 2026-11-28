#!/usr/bin/env bash
# Usage: SIGN_SECRET=... scripts/sign.sh <METHOD> <path?query> [body] [extra curl args...]
# Sends one signed internal call (internal/platform/authn, docs/events.md §3): X-Timestamp, a fresh
# X-Nonce and X-Signature = sha256=hex(HMAC-SHA256(secret, METHOD\nPATH?QUERY\nTIMESTAMP\nNONCE\nhex(sha256(body)))),
# the recipe payments and identity use. Prints the response body; exits non-zero on an HTTP error.
# Env: API_URL (default http://localhost:8080). Dev secrets only.
set -euo pipefail

usage='usage: SIGN_SECRET=... scripts/sign.sh <METHOD> <path?query> [body] [extra curl args...]'
method="${1:?$usage}"
target="${2:?$usage}"
body="${3:-}"
shift $(($# < 3 ? $# : 3))
: "${SIGN_SECRET:?SIGN_SECRET is not set}"
api="${API_URL:-http://localhost:8080}"

ts=$(date +%s)
nonce=$(openssl rand -hex 16)
body_hash=$(printf '%s' "$body" | openssl dgst -sha256 -hex | sed 's/^.* //')
sig=$(printf '%s\n%s\n%s\n%s\n%s' "$method" "$target" "$ts" "$nonce" "$body_hash" |
  openssl dgst -sha256 -hmac "$SIGN_SECRET" -hex | sed 's/^.* //')

args=(-sS --fail-with-body -X "$method" "$api$target" -H "X-Timestamp: $ts" -H "X-Nonce: $nonce" -H "X-Signature: sha256=$sig")
if [ -n "$body" ]; then
  args+=(-H 'Content-Type: application/json' --data-binary "$body")
fi
curl "${args[@]}" "$@"
echo
