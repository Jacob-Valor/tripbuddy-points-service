#!/usr/bin/env bash
# Usage: scripts/seed-creator-points.sh [user_id]     (default user: dev-creator-1)
# Dev only. Gives one creator a verified payout account (BCEL One, ...1234) and 30 days of creator
# points over 4 posts: views and clicks (the last 7 days still pending, older ones available) and
# some activity points. Prints the user id and a dev JWT for it (needs JWT_SECRET; TTL_SECONDS, default 12 h).
# Writing the account needs the schema owner: MIGRATE_DATABASE_URL, else DATABASE_URL. The database
# name must contain "dev". Safe to run twice (entries are keyed by user and day).
set -euo pipefail

user="${1:-dev-creator-1}"
url="${MIGRATE_DATABASE_URL:-${DATABASE_URL:-}}"
[ -n "$url" ] || { echo "set MIGRATE_DATABASE_URL (schema owner) or DATABASE_URL" >&2; exit 1; }

dbname() { local rest="${1#*://}"; rest="${rest#*/}"; echo "${rest%%[?]*}"; }
for u in "$url" "${DATABASE_URL:-$url}"; do
  case "$(dbname "$u")" in
    *dev*) ;;
    *) echo "refusing: database '$(dbname "$u")' does not contain 'dev'" >&2; exit 1 ;;
  esac
done

psql "$url" -v ON_ERROR_STOP=1 -v "user=$user" -q <<'SQL'
INSERT INTO creator_payout_accounts (user_id, bank_name, account_name, last4, verified)
VALUES (:'user', 'BCEL One', 'Dev Creator', '1234', true)
ON CONFLICT (user_id) DO NOTHING;

-- Views every night on each of 4 posts (about 130 points a night each), clicks every other night.
-- An earn entry is available 7 days after it was written (the fake-view check).
INSERT INTO creator_point_entries (user_id, points, kind, source, post_id, count, rule_key, available_at, created_at)
SELECT :'user', round(v.n / 10.0)::int, 'earn', 'views', 'seed-post-' || k, v.n,
       'seed:' || :'user' || ':views:' || d || ':' || k,
       now() - make_interval(days => d) + interval '7 days', now() - make_interval(days => d)
FROM generate_series(0, 29) d, generate_series(1, 4) k,
     LATERAL (SELECT 800 + 120 * k + ((d * 53 + k * 17) % 900) AS n) v
ON CONFLICT (rule_key) DO NOTHING;

INSERT INTO creator_point_entries (user_id, points, kind, source, post_id, count, rule_key, available_at, created_at)
SELECT :'user', 2 * c.n, 'earn', 'clicks', 'seed-post-' || k, c.n,
       'seed:' || :'user' || ':clicks:' || d || ':' || k,
       now() - make_interval(days => d) + interval '7 days', now() - make_interval(days => d)
FROM generate_series(0, 29) d, generate_series(1, 4) k,
     LATERAL (SELECT ((d * 7 + k * 3) % 9) + 1 AS n) c
WHERE (d + k) % 2 = 0
ON CONFLICT (rule_key) DO NOTHING;

-- Check-ins and games: shown, never cashable.
INSERT INTO creator_point_entries (user_id, points, kind, source, count, rule_key, available_at, created_at)
SELECT :'user', 12, 'earn', 'activity', 0, 'seed:' || :'user' || ':activity:' || d,
       now() - make_interval(days => d), now() - make_interval(days => d)
FROM generate_series(0, 29, 3) d
ON CONFLICT (rule_key) DO NOTHING;
SQL

echo "user id: $user"
if [ -n "${JWT_SECRET:-}" ]; then
  echo "jwt: $("$(dirname "$0")/mint-jwt.sh" "$user" "${TTL_SECONDS:-43200}")"
else
  echo "set JWT_SECRET to print a dev token (scripts/mint-jwt.sh $user)"
fi
