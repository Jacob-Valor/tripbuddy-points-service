-- Vendor payable (intent 0026): owed lines from redeemed vouchers, payment requests with a second
-- person, disputes, statements and the reconcile check. LAK only; a Lao month is the month of an
-- instant in Asia/Vientiane.

-- name: EnsureVendorAccounts :exec
-- Adds the vendor account of every redeemed voucher whose vendor has none yet (vendor ids outside
-- the grammar get none, so they stay unposted and reconcile reports them).
INSERT INTO point_accounts (id, kind, unit)
SELECT DISTINCT 'vendor:' || v.vendor_id, 'vendor', 'lak'
FROM vouchers v
WHERE v.status = 'redeemed' AND v.vendor_id ~ '^[A-Za-z0-9_-]{1,64}$'
  AND (sqlc.narg(vendor_id)::text IS NULL OR v.vendor_id = sqlc.narg(vendor_id))
  AND (sqlc.narg(voucher_id)::bigint IS NULL OR v.id = sqlc.narg(voucher_id))
  AND NOT EXISTS (SELECT 1 FROM point_accounts a WHERE a.id = 'vendor:' || v.vendor_id)
ON CONFLICT (id) DO NOTHING;

-- name: PostOwed :many
-- One owed line per redeemed voucher not yet posted, its copied share, in the Lao month it was
-- received. ON CONFLICT: a concurrent run posted it first; nothing is counted twice.
INSERT INTO vendor_payable_entries (account_id, kind, amount_lak, lao_month, idempotency_key, voucher_id, created_at)
SELECT a.id, 'owed', v.tripbuddy_share_lak, date_trunc('month', v.received_at AT TIME ZONE 'Asia/Vientiane')::date,
       'owed:' || v.id, v.id, sqlc.arg(now)::timestamptz
FROM vouchers v
JOIN point_accounts a ON a.id = 'vendor:' || v.vendor_id
WHERE v.status = 'redeemed'
  AND (sqlc.narg(vendor_id)::text IS NULL OR v.vendor_id = sqlc.narg(vendor_id))
  AND (sqlc.narg(voucher_id)::bigint IS NULL OR v.id = sqlc.narg(voucher_id))
  AND NOT EXISTS (SELECT 1 FROM vendor_payable_entries e WHERE e.voucher_id = v.id)
ORDER BY v.id
LIMIT sqlc.arg(row_limit)::int
ON CONFLICT DO NOTHING
RETURNING voucher_id;

-- name: LockVendor :one
-- Serialises the writes that change what a vendor may be paid (payment and refund approvals,
-- disputes): a transaction-scoped advisory lock, so the staff role needs no UPDATE on point_accounts.
SELECT EXISTS (SELECT 1 FROM point_accounts WHERE id = sqlc.arg(account_id)::text AND kind = 'vendor')::bool AS found,
       pg_advisory_xact_lock(hashtextextended('vendor_payable:' || sqlc.arg(account_id)::text, 0))::text AS locked;

-- name: VendorExists :one
SELECT (EXISTS (SELECT 1 FROM point_accounts WHERE id = 'vendor:' || sqlc.arg(vendor_id)::text AND kind = 'vendor')
     OR EXISTS (SELECT 1 FROM vouchers WHERE vendor_id = sqlc.arg(vendor_id)::text AND status = 'redeemed'))::bool;

-- name: VendorPayable :one
-- What may be paid against the statements up to month: owed lines up to it, minus everything paid,
-- plus payments that came back, minus the lines open disputes hold.
SELECT
    COALESCE(sum(e.amount_lak) FILTER (WHERE e.kind = 'owed' AND e.lao_month <= sqlc.arg(month)::date), 0)::bigint AS owed_through,
    COALESCE(sum(-e.amount_lak) FILTER (WHERE e.kind = 'paid'), 0)::bigint                                         AS paid,
    COALESCE(sum(e.amount_lak) FILTER (WHERE e.kind = 'refunded'), 0)::bigint                                      AS refunded,
    COALESCE(sum(e.amount_lak), 0)::bigint                                                                         AS balance,
    (SELECT COALESCE(sum(d.held_lak), 0) FROM vendor_disputes d
     WHERE d.account_id = sqlc.arg(account_id)::text AND d.status = 'open' AND d.month <= sqlc.arg(month)::date)::bigint AS held
FROM vendor_payable_entries e
WHERE e.account_id = sqlc.arg(account_id)::text;

-- name: ListVendors :many
SELECT a.id,
       COALESCE(e.balance, 0)::bigint      AS balance,
       COALESCE(e.owed, 0)::bigint         AS owed,
       COALESCE(e.paid, 0)::bigint         AS paid,
       COALESCE(e.refunded, 0)::bigint     AS refunded,
       COALESCE(d.held, 0)::bigint         AS held,
       COALESCE(d.open_disputes, 0)::int   AS open_disputes,
       COALESCE(p.pending, 0)::int         AS pending_payments,
       COALESCE(p.pending_lak, 0)::bigint  AS pending_lak,
       e.last_owed_month::date             AS last_owed_month
FROM point_accounts a
LEFT JOIN LATERAL (
    SELECT sum(amount_lak) AS balance,
           sum(amount_lak) FILTER (WHERE kind = 'owed') AS owed,
           sum(-amount_lak) FILTER (WHERE kind = 'paid') AS paid,
           sum(amount_lak) FILTER (WHERE kind = 'refunded') AS refunded,
           max(lao_month) FILTER (WHERE kind = 'owed') AS last_owed_month
    FROM vendor_payable_entries WHERE account_id = a.id
) e ON true
LEFT JOIN LATERAL (
    SELECT sum(held_lak) AS held, count(*) AS open_disputes FROM vendor_disputes WHERE account_id = a.id AND status = 'open'
) d ON true
LEFT JOIN LATERAL (
    SELECT count(*) AS pending, sum(amount_lak) FILTER (WHERE kind = 'payment') AS pending_lak
    FROM vendor_payment_requests WHERE account_id = a.id AND status = 'pending'
) p ON true
WHERE a.kind = 'vendor'
ORDER BY a.id;

-- name: InsertVendorPayment :one
INSERT INTO vendor_payment_requests (kind, account_id, month, amount_lak, bank_reference, reason, requested_by, created_at, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'pending')
RETURNING *;

-- name: GetVendorPayment :one
SELECT * FROM vendor_payment_requests WHERE id = $1;

-- name: LockVendorPayment :one
SELECT * FROM vendor_payment_requests WHERE id = $1 FOR UPDATE;

-- name: DecideVendorPayment :one
UPDATE vendor_payment_requests
SET status = $2, decided_by = $3, decided_at = $4, decision_reason = $5
WHERE id = $1 AND status = 'pending'
RETURNING *;

-- name: ExpireVendorPayments :many
-- Same rule as the issue log: a request still pending ttl after created_at expires at that instant.
UPDATE vendor_payment_requests
SET status = 'expired', decided_by = 'system', decided_at = created_at + sqlc.arg(ttl)::interval,
    decision_reason = sqlc.arg(reason)::text
WHERE status = 'pending' AND created_at <= sqlc.arg(cutoff)::timestamptz
RETURNING *;

-- name: ListVendorPayments :many
SELECT * FROM vendor_payment_requests
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(account_id)::text IS NULL OR account_id = sqlc.narg(account_id))
  AND (sqlc.narg(month)::date IS NULL OR month = sqlc.narg(month))
ORDER BY created_at DESC, id
LIMIT sqlc.arg(row_limit)::int;

-- name: InsertPaymentEntry :exec
-- The paid (−) or refunded (+) line of an approved request, in the Lao month of its approval.
INSERT INTO vendor_payable_entries (account_id, kind, amount_lak, lao_month, idempotency_key, request_id, created_at)
VALUES (sqlc.arg(account_id)::text, sqlc.arg(kind)::text, sqlc.arg(amount_lak)::bigint, sqlc.arg(lao_month)::date,
        sqlc.arg(kind)::text || ':' || sqlc.arg(request_id)::uuid, sqlc.arg(request_id)::uuid, sqlc.arg(created_at)::timestamptz);

-- name: StatementTotals :one
SELECT
    COALESCE(sum(amount_lak) FILTER (WHERE lao_month < sqlc.arg(month)::date), 0)::bigint                     AS opening,
    COALESCE(sum(amount_lak) FILTER (WHERE lao_month = sqlc.arg(month)::date AND kind = 'owed'), 0)::bigint     AS owed,
    count(*) FILTER (WHERE lao_month = sqlc.arg(month)::date AND kind = 'owed')::int                             AS owed_lines,
    COALESCE(sum(amount_lak) FILTER (WHERE lao_month = sqlc.arg(month)::date AND kind = 'paid'), 0)::bigint     AS paid,
    COALESCE(sum(amount_lak) FILTER (WHERE lao_month = sqlc.arg(month)::date AND kind = 'refunded'), 0)::bigint AS refunded,
    COALESCE(sum(amount_lak) FILTER (WHERE lao_month <= sqlc.arg(month)::date), 0)::bigint                     AS closing
FROM vendor_payable_entries
WHERE account_id = sqlc.arg(account_id)::text;

-- name: StatementLines :many
-- The month's owed lines with their voucher, and the open dispute holding each, if any.
SELECT e.voucher_id::bigint AS voucher_id, v.reward_id, v.received_at, v.bill_amount_lak::bigint AS bill_amount_lak,
       v.face_value_lak, e.amount_lak AS share_lak, v.funded_by,
       (SELECT d.id FROM vendor_disputes d WHERE d.voucher_id = e.voucher_id AND d.status = 'open') AS open_dispute
FROM vendor_payable_entries e
JOIN vouchers v ON v.id = e.voucher_id
WHERE e.account_id = sqlc.arg(account_id)::text AND e.kind = 'owed' AND e.lao_month = sqlc.arg(month)::date
ORDER BY v.received_at, e.voucher_id;

-- name: StatementUnposted :one
-- Redeemed vouchers of the vendor received in the month with no owed line yet (posting lags).
SELECT count(*)::int AS vouchers, COALESCE(sum(v.tripbuddy_share_lak), 0)::bigint AS share_lak
FROM vouchers v
WHERE v.status = 'redeemed' AND v.vendor_id = sqlc.arg(vendor_id)::text
  AND v.received_at >= sqlc.arg(start_at)::timestamptz AND v.received_at < sqlc.arg(end_at)::timestamptz
  AND NOT EXISTS (SELECT 1 FROM vendor_payable_entries e WHERE e.voucher_id = v.id);

-- name: OwedLine :one
SELECT account_id, lao_month, amount_lak FROM vendor_payable_entries WHERE voucher_id = $1 AND kind = 'owed';

-- name: InsertDispute :one
INSERT INTO vendor_disputes (account_id, month, voucher_id, held_lak, reason, opened_by, opened_at, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'open')
RETURNING *;

-- name: LockDispute :one
SELECT * FROM vendor_disputes WHERE id = $1 FOR UPDATE;

-- name: CloseDispute :one
UPDATE vendor_disputes SET status = 'closed', closed_by = $2, closed_at = $3, resolution = $4
WHERE id = $1 AND status = 'open'
RETURNING *;

-- name: ListDisputes :many
SELECT * FROM vendor_disputes
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(account_id)::text IS NULL OR account_id = sqlc.narg(account_id))
  AND (sqlc.narg(month)::date IS NULL OR month = sqlc.narg(month))
ORDER BY opened_at DESC, id
LIMIT sqlc.arg(row_limit)::int;

-- name: VendorPayableCheck :one
-- cmd/reconcile: every owed line matches its redeemed voucher, every redeemed voucher received
-- before posted_by has its line, every approved request has exactly its paid or refunded line, and
-- no vendor balance is below 0.
WITH redeemed AS (
    SELECT v.id, v.tripbuddy_share_lak AS share, v.received_at FROM vouchers v WHERE v.status = 'redeemed'
),
owed AS (SELECT voucher_id, amount_lak FROM vendor_payable_entries WHERE kind = 'owed')
SELECT
    (SELECT COALESCE(sum(amount_lak), 0) FROM owed)::bigint AS owed_total,
    (SELECT COALESCE(sum(share), 0) FROM redeemed)::bigint  AS redeemed_share,
    (SELECT COALESCE(sum(r.share), 0) FROM redeemed r
     WHERE NOT EXISTS (SELECT 1 FROM owed o WHERE o.voucher_id = r.id))::bigint AS unposted_share,
    (SELECT count(*) FROM redeemed r
     WHERE r.received_at < sqlc.arg(posted_by)::timestamptz
       AND NOT EXISTS (SELECT 1 FROM owed o WHERE o.voucher_id = r.id))::int AS stale_unposted,
    (SELECT count(*) FROM vendor_payable_entries e LEFT JOIN vouchers v ON v.id = e.voucher_id
     WHERE e.kind = 'owed' AND (v.status IS DISTINCT FROM 'redeemed' OR e.amount_lak <> v.tripbuddy_share_lak
        OR e.account_id <> 'vendor:' || v.vendor_id
        OR e.lao_month <> date_trunc('month', v.received_at AT TIME ZONE 'Asia/Vientiane')::date))::int AS owed_mismatches,
    (SELECT count(*) FROM vendor_payment_requests q
     FULL JOIN (SELECT * FROM vendor_payable_entries WHERE kind <> 'owed') e ON e.request_id = q.id
     WHERE (q.status = 'approved') IS DISTINCT FROM (e.id IS NOT NULL)
        OR e.account_id <> q.account_id
        OR e.amount_lak <> CASE q.kind WHEN 'payment' THEN -q.amount_lak ELSE q.amount_lak END
        OR e.kind <> CASE q.kind WHEN 'payment' THEN 'paid' ELSE 'refunded' END)::int AS payment_mismatches,
    (SELECT count(*) FROM (SELECT account_id FROM vendor_payable_entries GROUP BY account_id HAVING sum(amount_lak) < 0) n)::int AS negative_vendors;
