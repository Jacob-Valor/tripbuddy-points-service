#!/usr/bin/env bash
# Smoke test against the running compose stack (`make up`): healthz, one signed post.created,
# the wallet with a real JWT, the pull feed, the earn.rule.post kill switch (off → paused, on → awarded),
# the staff API (EdDSA staff tokens: request 2,000 points, self-approval refused, second person
# approves, wallet shows it), the monitor container, then the read-only ledger reconcile
# (/reconcile, exit 1 on mismatch). Used locally (`make smoke`) and in CI.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
# docker/.env is per-developer and git-ignored, so shellcheck can't follow it.
# shellcheck source=/dev/null
if [ -f "$root/docker/.env" ]; then set -a; . "$root/docker/.env"; set +a; fi
: "${JWT_SECRET:?JWT_SECRET missing (docker/.env or env)}"
: "${EVENTS_SECRET:?EVENTS_SECRET missing (docker/.env or env)}"
: "${ADMIN_SECRET:?ADMIN_SECRET missing (docker/.env or env)}"
export JWT_SECRET EVENTS_SECRET ADMIN_SECRET
export API_URL="http://localhost:${API_PORT:-8080}"

for _ in $(seq 30); do
  [ "$(curl -s -o /dev/null -w '%{http_code}' "$API_URL/healthz")" = 200 ] && break
  sleep 1
done
curl -fsS "$API_URL/healthz"; echo

# Fresh ids each run, so a re-run on the same volume still earns.
run=$(python3 -c 'import uuid; print(uuid.uuid4().hex[:12])')
user="u_smoke_$run"

event=$("$root/scripts/send-event.sh" "p_smoke_$run" "$user")
echo "$event"
jq -e '.success and .data.outcome == "awarded" and .data.amount == 10' <<<"$event" >/dev/null

token=$("$root/scripts/mint-jwt.sh" "$user")
wallet=$(curl -fsS "$API_URL/api/v1/buddy-points/wallet" -H "Authorization: Bearer $token")
echo "$wallet"
jq -e '.success and .data.balance == 10 and .data.locked == 10 and .data.spendable == 0' <<<"$wallet" >/dev/null

# Pull feed: the entry shows once it is older than the 2 s horizon (docs/events.md §8).
sleep 3
after=0
while page=$("$root/scripts/feed.sh" "$after" 500) && jq -e '.data.items | length > 0' <<<"$page" >/dev/null; do
  jq -e --arg u "$user" 'any(.data.items[]; .user_id == $u and .type == "points.earned")' <<<"$page" >/dev/null && { echo "feed has the entry"; break; }
  after=$(jq '.data.next_after' <<<"$page")
done
jq -e --arg u "$user" 'any(.data.items[]; .user_id == $u)' <<<"$page" >/dev/null || { echo "feed is missing the entry" >&2; exit 1; }

# Kill switch: off → the next post is paused (recorded, 0 points); back on → it earns again.
"$root/scripts/kill-switch.sh" set earn.rule.post off "smoke test" smoke
trap '"$root/scripts/kill-switch.sh" set earn.rule.post on "smoke cleanup" smoke >/dev/null 2>&1 || true' EXIT
event=$("$root/scripts/send-event.sh" "p_smoke_${run}_off" "$user")
echo "$event"
jq -e '.success and .data.outcome == "paused" and .data.amount == 0' <<<"$event" >/dev/null
"$root/scripts/kill-switch.sh" set earn.rule.post on "smoke test done" smoke
trap - EXIT
event=$("$root/scripts/send-event.sh" "p_smoke_${run}_on" "$user")
echo "$event"
jq -e '.success and .data.outcome == "awarded"' <<<"$event" >/dev/null

# Staff API: tokens signed with the dev key the compose JWKS serves (make up → scripts/test-keys.sh).
ADMIN_URL="http://localhost:${ADMIN_PORT:-8081}"
for _ in $(seq 30); do
  [ "$(curl -s -o /dev/null -w '%{http_code}' "$ADMIN_URL/healthz")" = 200 ] && break
  sleep 1
done
key="$root/docker/.test-keys/dev-1.pem"
staff_a=$(JWT_KEY="$key" AUD=points-dashboard BP=bp.read,bp.adjust,bp.approve "$root/scripts/mint-jwt.sh" smoke-staff-a)
staff_b=$(JWT_KEY="$key" AUD=points-dashboard BP=bp.read,bp.approve "$root/scripts/mint-jwt.sh" smoke-staff-b)
staff_user="u_smoke_staff_$run"
adj=$(curl -fsS -X POST "$ADMIN_URL/api/v1/admin/adjustments" -H "Authorization: Bearer $staff_a" \
  -H 'Content-Type: application/json' --data "{\"user_id\":\"$staff_user\",\"amount\":2000,\"reason\":\"smoke prize\"}")
echo "$adj"
adj_id=$(jq -er '.data.id' <<<"$adj")
jq -e '.data.status == "pending"' <<<"$adj" >/dev/null
self=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$ADMIN_URL/api/v1/admin/adjustments/$adj_id/approve" \
  -H "Authorization: Bearer $staff_a" -H 'Content-Type: application/json' --data '{}')
[ "$self" = 403 ] || { echo "self-approval answered $self, want 403" >&2; exit 1; }
curl -fsS -X POST "$ADMIN_URL/api/v1/admin/adjustments/$adj_id/approve" -H "Authorization: Bearer $staff_b" \
  -H 'Content-Type: application/json' --data '{}' | jq -e '.data.status == "approved"' >/dev/null
staff_wallet=$(curl -fsS "$ADMIN_URL/api/v1/admin/wallets/$staff_user" -H "Authorization: Bearer $staff_b")
echo "$staff_wallet"
jq -e '.data.balance == 2000 and (.data.entries | length) == 1 and .data.entries[0].type == "admin"' <<<"$staff_wallet" >/dev/null

docker compose -f "$root/docker/compose.yaml" ps --status running --services | grep -qx monitor \
  || { echo "monitor container is not running" >&2; exit 1; }
echo "monitor running"

docker compose -f "$root/docker/compose.yaml" run --rm --no-deps reconcile
echo "smoke ok"
