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
