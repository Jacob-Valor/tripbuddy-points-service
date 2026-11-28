#!/usr/bin/env bash
# Usage: scripts/test-keys.sh [kid]
# Makes a throwaway Ed25519 key in docker/.test-keys/<kid>.pem (git-ignored) and writes
# docker/.test-keys/jwks.json with every key there. Dev/CI only: the backend owns the real keys.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
dir="$root/docker/.test-keys"
kid="${1:-dev-1}"
mkdir -p "$dir"
[ -f "$dir/$kid.pem" ] || { (umask 077; openssl genpkey -algorithm ed25519 -out "$dir/$kid.pem"); }

keys=()
for pem in "$dir"/*.pem; do
  x=$(openssl pkey -in "$pem" -pubout -outform DER | tail -c 32 | openssl base64 -A | tr '+/' '-_' | tr -d '=')
  keys+=("$(printf '{"kty":"OKP","crv":"Ed25519","kid":"%s","x":"%s"}' "$(basename "$pem" .pem)" "$x")")
done
(IFS=,; printf '{"keys":[%s]}\n' "${keys[*]}") > "$dir/jwks.json"
echo "$dir/$kid.pem"
