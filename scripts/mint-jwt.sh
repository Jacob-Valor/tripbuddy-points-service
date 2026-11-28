#!/usr/bin/env bash
# Usage: JWT_SECRET=... scripts/mint-jwt.sh <user_id> [ttl_seconds]           (HS256, today's backend)
#        JWT_KEY=docker/.test-keys/dev-1.pem scripts/mint-jwt.sh <sub> [ttl]   (EdDSA, kid = file name)
# Prints an access token shaped like tripbuddy-backend's (sub, type=access, exp). EdDSA tokens also
# carry AUD (comma list, e.g. points-dashboard) and BP (comma list of permissions) when set. Dev/CI only.
set -euo pipefail

user="${1:?usage: scripts/mint-jwt.sh <user_id> [ttl_seconds]}"
ttl="${2:-300}"
b64() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }
list() { [ -n "$1" ] && printf '"%s"' "${1//,/\",\"}"; }

if [ -n "${JWT_KEY:-}" ]; then
  kid=$(basename "$JWT_KEY" .pem)
  head=$(printf '{"alg":"EdDSA","typ":"JWT","kid":"%s"}' "$kid" | b64)
  extra=""
  [ -n "${AUD:-}" ] && extra="$extra,\"aud\":[$(list "$AUD")]"
  [ -n "${BP:-}" ] && extra="$extra,\"bp\":[$(list "$BP")]"
  claims=$(printf '{"sub":"%s","type":"access","exp":%d%s}' "$user" "$(($(date +%s) + ttl))" "$extra" | b64)
  tmp=$(mktemp); trap 'rm -f "$tmp"' EXIT
  printf '%s.%s' "$head" "$claims" > "$tmp"
  sig=$(openssl pkeyutl -sign -inkey "$JWT_KEY" -rawin -in "$tmp" | b64)
  echo "$head.$claims.$sig"
  exit 0
fi

: "${JWT_SECRET:?JWT_SECRET (HS256) or JWT_KEY (EdDSA) must be set}"
head=$(printf '{"alg":"HS256","typ":"JWT"}' | b64)
claims=$(printf '{"sub":"%s","type":"access","exp":%d}' "$user" "$(($(date +%s) + ttl))" | b64)
sig=$(printf '%s.%s' "$head" "$claims" | openssl dgst -sha256 -hmac "$JWT_SECRET" -binary | b64)
echo "$head.$claims.$sig"
