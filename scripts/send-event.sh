#!/usr/bin/env bash
# Usage: EVENTS_SECRET=... scripts/send-event.sh <post_id> <user_id> [event_id]
# Signs (scripts/sign.sh) and sends one post.created (docs/events.md) and prints the response body.
# Env: API_URL (default http://localhost:8080), CAPTION_LENGTH (48), PHONE_VERIFIED (true).
set -euo pipefail

post="${1:?usage: scripts/send-event.sh <post_id> <user_id> [event_id]}"
user="${2:?usage: scripts/send-event.sh <post_id> <user_id> [event_id]}"
event_id="${3:-evt_$(python3 -c 'import uuid; print(uuid.uuid4().hex)')}"
: "${EVENTS_SECRET:?EVENTS_SECRET is not set}"

body=$(printf '{"event_id":"%s","type":"post.created","occurred_at":"%s","data":{"post_id":"%s","user_id":"%s","place_tagged":true,"new_media_count":1,"caption_length":%s,"phone_verified":%s}}' \
  "$event_id" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$post" "$user" "${CAPTION_LENGTH:-48}" "${PHONE_VERIFIED:-true}")

SIGN_SECRET="$EVENTS_SECRET" exec "$(dirname "$0")/sign.sh" POST /internal/v1/events "$body" -H "X-Event-Id: $event_id"
