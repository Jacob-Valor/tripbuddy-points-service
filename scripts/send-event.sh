#!/usr/bin/env bash
# Usage: EVENTS_SECRET=... scripts/send-event.sh <post_id> <user_id> [event_id]
# Signs and sends one post.created (docs/events.md) and prints the response body.
# Env: API_URL (default http://localhost:8080), CAPTION_LENGTH (48), PHONE_VERIFIED (true).
set -euo pipefail

post="${1:?usage: scripts/send-event.sh <post_id> <user_id> [event_id]}"
user="${2:?usage: scripts/send-event.sh <post_id> <user_id> [event_id]}"
event_id="${3:-evt_$(python3 -c 'import uuid; print(uuid.uuid4().hex)')}"
: "${EVENTS_SECRET:?EVENTS_SECRET is not set}"
api="${API_URL:-http://localhost:8080}"

body=$(printf '{"event_id":"%s","type":"post.created","occurred_at":"%s","data":{"post_id":"%s","user_id":"%s","place_tagged":true,"new_media_count":1,"caption_length":%s,"phone_verified":%s}}' \
  "$event_id" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$post" "$user" "${CAPTION_LENGTH:-48}" "${PHONE_VERIFIED:-true}")
ts=$(date +%s)
sig=$(printf '%s.%s' "$ts" "$body" | openssl dgst -sha256 -hmac "$EVENTS_SECRET" -hex | sed 's/^.* //')

curl -fsS "$api/internal/v1/events" \
  -H 'Content-Type: application/json' -H "X-Event-Id: $event_id" \
  -H "X-Timestamp: $ts" -H "X-Signature: sha256=$sig" --data-binary "$body"
echo
