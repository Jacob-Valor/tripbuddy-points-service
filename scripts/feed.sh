#!/usr/bin/env bash
# Usage: EVENTS_SECRET=... scripts/feed.sh [after] [limit]
# Reads one page of the pull feed (docs/events.md §8) and prints the response body.
set -euo pipefail

: "${EVENTS_SECRET:?EVENTS_SECRET is not set}"
api="${API_URL:-http://localhost:8080}"
ts=$(date +%s)
sig=$(printf '%s.' "$ts" | openssl dgst -sha256 -hmac "$EVENTS_SECRET" -hex | sed 's/^.* //')
curl -fsS "$api/internal/v1/feed?after=${1:-0}&limit=${2:-500}" -H "X-Timestamp: $ts" -H "X-Signature: sha256=$sig"
echo
