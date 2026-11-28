-- Read-only reporting surface owned by the ledger (intent 0003). The monitor selects only from these
-- views and its own monitor_* tables, so a ledger schema change only has to keep the views stable.
-- Views run with the owner's rights: points_app needs SELECT on the view only.

-- +goose Up
CREATE VIEW v_earn_entries AS
SELECT user_id, category, amount, action_day, created_at
FROM point_entries
WHERE type = 'earn';

CREATE VIEW v_inbound_events AS
SELECT received_at
FROM inbound_events;

-- Wallets whose cache disagrees with the ledger (Spec B.2): balance = sum of entries, and
-- last_activity_at = latest created_at of activity entries (earn, spend, refund, admin credit).
CREATE VIEW v_wallet_ledger_mismatch AS
WITH ledger AS (
    SELECT user_id,
           sum(amount)::int AS balance,
           max(created_at) FILTER (WHERE type IN ('earn', 'spend', 'refund') OR (type = 'admin' AND amount > 0)) AS last_activity_at
    FROM point_entries
    GROUP BY user_id
)
SELECT COALESCE(w.user_id, l.user_id)::text AS user_id,
       COALESCE(w.balance, 0)::int          AS wallet_balance,
       COALESCE(l.balance, 0)::int          AS ledger_balance,
       w.last_activity_at                   AS wallet_last_activity_at,
       l.last_activity_at::timestamptz      AS ledger_last_activity_at
FROM wallets w
FULL OUTER JOIN ledger l ON l.user_id = w.user_id
WHERE COALESCE(w.balance, 0) <> COALESCE(l.balance, 0)
   OR w.last_activity_at IS DISTINCT FROM l.last_activity_at;

-- +goose Down
DROP VIEW v_wallet_ledger_mismatch;
DROP VIEW v_inbound_events;
DROP VIEW v_earn_entries;
