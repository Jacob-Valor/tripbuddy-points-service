-- Read-only picture of the ledger for Finance and the owner (intent 0027, ledger study option E step 1):
-- budget → point wallet → spent / expired / taken back, with who paid. Views over point_entries,
-- wallets and fraud_write_offs only; no write path changes. A month is the Lao month of created_at,
-- the same bounds as the monthly report (Spec D.9), so a closed month here equals its report. Points
-- are positive in the direction named by the column. Like 00006 the views run with the owner's
-- rights: points_report and points_admin get SELECT on the views only (db/roles.sql); points_app
-- and the monitor never read them.

-- +goose Up
-- Points handed out (D.9a earned_* lines): every earn and every admin credit, per Lao month,
-- category (the budget) and funded_by (who paid). Take-backs are an end total, not netted here.
CREATE VIEW v_points_given_monthly AS
SELECT date_trunc('month', created_at AT TIME ZONE 'Asia/Vientiane')::date AS lao_month,
       category,
       funded_by,
       sum(amount)::bigint AS points_given,
       count(*)::bigint    AS entries
FROM point_entries
WHERE type = 'earn' OR (type = 'admin' AND amount > 0)
GROUP BY 1, 2, 3;

-- Where points went per Lao month (D.9a debit lines, sign flipped): redeemed (spend), expired,
-- taken back, admin debits; refunded is points that came back to wallets. written_off is the part of
-- a take-back the wallet no longer held (Spec §3.1): never in a balance, so beside the others.
CREATE VIEW v_end_totals_monthly AS
WITH e AS (
    SELECT date_trunc('month', created_at AT TIME ZONE 'Asia/Vientiane')::date              AS lao_month,
           (-coalesce(sum(amount) FILTER (WHERE type = 'spend'), 0))::bigint                AS redeemed,
           coalesce(sum(amount) FILTER (WHERE type = 'refund'), 0)::bigint                  AS refunded,
           (-coalesce(sum(amount) FILTER (WHERE type = 'expiry'), 0))::bigint               AS expired,
           (-coalesce(sum(amount) FILTER (WHERE type = 'take_back'), 0))::bigint            AS taken_back,
           (-coalesce(sum(amount) FILTER (WHERE type = 'admin' AND amount < 0), 0))::bigint AS admin_debits
    FROM point_entries
    WHERE type IN ('spend', 'refund', 'expiry', 'take_back') OR (type = 'admin' AND amount < 0)
    GROUP BY 1
),
w AS (
    SELECT date_trunc('month', created_at AT TIME ZONE 'Asia/Vientiane')::date AS lao_month,
           sum(amount)::bigint                                                AS written_off
    FROM fraud_write_offs
    GROUP BY 1
)
SELECT coalesce(e.lao_month, w.lao_month) AS lao_month,
       coalesce(e.redeemed, 0)     AS redeemed,
       coalesce(e.refunded, 0)     AS refunded,
       coalesce(e.expired, 0)      AS expired,
       coalesce(e.taken_back, 0)   AS taken_back,
       coalesce(e.admin_debits, 0) AS admin_debits,
       coalesce(w.written_off, 0)  AS written_off
FROM e
FULL JOIN w ON w.lao_month = e.lao_month;

-- Sponsor statement per Lao month: points a sponsor paid for (funded_by 'sponsor:<id>') and the
-- take-backs of those entries (by the reversed entry's funder, in the take-back's month). How much
-- of a sponsor's points was spent is not in A's rows (Spec D.9b: no batches), so it is left out.
CREATE VIEW v_sponsor_statement_monthly AS
WITH given AS (
    SELECT lao_month, funded_by, sum(points_given)::bigint AS points_given
    FROM v_points_given_monthly
    WHERE funded_by LIKE 'sponsor:%'
    GROUP BY 1, 2
),
taken AS (
    SELECT date_trunc('month', t.created_at AT TIME ZONE 'Asia/Vientiane')::date AS lao_month,
           o.funded_by,
           (-sum(t.amount))::bigint                                             AS points_taken_back
    FROM point_entries t
    JOIN point_entries o ON o.id = t.reverses_entry_id
    WHERE t.type = 'take_back' AND o.funded_by LIKE 'sponsor:%'
    GROUP BY 1, 2
)
SELECT coalesce(g.lao_month, k.lao_month)                                     AS lao_month,
       coalesce(g.funded_by, k.funded_by)                                     AS funded_by,
       substr(coalesce(g.funded_by, k.funded_by), length('sponsor:') + 1)::text AS sponsor_id,
       coalesce(g.points_given, 0)                                            AS points_given,
       coalesce(k.points_taken_back, 0)                                       AS points_taken_back
FROM given g
FULL JOIN taken k ON k.lao_month = g.lao_month AND k.funded_by = g.funded_by;

-- The whole picture now, one row per place. kind: 'budget' (place = category, points not paid by a
-- sponsor), 'sponsor' (place = funded_by), 'wallet' (place 'users': sum of the wallet cache),
-- 'end' (redeemed, expired, taken_back, admin_debits), 'returned' (refunded), 'loss' (written_off).
-- budget + sponsor + returned − end = wallet while /reconcile passes; loss sits outside the sum.
CREATE VIEW v_wallet_picture AS
WITH given AS (
    SELECT category, funded_by, sum(points_given)::bigint AS points
    FROM v_points_given_monthly
    GROUP BY 1, 2
),
ends AS (
    SELECT coalesce(sum(redeemed), 0)::bigint     AS redeemed,
           coalesce(sum(refunded), 0)::bigint     AS refunded,
           coalesce(sum(expired), 0)::bigint      AS expired,
           coalesce(sum(taken_back), 0)::bigint   AS taken_back,
           coalesce(sum(admin_debits), 0)::bigint AS admin_debits,
           coalesce(sum(written_off), 0)::bigint  AS written_off
    FROM v_end_totals_monthly
)
SELECT 'budget'::text AS kind, category AS place, sum(points)::bigint AS points
FROM given WHERE funded_by NOT LIKE 'sponsor:%' GROUP BY category
UNION ALL
SELECT 'sponsor', funded_by, sum(points)::bigint
FROM given WHERE funded_by LIKE 'sponsor:%' GROUP BY funded_by
UNION ALL
SELECT 'wallet', 'users', coalesce(sum(balance), 0)::bigint FROM wallets
UNION ALL SELECT 'end', 'redeemed', redeemed FROM ends
UNION ALL SELECT 'end', 'expired', expired FROM ends
UNION ALL SELECT 'end', 'taken_back', taken_back FROM ends
UNION ALL SELECT 'end', 'admin_debits', admin_debits FROM ends
UNION ALL SELECT 'returned', 'refunded', refunded FROM ends
UNION ALL SELECT 'loss', 'written_off', written_off FROM ends;

-- +goose Down
DROP VIEW v_wallet_picture;
DROP VIEW v_sponsor_statement_monthly;
DROP VIEW v_end_totals_monthly;
DROP VIEW v_points_given_monthly;
