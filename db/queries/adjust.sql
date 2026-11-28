-- name: InsertAdjustment :one
INSERT INTO adjustment_requests (user_id, amount, reason, requested_by, requested_at, needs_approval, status)
VALUES ($1, $2, $3, $4, $5, $6, 'pending')
RETURNING *;

-- name: LockAdjustment :one
SELECT * FROM adjustment_requests WHERE id = $1 FOR UPDATE;

-- name: GetAdjustment :one
SELECT * FROM adjustment_requests WHERE id = $1;

-- name: DecideAdjustment :one
UPDATE adjustment_requests
SET status = $2, decided_by = $3, decided_at = $4, decision_reason = $5, entry_id = $6
WHERE id = $1 AND status = 'pending'
RETURNING *;

-- name: ListAdjustments :many
SELECT * FROM adjustment_requests
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(user_id)::text IS NULL OR user_id = sqlc.narg(user_id))
ORDER BY requested_at DESC, id
LIMIT sqlc.arg(row_limit)::int;

-- name: LockAdjustKey :exec
-- Serialises threshold checks: one lock per user and one per requester, user first (no lock cycles).
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(key)::text, 0));

-- name: AdjustTotals :one
SELECT COALESCE(sum(abs(amount::bigint)) FILTER (WHERE user_id = sqlc.arg(user_id) AND requested_at >= sqlc.arg(user_since)::timestamptz), 0)::bigint AS user_total,
       COALESCE(sum(abs(amount::bigint)) FILTER (WHERE requested_by = sqlc.arg(requester) AND requested_at >= sqlc.arg(requester_since)::timestamptz), 0)::bigint AS requester_total
FROM adjustment_requests
WHERE status <> 'rejected'
  AND (user_id = sqlc.arg(user_id) OR requested_by = sqlc.arg(requester))
  AND requested_at >= LEAST(sqlc.arg(user_since)::timestamptz, sqlc.arg(requester_since)::timestamptz);
