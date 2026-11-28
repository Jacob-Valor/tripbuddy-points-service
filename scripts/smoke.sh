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

# Pull feed: the entry shows once it is older than the 15 s horizon (docs/events.md §8). The sleep is
# ledger.FeedHorizon + 1 s and the report month below uses the Lao offset (+7 h): internal/smoke_test.go
# fails when either Go value changes without this script.
sleep 16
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
key="$root/docker/.test-keys/2026-11-1.pem"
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
# Step-up (ID13): an approval with a sign-in older than STEP_UP_MAX_AGE (5 min) is refused.
stale_b=$(JWT_KEY="$key" AUD=points-dashboard BP=bp.read,bp.approve AUTH_AGE=600 "$root/scripts/mint-jwt.sh" smoke-staff-b)
stale=$(curl -s -X POST "$ADMIN_URL/api/v1/admin/adjustments/$adj_id/approve" \
  -H "Authorization: Bearer $stale_b" -H 'Content-Type: application/json' --data '{}' | jq -r '.error.code')
[ "$stale" = STEP_UP_REQUIRED ] || { echo "approval with an old sign-in answered $stale, want STEP_UP_REQUIRED" >&2; exit 1; }
curl -fsS -X POST "$ADMIN_URL/api/v1/admin/adjustments/$adj_id/approve" -H "Authorization: Bearer $staff_b" \
  -H 'Content-Type: application/json' --data '{}' | jq -e '.data.status == "approved"' >/dev/null
staff_wallet=$(curl -fsS "$ADMIN_URL/api/v1/admin/wallets/$staff_user" -H "Authorization: Bearer $staff_b")
echo "$staff_wallet"
jq -e '.data.balance == 2000 and (.data.entries | length) == 1 and .data.entries[0].type == "admin"' <<<"$staff_wallet" >/dev/null

# Monthly report: the job (no REPORT_MONTH) stores the previous Lao month, or returns it unchanged
# when already stored; exit 0 means the movement adds up. Then download it through the staff API
# and check the stored sha256. An unfinished month is refused by the job, so smoke never stores one.
month=$(python3 -c 'import datetime as d; t = d.datetime.now(d.UTC) + d.timedelta(hours=7); print(f"{t.year - (t.month == 1)}-{(t.month - 2) % 12 + 1:02d}")')
docker compose -f "$root/docker/compose.yaml" run --rm --no-deps report
finance=$(JWT_KEY="$key" AUD=points-dashboard BP=bp.report "$root/scripts/mint-jwt.sh" smoke-finance)
headers=$(mktemp); body=$(mktemp); trap 'rm -f "$headers" "$body"' EXIT
curl -fsS -D "$headers" -o "$body" "$ADMIN_URL/api/v1/admin/reports/$month.csv" -H "Authorization: Bearer $finance"
want=$(tr -d '\r' <"$headers" | awk -F': ' 'tolower($1) == "x-content-sha256" {print $2}')
got=$(openssl dgst -sha256 -r "$body" | cut -d' ' -f1)
[ -n "$want" ] && [ "$want" = "$got" ] || { echo "report sha256 $got, header says $want" >&2; exit 1; }
grep -q '^movement,difference,0,0$' "$body" || { echo "report movement does not add up" >&2; exit 1; }
echo "report $month ok ($got)"

docker compose -f "$root/docker/compose.yaml" ps --status running --services | grep -qx monitor \
  || { echo "monitor container is not running" >&2; exit 1; }
echo "monitor running"

docker compose -f "$root/docker/compose.yaml" run --rm --no-deps reconcile
echo "smoke ok"
