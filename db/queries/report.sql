-- Spec Appendix D.9 on this service's ledger (point_entries). t0/t1 are the Lao month's bounds as
-- instants (the caller passes them; Vientiane is UTC+7 with no DST).

-- name: ReportMovement :one
-- D.9a: movement lines add up to closing; difference <> 0 means an unknown type or category.
WITH e AS (
    SELECT id, user_id, type, category, amount, spendable_after, source_type, source_id,
           created_at >= sqlc.arg(t0)::timestamptz AS in_month
    FROM point_entries
    WHERE created_at < sqlc.arg(t1)::timestamptz
),
taken AS (
    SELECT reverses_entry_id AS id, -sum(amount) AS taken
    FROM point_entries
    WHERE type = 'take_back' AND reverses_entry_id IS NOT NULL AND created_at < sqlc.arg(t1)::timestamptz
    GROUP BY reverses_entry_id
),
-- The write-off of an entry's take-back (source = its take-back rule_key, Spec B.1) is gone from the
-- locked points too, as in WalletWithLocked (intent 0032).
written AS (
    SELECT user_id, source, sum(amount) AS amount
    FROM fraud_write_offs
    WHERE created_at < sqlc.arg(t1)::timestamptz
    GROUP BY user_id, source
),
locked_user AS (
    SELECT x.user_id, sum(greatest(x.amount - coalesce(k.taken, 0) - coalesce(w.amount, 0), 0)) AS locked
    FROM e x
    LEFT JOIN taken k ON k.id = x.id
    LEFT JOIN written w ON w.user_id = x.user_id
        AND w.source = x.source_type || ':' || x.source_id || ':take_back:' || x.user_id || ':1'
    WHERE x.type IN ('earn', 'refund') AND x.spendable_after > sqlc.arg(t1)::timestamptz
    GROUP BY x.user_id
),
per_user AS (
    SELECT b.user_id, b.balance, least(coalesce(l.locked, 0), b.balance) AS locked
    FROM (SELECT user_id, sum(amount) AS balance FROM e GROUP BY user_id) b
    LEFT JOIN locked_user l ON l.user_id = b.user_id
)
SELECT
    coalesce(sum(amount) FILTER (WHERE NOT in_month), 0)::bigint                                                     AS opening,
    coalesce(sum(amount) FILTER (WHERE in_month AND type = 'earn' AND category = 'daily'), 0)::bigint                AS earned_daily,
    coalesce(sum(amount) FILTER (WHERE in_month AND type = 'earn' AND category = 'create'), 0)::bigint               AS earned_create,
    coalesce(sum(amount) FILTER (WHERE in_month AND type = 'earn' AND category = 'visit'), 0)::bigint                AS earned_visit,
    coalesce(sum(amount) FILTER (WHERE in_month AND type = 'earn' AND category = 'play'), 0)::bigint                 AS earned_play,
    coalesce(sum(amount) FILTER (WHERE in_month AND type IN ('earn', 'admin') AND category = 'admin' AND amount > 0), 0)::bigint AS earned_admin,
    coalesce(sum(amount) FILTER (WHERE in_month AND type = 'refund'), 0)::bigint                                     AS refunded,
    coalesce(sum(amount) FILTER (WHERE in_month AND type = 'spend'), 0)::bigint                                      AS spent,
    coalesce(sum(amount) FILTER (WHERE in_month AND type = 'take_back'), 0)::bigint                                  AS taken_back,
    coalesce(sum(amount) FILTER (WHERE in_month AND type = 'admin' AND amount < 0), 0)::bigint                       AS admin_debits,
    coalesce(sum(amount) FILTER (WHERE in_month AND type = 'expiry'), 0)::bigint                                     AS expired,
    coalesce(sum(amount), 0)::bigint                                                                                 AS closing,
    (SELECT coalesce(sum(locked), 0) FROM per_user)::bigint                                                          AS closing_locked,
    (SELECT coalesce(sum(f.amount), 0) FROM fraud_write_offs f
      WHERE f.created_at >= sqlc.arg(t0)::timestamptz AND f.created_at < sqlc.arg(t1)::timestamptz)::bigint          AS written_off
FROM e;

-- name: ReportFunders :many
-- D.9b: net credits per funder, all time to the month end (closing split is an estimate).
WITH taken AS (
    SELECT reverses_entry_id AS id, -sum(amount) AS taken
    FROM point_entries
    WHERE type = 'take_back' AND reverses_entry_id IS NOT NULL AND created_at < sqlc.arg(t1)::timestamptz
    GROUP BY reverses_entry_id
)
SELECT x.funded_by, sum(x.amount - coalesce(k.taken, 0))::bigint AS net_credits
FROM point_entries x LEFT JOIN taken k ON k.id = x.id
WHERE x.type IN ('earn', 'admin') AND x.amount > 0 AND x.created_at < sqlc.arg(t1)::timestamptz
GROUP BY x.funded_by
ORDER BY net_credits DESC, x.funded_by;

-- name: ReportCacheAndExpiry :one
-- D.9c, as of the run: wallet cache vs ledger, and balances whose owners were last active 9-12 months ago.
SELECT
    ((SELECT coalesce(sum(balance), 0) FROM wallets) - (SELECT coalesce(sum(amount), 0) FROM point_entries))::bigint AS cache_difference,
    (SELECT coalesce(sum(balance), 0) FROM wallets
      WHERE last_activity_at <  sqlc.arg(now)::timestamptz - interval '9 months'
        AND last_activity_at >= sqlc.arg(now)::timestamptz - interval '12 months')::bigint AS expiring_within_3_months;

-- name: InsertReportRun :one
INSERT INTO report_runs (month, csv, sha256, rows, closing, difference, alert, created_at, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (month) DO NOTHING
RETURNING month, sha256, rows, closing, difference, alert, created_at, created_by;

-- name: GetReportRun :one
SELECT month, csv, sha256, rows, closing, difference, alert, created_at, created_by FROM report_runs WHERE month = $1;

-- name: ListReportRuns :many
SELECT month, sha256, rows, closing, difference, alert, created_at, created_by FROM report_runs ORDER BY month DESC LIMIT 36;

-- name: SponsorMoves :one
-- A sponsor statement (intent 0033) from entry_moves (00023): funder is 'sponsor:{sid}', which is also
-- the sponsor's account key. Each move has one user side; other is the account on the far side.
-- Held = moves into the users' sponsor:{sid} accounts minus moves out, before start and before end;
-- the lines are the month's moves by far account; others counts moves with any account a
-- statement has no line for (none can be written today).
WITH m AS (
    SELECT amount, created_at >= sqlc.arg(start_at)::timestamptz AS in_month,
           to_account LIKE 'user:%' AS into_user,
           CASE WHEN to_account LIKE 'user:%' THEN from_account ELSE to_account END AS other
    FROM entry_moves
    WHERE funder = sqlc.arg(funder)::text AND created_at < sqlc.arg(end_at)::timestamptz
)
SELECT
    coalesce(sum(CASE WHEN into_user THEN amount ELSE -amount END) FILTER (WHERE NOT in_month), 0)::bigint AS held_at_start,
    coalesce(sum(CASE WHEN into_user THEN amount ELSE -amount END), 0)::bigint                            AS held_at_end,
    coalesce(sum(amount) FILTER (WHERE in_month AND into_user AND other = sqlc.arg(funder)::text), 0)::bigint AS given,
    coalesce(sum(amount) FILTER (WHERE in_month AND into_user
        AND other IN ('end:redeemed', 'end:expired', 'end:taken_back')), 0)::bigint                       AS returned,
    coalesce(sum(amount) FILTER (WHERE in_month AND NOT into_user AND other = 'end:redeemed'), 0)::bigint   AS redeemed,
    coalesce(sum(amount) FILTER (WHERE in_month AND NOT into_user AND other = 'end:expired'), 0)::bigint    AS expired,
    coalesce(sum(amount) FILTER (WHERE in_month AND NOT into_user AND other = 'end:taken_back'), 0)::bigint AS taken_back,
    coalesce(sum(amount) FILTER (WHERE NOT (other IN ('end:redeemed', 'end:expired', 'end:taken_back')
        OR (into_user AND other = sqlc.arg(funder)::text))), 0)::bigint                                   AS others
FROM m;

-- name: FarmingPairs :many
-- Weekly farming report (Spec D.8, intent 0055): per (user, vendor), vouchers redeemed in
-- [from_at, to_at) (received_at, server time), the user's total in the window, and whether the user
-- is on that vendor's active staff list. Only users with at least min_total redemptions and pairs
-- holding at least min_share_percent of the user's total (D.8's WHERE; report.FarmingRows checks it
-- again). vouchers and vendor_staff have no owning module yet (read-only, ARCHITECTURE.md).
WITH per_vendor AS (
    SELECT user_id, vendor_id, count(*) AS redemptions
    FROM vouchers
    WHERE status = 'redeemed'
      AND received_at >= sqlc.arg(from_at)::timestamptz AND received_at < sqlc.arg(to_at)::timestamptz
    GROUP BY user_id, vendor_id
),
per_user AS (
    SELECT user_id, sum(redemptions) AS total FROM per_vendor GROUP BY user_id
)
SELECT pv.user_id,
       pv.vendor_id,
       pv.redemptions::bigint AS redemptions,
       pu.total::bigint       AS user_redemptions,
       EXISTS (SELECT 1 FROM vendor_staff s
               WHERE s.vendor_id = pv.vendor_id AND s.user_id = pv.user_id AND s.active) AS on_staff_list
FROM per_vendor pv
JOIN per_user pu ON pu.user_id = pv.user_id
WHERE pu.total >= sqlc.arg(min_total)::bigint
  AND pv.redemptions * 100 >= pu.total * sqlc.arg(min_share_percent)::bigint
ORDER BY pv.user_id, pv.vendor_id;

-- name: FarmingLinkedAccounts :many
-- Other users who wrote a ledger entry with the same phone_id or device_id (00010) as one of
-- user_ids, and the vendors whose active staff list holds that other user. Empty where the backend
-- sent neither id.
WITH ids AS (
    SELECT DISTINCT user_id, phone_id, device_id
    FROM point_entries
    WHERE user_id = ANY (sqlc.arg(user_ids)::text[]) AND (phone_id IS NOT NULL OR device_id IS NOT NULL)
),
links AS (
    SELECT ids.user_id,
           e.user_id                                       AS linked_user_id,
           coalesce(bool_or(e.phone_id = ids.phone_id), false)   AS same_phone,
           coalesce(bool_or(e.device_id = ids.device_id), false) AS same_device
    FROM ids
    JOIN point_entries e ON e.user_id <> ids.user_id AND (e.phone_id = ids.phone_id OR e.device_id = ids.device_id)
    GROUP BY ids.user_id, e.user_id
)
SELECT l.user_id,
       l.linked_user_id,
       l.same_phone::boolean  AS same_phone,
       l.same_device::boolean AS same_device,
       coalesce((SELECT array_agg(s.vendor_id ORDER BY s.vendor_id) FROM vendor_staff s
                 WHERE s.user_id = l.linked_user_id AND s.active), '{}')::text[] AS staff_vendors
FROM links l
ORDER BY l.user_id, l.linked_user_id;
-- name: ReportVendorPayables :one
-- Vendor payables line (intent 0026): the vendors' LAK accounts for the Lao month (lao_month is the
-- statement month of each line), held = open disputes on lines up to it as of the run, unposted =
-- redeemed vouchers received before the month end with no owed line yet (must be 0). LAK, never points.
SELECT
    COALESCE(sum(amount_lak) FILTER (WHERE lao_month < sqlc.arg(month)::date), 0)::bigint                     AS opening,
    COALESCE(sum(amount_lak) FILTER (WHERE lao_month = sqlc.arg(month)::date AND kind = 'owed'), 0)::bigint     AS owed,
    COALESCE(sum(amount_lak) FILTER (WHERE lao_month = sqlc.arg(month)::date AND kind = 'paid'), 0)::bigint     AS paid,
    COALESCE(sum(amount_lak) FILTER (WHERE lao_month = sqlc.arg(month)::date AND kind = 'refunded'), 0)::bigint AS refunded,
    COALESCE(sum(amount_lak) FILTER (WHERE lao_month <= sqlc.arg(month)::date), 0)::bigint                     AS closing,
    (SELECT COALESCE(sum(d.held_lak), 0) FROM vendor_disputes d
     WHERE d.status = 'open' AND d.month <= sqlc.arg(month)::date)::bigint                                      AS held,
    (SELECT COALESCE(sum(v.tripbuddy_share_lak), 0) FROM vouchers v
     WHERE v.status = 'redeemed' AND v.received_at < sqlc.arg(t1)::timestamptz
       AND NOT EXISTS (SELECT 1 FROM vendor_payable_entries x WHERE x.voucher_id = v.id))::bigint            AS unposted
FROM vendor_payable_entries;
