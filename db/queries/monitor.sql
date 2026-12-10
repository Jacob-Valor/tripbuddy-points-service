-- The monitor reads the ledger only through v_* views (migration 00006, v_admin_entries in 00018,
-- v_review_queue in 00053, written_at since 00063, v_voucher_issues and v_voucher_redemptions in
-- 00060, v_payout_batch_mismatch in 00066), plus its own monitor_* tables (checked by
-- internal/monitor/pgrepo TestQueriesUseViewsOnly).

-- name: MonitorEarnBetween :one
-- Earn points created in [from_at, to_at).
SELECT COALESCE(sum(amount), 0)::bigint AS earned
FROM v_earn_entries
WHERE created_at >= sqlc.arg(from_at)::timestamptz AND created_at < sqlc.arg(to_at)::timestamptz;

-- name: MonitorCappedUserDays :many
-- (user, Lao day) pairs whose counting earn reached the daily cap on or after since_day. An entry is
-- created at most a few minutes before its action day starts, so created_since (a bit before
-- since_day starts) only narrows the scan to the time index.
SELECT user_id, action_day
FROM v_earn_entries
WHERE category = ANY (sqlc.arg(categories)::text[])
  AND action_day >= sqlc.arg(since_day)::date
  AND created_at >= sqlc.arg(created_since)::timestamptz
GROUP BY user_id, action_day
HAVING sum(amount) >= sqlc.arg(daily_cap)::int
ORDER BY user_id, action_day;

-- name: MonitorLastEventSince :one
-- Latest event received at or after since; NULL when none.
SELECT max(received_at)::timestamptz AS last_received_at
FROM v_inbound_events
WHERE received_at >= sqlc.arg(since)::timestamptz;

-- name: MonitorMismatchedWallets :one
SELECT count(*)::int AS mismatched FROM v_wallet_ledger_mismatch;

-- name: MonitorAdminEntriesSince :many
-- Admin-initiated entries created at or after since, with the requester of the adjustment that
-- applied them (empty when none) and why no second person approved them (empty when one did).
SELECT entry_id,
       amount,
       created_at,
       COALESCE(requested_by, '')::text     AS requested_by,
       COALESCE(approval_problem, '')::text AS approval_problem
FROM v_admin_entries
WHERE created_at >= sqlc.arg(since)::timestamptz
ORDER BY entry_id;

-- name: MonitorReviewQueue :one
-- The oldest pending review queue item (NULL when the queue is empty) and how many wait (intent 0050);
-- the oldest flagged item and how many were queued before escalate_before (review_escalated); the
-- oldest-written spot-check item and how many were written before spot_check_late_before
-- (review_spotcheck_late).
SELECT min(queued_at)::timestamptz AS oldest_queued_at, count(*)::int AS pending,
       min(queued_at) FILTER (WHERE kind = 'flagged')::timestamptz AS oldest_flagged_at,
       (count(*) FILTER (WHERE kind = 'flagged' AND queued_at < sqlc.arg(escalate_before)::timestamptz))::int AS escalated,
       min(written_at) FILTER (WHERE kind = 'spot_check')::timestamptz AS oldest_spot_check_written_at,
       (count(*) FILTER (WHERE kind = 'spot_check' AND written_at < sqlc.arg(spot_check_late_before)::timestamptz))::int AS spot_check_late
FROM v_review_queue;
-- name: MonitorVendorRedemptions :many
-- Redemptions per vendor received in [from_at, to_at) (vendor_spike, vendor_day_high).
SELECT vendor_id, count(*)::bigint AS redemptions
FROM v_voucher_redemptions
WHERE received_at >= sqlc.arg(from_at)::timestamptz AND received_at < sqlc.arg(to_at)::timestamptz
GROUP BY vendor_id
ORDER BY vendor_id;

-- name: MonitorVendorRedemptionsFor :many
-- The same, only for the given vendors: the history the current window is compared with.
SELECT vendor_id, count(*)::bigint AS redemptions
FROM v_voucher_redemptions
WHERE vendor_id = ANY (sqlc.arg(vendor_ids)::text[])
  AND received_at >= sqlc.arg(from_at)::timestamptz AND received_at < sqlc.arg(to_at)::timestamptz
GROUP BY vendor_id
ORDER BY vendor_id;

-- name: MonitorVoucherUserDays :many
-- (user, Lao day of issue) pairs with more than more_than vouchers issued since since (a Lao
-- midnight), any status (voucher_user_day_high).
SELECT user_id,
       (issued_at AT TIME ZONE 'Asia/Vientiane')::date AS issue_day,
       count(*)::bigint                                AS issued
FROM v_voucher_issues
WHERE issued_at >= sqlc.arg(since)::timestamptz
GROUP BY user_id, issue_day
HAVING count(*) > sqlc.arg(more_than)::bigint
ORDER BY user_id, issue_day;

-- name: InsertMonitorAlert :one
-- No row when an alert with this fingerprint is already open.
INSERT INTO monitor_alerts (fingerprint, rule, severity, summary, opened_at, last_seen_at)
VALUES (sqlc.arg(fingerprint), sqlc.arg(rule), sqlc.arg(severity), sqlc.arg(summary), sqlc.arg(at), sqlc.arg(at))
ON CONFLICT (fingerprint) WHERE resolved_at IS NULL DO NOTHING
RETURNING *;

-- name: TouchMonitorAlert :exec
UPDATE monitor_alerts SET last_seen_at = sqlc.arg(at), summary = sqlc.arg(summary)
WHERE id = sqlc.arg(id) AND resolved_at IS NULL;

-- name: ResolveMonitorAlert :exec
UPDATE monitor_alerts SET resolved_at = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND resolved_at IS NULL;

-- name: ResolveStaleMonitorAlert :one
-- Resolves an open alert only if it was last seen before seen_before, so a report that touched it
-- after the monitor read it keeps it open. No row when it was not resolved.
UPDATE monitor_alerts SET resolved_at = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND resolved_at IS NULL AND last_seen_at < sqlc.arg(seen_before)
RETURNING id;

-- name: FireExternalMonitorAlert :one
-- An alert another service reports (POST /internal/v1/alerts): opens one, or moves last_seen_at and
-- the summary of the open one with this fingerprint; opened is false then.
INSERT INTO monitor_alerts (fingerprint, rule, severity, summary, opened_at, last_seen_at)
VALUES (sqlc.arg(fingerprint), sqlc.arg(rule), sqlc.arg(severity), sqlc.arg(summary), sqlc.arg(at), sqlc.arg(at))
ON CONFLICT (fingerprint) WHERE resolved_at IS NULL
DO UPDATE SET last_seen_at = GREATEST(monitor_alerts.last_seen_at, EXCLUDED.last_seen_at), summary = EXCLUDED.summary
RETURNING id, (xmax = 0)::boolean AS opened;

-- name: ResolveExternalMonitorAlert :one
-- Closes the open alert with this rule and fingerprint; last_seen_at moves too, which tells a
-- report's "resolved" from a stale one. No row when none is open.
UPDATE monitor_alerts SET resolved_at = sqlc.arg(at), last_seen_at = GREATEST(last_seen_at, sqlc.arg(at))
WHERE fingerprint = sqlc.arg(fingerprint) AND rule = sqlc.arg(rule) AND resolved_at IS NULL
RETURNING id;

-- name: ActiveMonitorAlerts :many
-- Alerts with work left: open, or resolved after being announced with the "resolved" message unsent.
SELECT * FROM monitor_alerts
WHERE resolved_at IS NULL OR (notified_at IS NOT NULL AND resolve_notified_at IS NULL)
ORDER BY id;

-- name: GetMonitorAlert :one
SELECT * FROM monitor_alerts WHERE id = $1;

-- name: MarkMonitorAlertNotified :exec
UPDATE monitor_alerts
SET notified_at = sqlc.arg(at), chat_id = sqlc.narg(chat_id), message_id = sqlc.narg(message_id)
WHERE id = sqlc.arg(id);

-- name: MarkMonitorAlertResolveNotified :exec
UPDATE monitor_alerts SET resolve_notified_at = sqlc.arg(at) WHERE id = sqlc.arg(id);

-- name: MarkMonitorAlertEscalated :exec
UPDATE monitor_alerts SET escalated_at = sqlc.arg(at) WHERE id = sqlc.arg(id);

-- name: AckMonitorAlert :one
-- No row when the alert does not exist or was already acknowledged.
UPDATE monitor_alerts SET acked_at = sqlc.arg(at), acked_by = sqlc.arg(acked_by)
WHERE id = sqlc.arg(id) AND acked_at IS NULL
RETURNING *;

-- name: GetMonitorState :one
SELECT value FROM monitor_state WHERE key = $1;

-- name: SetMonitorState :exec
INSERT INTO monitor_state (key, value, updated_at) VALUES ($1, $2, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at;

-- name: TryMonitorLock :one
-- Single-instance lock for cmd/monitor, held by the session until released or disconnected.
SELECT pg_try_advisory_lock(sqlc.arg(key)::bigint) AS locked;

-- name: MonitorLockHeld :one
SELECT EXISTS (
    SELECT 1 FROM pg_catalog.pg_locks
    WHERE locktype = 'advisory' AND pid = pg_backend_pid() AND granted AND objsubid = 1
      AND ((classid::bigint << 32) | objid::bigint) = sqlc.arg(key)::bigint
) AS held;

-- name: ReleaseMonitorLock :one
SELECT pg_advisory_unlock(sqlc.arg(key)::bigint) AS released;

-- name: MonitorPayoutMismatches :many
-- Creator payout batches whose file, lines or payout rows disagree with the approved total (intent 0043).
SELECT batch_id::text AS batch_id, problem::text AS problem, COALESCE(approved_total_lak, 0)::bigint AS approved_total_lak,
       COALESCE(lines_total_lak, 0)::bigint AS lines_total_lak, COALESCE(recorded_total_lak, 0)::bigint AS recorded_total_lak
FROM v_payout_batch_mismatch
ORDER BY batch_id, problem;
