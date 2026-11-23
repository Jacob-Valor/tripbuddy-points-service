#!/usr/bin/env bash
# Usage: JWT_SECRET=... scripts/mint-jwt.sh <user_id> [ttl_seconds]
# Prints an HS256 access token shaped like tripbuddy-backend's (sub, type=access, exp). Dev/CI only.
set -euo pipefail

user="${1:?usage: scripts/mint-jwt.sh <user_id> [ttl_seconds]}"
: "${JWT_SECRET:?JWT_SECRET is not set}"

USER_ID="$user" TTL="${2:-300}" python3 - <<'EOF'
import base64, hashlib, hmac, json, os, time
b64 = lambda b: base64.urlsafe_b64encode(b).rstrip(b"=").decode()
head = b64(json.dumps({"alg": "HS256", "typ": "JWT"}).encode())
claims = b64(json.dumps({"sub": os.environ["USER_ID"], "type": "access",
                         "exp": int(time.time()) + int(os.environ["TTL"])}).encode())
sig = hmac.new(os.environ["JWT_SECRET"].encode(), f"{head}.{claims}".encode(), hashlib.sha256).digest()
print(f"{head}.{claims}.{b64(sig)}")
EOF
