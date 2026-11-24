-- name: InsertAdjustment :one
INSERT INTO adjustment_requests (user_id, amount, reason, requested_by, requested_at, needs_approval, status)
VALUES ($1, $2, $3, $4, $5, $6, 'pending')
RETURNING *;

-- name: LockAdjustment :one
SELECT * FROM adjustment_requests WHERE id = $1 FOR UPDATE;

-- name: GetAdjustment :one
SELECT * FROM adjustment_requests WHERE id = $1;

-- name: DecideAdjustment :execrows
UPDATE adjustment_requests
SET status = $2, decided_by = $3, decided_at = $4, decision_reason = $5, entry_id = $6
WHERE id = $1 AND status = 'pending';

-- name: ListAdjustments :many
SELECT * FROM adjustment_requests
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(user_id)::text IS NULL OR user_id = sqlc.narg(user_id))
ORDER BY requested_at DESC, id
LIMIT sqlc.arg(row_limit)::int;
