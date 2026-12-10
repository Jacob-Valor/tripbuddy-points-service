-- Creator payout (intent 0043): batches, lines and holds of migration 00066. Lock order: creators
-- rows (internal/creator/pgrepo.LockCreator, user_id COLLATE "C" order, as the month close), then
-- batch rows (id order), then lines.

-- name: MonthClosed :one
SELECT EXISTS (SELECT FROM creator_month_closes WHERE period_month = @month)::boolean;

-- name: LiveMonthly :one
SELECT EXISTS (
    SELECT FROM creator_payout_batches
    WHERE kind = 'monthly' AND period_month = @month AND status IN ('pending', 'approved', 'closed')
)::boolean;

-- name: OpenDisputes :one
SELECT count(*)::int FROM creator_disputes WHERE period_month = @month AND status = 'open';

-- name: MonthlyCandidates :many
SELECT user_id FROM creator_earnings GROUP BY user_id ORDER BY user_id COLLATE "C";

-- name: ExtraCandidates :many
-- A creator with a paid line for the month (a late correction) or whose latest line of an approved
-- or closed batch for the month failed.
WITH month_lines AS (
    SELECT l.user_id, l.status, b.requested_at
    FROM creator_payout_lines l JOIN creator_payout_batches b ON b.id = l.batch_id
    WHERE b.period_month = @month AND b.status IN ('approved', 'closed')
), latest AS (
    SELECT DISTINCT ON (user_id) user_id, status FROM month_lines ORDER BY user_id, requested_at DESC
)
SELECT user_id FROM (
    SELECT user_id FROM month_lines WHERE status = 'paid'
    UNION
    SELECT user_id FROM latest WHERE status = 'failed'
) c
ORDER BY user_id COLLATE "C";

-- name: PayoutFacts :many
-- Owed(M) leaves out post_day rows on or after M+1 and rows whose period_month is after M. A row's
-- month for the carry-over is its earn_day, else its period_month, else its Lao creation date;
-- migration and to_points rows never start the carry-over clock (proposal 5, product owner).
WITH ids AS (
    SELECT unnest(@user_ids::text[]) AS user_id
), last_payout AS (
    SELECT user_id, max(id) AS id, max(created_at) AS at
    FROM creator_earnings WHERE kind = 'payout' AND user_id = ANY(@user_ids::text[])
    GROUP BY user_id
), owed AS (
    SELECT e.user_id,
           sum(e.amount_lak)::bigint AS owed_lak,
           coalesce(sum(e.amount_lak) FILTER (WHERE e.kind = 'migration'), 0)::bigint AS migration_lak,
           (min(date_trunc('month', coalesce(e.earn_day, e.period_month, (e.created_at AT TIME ZONE 'Asia/Vientiane')::date)))
               FILTER (WHERE e.id > coalesce(lp.id, 0) AND e.kind NOT IN ('migration', 'to_points')))::date AS oldest_unpaid
    FROM creator_earnings e
    LEFT JOIN last_payout lp ON lp.user_id = e.user_id
    WHERE e.user_id = ANY(@user_ids::text[])
      AND NOT (e.kind = 'post_day' AND e.earn_day >= @next_month::date)
      AND NOT (e.period_month IS NOT NULL AND e.period_month > @month::date)
    GROUP BY e.user_id
)
SELECT i.user_id::text AS user_id,
       (c.user_id IS NOT NULL)::boolean AS creator,
       coalesce(c.payout_ready, false)::boolean AS payout_ready,
       c.payout_ready_first_at,
       (coalesce(s.banned, false)
           OR EXISTS (SELECT FROM creator_payout_holds h WHERE h.user_id = i.user_id AND h.outcome IS NULL))::boolean AS held,
       (SELECT l.batch_id FROM creator_payout_lines l WHERE l.user_id = i.user_id AND l.status = 'open') AS open_line_batch,
       coalesce(o.owed_lak, 0)::bigint AS owed_lak,
       coalesce(o.migration_lak, 0)::bigint AS migration_lak,
       EXISTS (SELECT FROM creator_earnings t WHERE t.user_id = i.user_id AND t.kind = 'to_points')::boolean AS to_points,
       o.oldest_unpaid,
       coalesce(d.pending AND d.requested_at + make_interval(secs => @deletion_grace_seconds::bigint) <= @now::timestamptz, false)::boolean AS deletion_final,
       (SELECT h.id FROM creator_payout_holds h
        WHERE h.user_id = i.user_id AND h.outcome = 'released' AND h.released_at > coalesce(lp.at, '-infinity'::timestamptz)
        ORDER BY h.released_at DESC LIMIT 1) AS released_hold_id
FROM ids i
LEFT JOIN creators c ON c.user_id = i.user_id
LEFT JOIN user_status s ON s.user_id = i.user_id
LEFT JOIN owed o ON o.user_id = i.user_id
LEFT JOIN last_payout lp ON lp.user_id = i.user_id
LEFT JOIN account_deletions d ON d.user_id = i.user_id
ORDER BY i.user_id;

-- name: InsertBatch :one
INSERT INTO creator_payout_batches (kind, period_month, status, line_count, total_lak, requested_by, requested_at)
VALUES (@kind, @period_month, 'pending', @line_count, @total_lak, @requested_by, @requested_at)
RETURNING *;

-- name: InsertLine :one
INSERT INTO creator_payout_lines (
    batch_id, user_id, gross_lak, withholding_lak, net_lak, bank, account_last4, paid_anyway, deletion, late,
    released_hold_id, status
) VALUES (
    @batch_id, @user_id, @gross_lak, @withholding_lak, @net_lak, @bank, @account_last4, @paid_anyway, @deletion, @late,
    @released_hold_id, 'open'
)
RETURNING *;

-- name: GetBatch :one
SELECT * FROM creator_payout_batches WHERE id = @id;

-- name: LockBatch :one
SELECT * FROM creator_payout_batches WHERE id = @id FOR UPDATE;

-- name: LockBatches :exec
SELECT id FROM creator_payout_batches WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR UPDATE;

-- name: ListBatches :many
SELECT * FROM creator_payout_batches
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(month)::date IS NULL OR period_month = sqlc.narg(month))
ORDER BY requested_at DESC, id
LIMIT @row_limit;

-- name: DecideBatch :one
UPDATE creator_payout_batches
SET status = @status, decided_by = @decided_by, decided_at = @decided_at, decision_reason = @decision_reason,
    approved_total_lak = @approved_total_lak
WHERE id = @id
RETURNING *;

-- name: ExpireStaleBatches :many
WITH due AS (
    SELECT p.id FROM creator_payout_batches p WHERE p.status = 'pending' AND p.requested_at <= @cutoff ORDER BY p.id FOR UPDATE
)
UPDATE creator_payout_batches b
SET status = 'expired', decided_by = 'system', decided_at = b.requested_at + make_interval(secs => @ttl_seconds::bigint),
    decision_reason = @reason
FROM due WHERE b.id = due.id
RETURNING b.*;

-- name: CloseDoneBatches :exec
UPDATE creator_payout_batches b SET status = 'closed', closed_at = @now
WHERE b.id = ANY(@ids::uuid[]) AND b.status = 'approved'
  AND NOT EXISTS (SELECT FROM creator_payout_lines l WHERE l.batch_id = b.id AND l.status = 'open');

-- name: BatchLines :many
SELECT * FROM creator_payout_lines WHERE batch_id = @batch_id ORDER BY user_id;

-- name: HeldUsers :many
SELECT u::text FROM unnest(@users::text[]) AS u
WHERE EXISTS (SELECT FROM user_status s WHERE s.user_id = u AND s.banned)
   OR EXISTS (SELECT FROM creator_payout_holds h WHERE h.user_id = u AND h.outcome IS NULL)
ORDER BY u;

-- name: CancelLines :many
UPDATE creator_payout_lines SET status = 'cancelled', cancel_cause = @cause
WHERE batch_id = @batch_id AND status = 'open' AND (@all_lines::boolean OR user_id = ANY(@users::text[]))
RETURNING *;

-- name: GetLine :one
SELECT * FROM creator_payout_lines WHERE batch_id = @batch_id AND user_id = @user_id;

-- name: OpenLine :one
SELECT * FROM creator_payout_lines WHERE user_id = @user_id AND status = 'open';

-- name: BatchExports :many
SELECT * FROM creator_payout_exports WHERE batch_id = @batch_id ORDER BY exported_at, id;

-- name: InsertExport :one
INSERT INTO creator_payout_exports (batch_id, format, row_count, file_gross_lak, file_net_lak, file_sha256, matched, exported_by, exported_at)
VALUES (@batch_id, @format, @row_count, @file_gross_lak, @file_net_lak, @file_sha256, @matched, @exported_by, @exported_at)
RETURNING *;

-- name: SetExportID :exec
UPDATE creator_payout_lines SET export_id = @export_id
WHERE batch_id = @batch_id AND status = 'open' AND export_id IS NULL AND user_id = ANY(@users::text[]);

-- name: InsertPayout :one
-- The payout row of one line (00014): −gross, the batch as payout_batch_id and approval_id.
INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, payout_batch_id, bank_reference, approval_id, created_by, created_at)
VALUES (@user_id, 'payout', @amount_lak, 'payout:' || @batch_id::text || ':' || @user_id, @batch_id::text, @bank_reference, @batch_id::text,
        @created_by, @created_at)
RETURNING id;

-- name: RecordLine :one
UPDATE creator_payout_lines
SET status = @status, cancel_cause = @cancel_cause, payout_entry_id = @payout_entry_id, bank_reference = @bank_reference,
    failed_reason = @failed_reason, confirm_reason = @confirm_reason, recorded_by = @recorded_by, recorded_at = @recorded_at
WHERE batch_id = @batch_id AND user_id = @user_id
RETURNING *;
