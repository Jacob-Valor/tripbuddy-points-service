-- name: InsertAdjustment :one
INSERT INTO adjustment_requests (user_id, amount, reason, requested_by, requested_at, needs_approval, status, target, creator_kind, hold_id, corrects_entry_id)
VALUES (@user_id, @amount, @reason, @requested_by, @requested_at, @needs_approval, 'pending', @target, sqlc.narg(creator_kind), sqlc.narg(hold_id), sqlc.narg(corrects_entry_id))
RETURNING *;

-- name: LockAdjustment :one
SELECT * FROM adjustment_requests WHERE id = $1 FOR UPDATE;

-- name: GetAdjustment :one
-- dispute_id: the dispute this request corrects, when it is that dispute's current request.
SELECT sqlc.embed(a), d.id AS dispute_id
FROM adjustment_requests a
LEFT JOIN creator_disputes d ON d.adjustment_request_id = a.id
WHERE a.id = $1;

-- name: DecideAdjustment :one
UPDATE adjustment_requests
SET status = $2, decided_by = $3, decided_at = $4, decision_reason = $5, entry_id = $6, creator_entry_id = sqlc.narg(creator_entry_id)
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
SELECT sqlc.embed(a), d.id AS dispute_id
FROM adjustment_requests a
LEFT JOIN creator_disputes d ON d.adjustment_request_id = a.id
WHERE (sqlc.narg(status)::text IS NULL OR a.status = sqlc.narg(status))
  AND (sqlc.narg(user_id)::text IS NULL OR a.user_id = sqlc.narg(user_id))
  AND (sqlc.narg(target)::text IS NULL OR a.target = sqlc.narg(target))
ORDER BY a.requested_at DESC, a.id
LIMIT sqlc.arg(row_limit)::int;

-- name: LockAdjustKey :exec
-- Serialises threshold checks: one lock per user and one per requester, user first (no lock cycles).
-- Also serialises the requests of one dispute or one hold (keys adjust:dispute:<id>, adjust:hold:<id>).
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(key)::text, 0));

-- name: AdjustTotals :one
-- Points only: creator cash (LAK) never counts towards the points threshold.
SELECT COALESCE(sum(abs(amount::bigint)) FILTER (WHERE user_id = sqlc.arg(user_id) AND requested_at >= sqlc.arg(user_since)::timestamptz), 0)::bigint AS user_total,
       COALESCE(sum(abs(amount::bigint)) FILTER (WHERE requested_by = sqlc.arg(requester) AND requested_at >= sqlc.arg(requester_since)::timestamptz), 0)::bigint AS requester_total
FROM adjustment_requests
WHERE status IN ('pending', 'approved')
  AND target = 'wallet'
  AND (user_id = sqlc.arg(user_id) OR requested_by = sqlc.arg(requester))
  AND requested_at >= LEAST(sqlc.arg(user_since)::timestamptz, sqlc.arg(requester_since)::timestamptz);

-- name: GetHold :one
SELECT id, period_month, user_id, amount_lak FROM creator_budget_holds WHERE id = $1;

-- name: HoldRequestStatus :one
-- The hold's live request, if any: approved decides it, pending waits.
SELECT status FROM adjustment_requests WHERE hold_id = $1 AND status IN ('pending', 'approved') LIMIT 1;

-- name: NeedsCorrection :one
-- The reconcile view still lists this creator cash row of this user: no approved request wrote it
-- and none corrected it (00065).
SELECT EXISTS (SELECT 1 FROM v_creator_cash_unapproved WHERE entry_id = @entry_id AND user_id = @user_id) AS listed;

-- Creator disputes (intent 0045).

-- name: InsertDispute :one
INSERT INTO creator_disputes (user_id, period_month, channel, received_at, summary, claimed_lak, opened_by, opened_at, status)
VALUES (@user_id, @period_month, @channel, @received_at, @summary, sqlc.narg(claimed_lak), @opened_by, @opened_at, 'open')
RETURNING *;

-- name: LockDispute :one
SELECT * FROM creator_disputes WHERE id = $1 FOR UPDATE;

-- name: LockDisputeByRequest :one
SELECT * FROM creator_disputes WHERE adjustment_request_id = $1 FOR UPDATE;

-- name: AnswerDispute :one
UPDATE creator_disputes SET answered_by = @answered_by, answered_at = @answered_at
WHERE id = @id AND status = 'open'
RETURNING *;

-- name: LinkDispute :exec
UPDATE creator_disputes SET adjustment_request_id = @adjustment_request_id WHERE id = @id AND status = 'open';

-- name: CloseDispute :one
UPDATE creator_disputes
SET status = @status, resolved_by = @resolved_by, resolved_at = @resolved_at, decision_reason = @decision_reason, pay_by = sqlc.narg(pay_by)
WHERE id = @id AND status = 'open'
RETURNING *;

-- name: GetDispute :one
SELECT sqlc.embed(d), r.status AS request_status
FROM creator_disputes d
LEFT JOIN adjustment_requests r ON r.id = d.adjustment_request_id
WHERE d.id = $1;

-- name: ListDisputes :many
SELECT sqlc.embed(d), r.status AS request_status
FROM creator_disputes d
LEFT JOIN adjustment_requests r ON r.id = d.adjustment_request_id
WHERE (sqlc.narg(status)::text IS NULL OR d.status = sqlc.narg(status))
  AND (sqlc.narg(period_month)::date IS NULL OR d.period_month = sqlc.narg(period_month))
  AND (sqlc.narg(user_id)::text IS NULL OR d.user_id = sqlc.narg(user_id))
ORDER BY d.received_at DESC, d.id
LIMIT sqlc.arg(row_limit)::int;

-- name: CreatorStatement :one
-- One creator's statement for month M (req. 15): the estimate (post_day rows with earn_day in M),
-- the month_close row, the Founding Creator top-up, the approved corrections linked to M's
-- disputes, and the amount owed now (every row).
SELECT
    COALESCE((SELECT sum(amount_lak) FROM creator_earnings WHERE user_id = sqlc.arg(user_id)::text AND kind = 'post_day'
        AND earn_day >= sqlc.arg(first_day)::date AND earn_day < sqlc.arg(next_first_day)::date), 0)::bigint AS estimate_lak,
    EXISTS (SELECT 1 FROM creator_earnings WHERE user_id = sqlc.arg(user_id)::text AND kind = 'month_close' AND period_month = sqlc.arg(first_day)::date) AS closed,
    COALESCE((SELECT sum(amount_lak) FROM creator_earnings WHERE user_id = sqlc.arg(user_id)::text AND kind = 'month_close' AND period_month = sqlc.arg(first_day)::date), 0)::bigint AS month_close_lak,
    COALESCE((SELECT sum(amount_lak) FROM creator_earnings WHERE user_id = sqlc.arg(user_id)::text AND kind = 'guarantee_topup' AND period_month = sqlc.arg(first_day)::date), 0)::bigint AS guarantee_topup_lak,
    COALESCE((SELECT sum(e.amount_lak) FROM creator_earnings e
        JOIN adjustment_requests r ON r.creator_entry_id = e.id
        JOIN creator_disputes d ON d.adjustment_request_id = r.id
        WHERE d.user_id = sqlc.arg(user_id)::text AND d.period_month = sqlc.arg(first_day)::date), 0)::bigint AS corrections_lak,
    COALESCE((SELECT sum(amount_lak) FROM creator_earnings WHERE user_id = sqlc.arg(user_id)::text), 0)::bigint AS owed_lak;

-- name: SubjectAudit :many
SELECT actor, action, reason, created_at FROM audit_log
WHERE subject_type = @subject_type AND subject_id = @subject_id
ORDER BY created_at, id;

-- Manual refusal refunds (intent 0056, migration 00064): same lifecycle as adjustments.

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
