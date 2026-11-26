#!/usr/bin/env bash
# Usage: EVENTS_SECRET=... scripts/feed.sh [after] [limit]
# Reads one page of the pull feed (docs/events.md §8), signed with EVENTS_SECRET (scripts/sign.sh;
# the query is signed too), and prints the response body.
set -euo pipefail

: "${EVENTS_SECRET:?EVENTS_SECRET is not set}"
SIGN_SECRET="$EVENTS_SECRET" exec "$(dirname "$0")/sign.sh" GET "/internal/v1/feed?after=${1:-0}&limit=${2:-500}"
