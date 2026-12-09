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

-- name: ExpireAdjustments :many
-- A request still pending ttl after requested_at expires at that instant (decided_at), whenever this
-- runs; a row locked by a decision in flight is re-checked after it commits, so it is never both.
UPDATE adjustment_requests
SET status = 'expired', decided_by = 'system', decided_at = requested_at + sqlc.arg(ttl)::interval,
    decision_reason = sqlc.arg(reason)::text
WHERE status = 'pending' AND requested_at <= sqlc.arg(cutoff)::timestamptz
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
WHERE status IN ('pending', 'approved')
  AND (user_id = sqlc.arg(user_id) OR requested_by = sqlc.arg(requester))
  AND requested_at >= LEAST(sqlc.arg(user_since)::timestamptz, sqlc.arg(requester_since)::timestamptz);

-- Manual refusal refunds (intent 0056, migration 00061): same lifecycle as adjustments.

-- name: InsertVoucherRefusal :one
-- Nothing is inserted (no row) when the voucher already has a pending or approved request.
INSERT INTO voucher_refusal_requests (voucher_id, user_id, vendor_id, cost_points, reason, requested_by, requested_at, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending')
ON CONFLICT (voucher_id) WHERE status IN ('pending', 'approved') DO NOTHING
RETURNING *;

-- name: LockVoucherRefusal :one
SELECT * FROM voucher_refusal_requests WHERE id = $1 FOR UPDATE;

-- name: GetVoucherRefusal :one
SELECT * FROM voucher_refusal_requests WHERE id = $1;

-- name: DecideVoucherRefusal :one
UPDATE voucher_refusal_requests
SET status = $2, decided_by = $3, decided_at = $4, decision_reason = $5, refund_entry_id = $6
WHERE id = $1 AND status = 'pending'
RETURNING *;

-- name: ExpireVoucherRefusals :many
-- As ExpireAdjustments: a request still pending ttl after requested_at expires at that instant.
UPDATE voucher_refusal_requests
SET status = 'expired', decided_by = 'system', decided_at = requested_at + sqlc.arg(ttl)::interval,
    decision_reason = sqlc.arg(reason)::text
WHERE status = 'pending' AND requested_at <= sqlc.arg(cutoff)::timestamptz
RETURNING *;

-- name: ListVoucherRefusals :many
SELECT * FROM voucher_refusal_requests
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(voucher_id)::bigint IS NULL OR voucher_id = sqlc.narg(voucher_id))
  AND (sqlc.narg(user_id)::text IS NULL OR user_id = sqlc.narg(user_id))
ORDER BY requested_at DESC, id
LIMIT sqlc.arg(row_limit)::int;
