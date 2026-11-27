-- name: CreatorBalance :one
-- Available = earned views/clicks past their check window, plus cash-out debits and refunds.
-- Pending = views/clicks still being checked. Activity points are shown, never cashable.
SELECT
    COALESCE(SUM(points) FILTER (WHERE (kind = 'earn' AND source <> 'activity' AND available_at <= sqlc.arg(now)::timestamptz)
                                    OR kind IN ('cash_out', 'refund')), 0)::bigint AS available,
    COALESCE(SUM(points) FILTER (WHERE kind = 'earn' AND source <> 'activity' AND available_at > sqlc.arg(now)::timestamptz), 0)::bigint AS pending,
    COALESCE(SUM(points) FILTER (WHERE kind = 'earn' AND source = 'activity'), 0)::bigint AS activity
FROM creator_point_entries
WHERE user_id = sqlc.arg(user_id);

-- name: CreatorLockUser :exec
-- Serialises one creator's cash-outs; released at commit (the adjust.sql pattern).
SELECT pg_advisory_xact_lock(hashtextextended('creator_points:' || sqlc.arg(user_id)::text, 0));

-- name: CreatorEarnedBySource :many
SELECT source, COALESCE(SUM(points), 0)::bigint AS points, COALESCE(SUM(count), 0)::bigint AS count
FROM creator_point_entries
WHERE user_id = sqlc.arg(user_id) AND kind = 'earn' AND source IN ('views', 'clicks')
  AND created_at >= sqlc.arg(from_at)::timestamptz AND created_at < sqlc.arg(to_at)::timestamptz
GROUP BY source;

-- name: CreatorEarnedByDay :many
SELECT to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD')::text AS day, source,
       COALESCE(SUM(points), 0)::bigint AS points, COALESCE(SUM(count), 0)::bigint AS count
FROM creator_point_entries
WHERE user_id = sqlc.arg(user_id) AND kind = 'earn' AND source IN ('views', 'clicks')
  AND created_at >= sqlc.arg(from_at)::timestamptz AND created_at < sqlc.arg(to_at)::timestamptz
  AND (sqlc.narg(post_id)::text IS NULL OR post_id = sqlc.narg(post_id))
GROUP BY 1, source
ORDER BY 1;

-- name: CreatorPosts :many
SELECT post_id::text AS post_id,
       COALESCE(SUM(count) FILTER (WHERE source = 'views'), 0)::bigint AS views,
       COALESCE(SUM(count) FILTER (WHERE source = 'clicks'), 0)::bigint AS clicks,
       SUM(points)::bigint AS points,
       COUNT(*) OVER ()::bigint AS total
FROM creator_point_entries
WHERE user_id = sqlc.arg(user_id) AND kind = 'earn' AND source IN ('views', 'clicks') AND post_id IS NOT NULL
  AND created_at >= sqlc.arg(from_at)::timestamptz AND created_at < sqlc.arg(to_at)::timestamptz
GROUP BY post_id
ORDER BY
    CASE sqlc.arg(sort)::text WHEN 'views' THEN SUM(count) FILTER (WHERE source = 'views')
                              WHEN 'clicks' THEN SUM(count) FILTER (WHERE source = 'clicks')
                              ELSE SUM(points) END DESC NULLS LAST,
    SUM(points) DESC, post_id
LIMIT sqlc.arg(row_limit);

-- name: CreatorPostTotals :one
-- One post, all time. posted_at is when the post.created event was decided, else the first entry.
SELECT
    COALESCE(SUM(e.points) FILTER (WHERE e.source = 'views'), 0)::bigint AS view_points,
    COALESCE(SUM(e.count) FILTER (WHERE e.source = 'views'), 0)::bigint AS view_count,
    COALESCE(SUM(e.points) FILTER (WHERE e.source = 'clicks'), 0)::bigint AS click_points,
    COALESCE(SUM(e.count) FILTER (WHERE e.source = 'clicks'), 0)::bigint AS click_count,
    COALESCE(SUM(e.points) FILTER (WHERE e.available_at > sqlc.arg(now)::timestamptz), 0)::bigint AS pending,
    COALESCE((SELECT d.created_at FROM post_decisions d WHERE d.user_id = sqlc.arg(user_id) AND d.post_id = sqlc.arg(post_id)),
             MIN(e.created_at))::timestamptz AS posted_at,
    COUNT(*)::bigint AS entries
FROM creator_point_entries e
WHERE e.user_id = sqlc.arg(user_id) AND e.post_id = sqlc.arg(post_id) AND e.kind = 'earn' AND e.source IN ('views', 'clicks');

-- name: CreatorPayoutAccount :one
SELECT id, bank_name, account_name, last4 FROM creator_payout_accounts
WHERE user_id = $1 AND verified;

-- name: CreatorCashOutByKey :one
SELECT o.id, o.points, o.lak, o.status, o.requested_at, o.check_within_days, o.remaining_points,
       a.id AS account_id, a.bank_name, a.account_name, a.last4
FROM creator_cash_outs o JOIN creator_payout_accounts a ON a.id = o.account_id
WHERE o.user_id = $1 AND o.idempotency_key = $2;

-- name: CreatorCashOut :one
SELECT o.id, o.points, o.lak, o.status, o.requested_at, o.check_within_days, o.remaining_points,
       a.id AS account_id, a.bank_name, a.account_name, a.last4
FROM creator_cash_outs o JOIN creator_payout_accounts a ON a.id = o.account_id
WHERE o.user_id = $1 AND o.id = $2;

-- name: CreatorCashOuts :many
SELECT o.id, o.points, o.lak, o.status, o.requested_at, o.check_within_days, o.remaining_points,
       a.id AS account_id, a.bank_name, a.account_name, a.last4
FROM creator_cash_outs o JOIN creator_payout_accounts a ON a.id = o.account_id
WHERE o.user_id = $1
ORDER BY o.requested_at DESC, o.id DESC;

-- name: CreatorInsertDebit :one
INSERT INTO creator_point_entries (user_id, points, kind, source, rule_key, available_at, created_at)
VALUES (sqlc.arg(user_id), -sqlc.arg(points)::integer, 'cash_out', 'cash_out', sqlc.arg(rule_key), sqlc.arg(at)::timestamptz, sqlc.arg(at)::timestamptz)
RETURNING id;

-- name: CreatorInsertCashOut :exec
INSERT INTO creator_cash_outs (id, user_id, points, lak, account_id, idempotency_key, requested_at, check_within_days, remaining_points, entry_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);
