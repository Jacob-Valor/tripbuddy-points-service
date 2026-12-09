-- End-account slices (intent 0036, ledger option C step 3). Each end account (end:redeemed,
-- end:expired, end:taken_back, end:converted) is held in 16 account_slices rows, so spends, expiries
-- and take-backs of different users rarely wait on one row. While ledger.funder_shadow is on, every
-- entry whose moves reach an end account changes the user's home slice in the entry's transaction;
-- a move out the slices cannot give is a gap, never a slice below 0.

-- +goose Up
-- Seed: what entry_moves already put in each end account (in minus out), spread like an approved
-- credit (ledger.Spread, as 00025). Deployed with the switch off, so no move lands meanwhile.
WITH moved AS (
    SELECT to_account AS account_id, amount::bigint AS delta FROM entry_moves WHERE to_account LIKE 'end:%'
    UNION ALL
    SELECT from_account, -amount::bigint FROM entry_moves WHERE from_account LIKE 'end:%'
), held AS (
    SELECT a.id AS account_id, GREATEST(COALESCE(sum(m.delta), 0), 0) AS held
    FROM point_accounts a LEFT JOIN moved m ON m.account_id = a.id
    WHERE a.kind = 'end'
    GROUP BY a.id
)
INSERT INTO account_slices (account_id, slice, balance)
SELECT account_id, s, held / 16 + CASE WHEN s < held % 16 THEN 1 ELSE 0 END
FROM held CROSS JOIN generate_series(0, 15) AS s;

-- A move out of an end account its slices could not give (points that finished before the shadow
-- kept the slices): A's entry is written as it is, this records the missing points. One per entry.
CREATE TABLE end_slice_gaps (
    entry_id   bigint      PRIMARY KEY REFERENCES point_entries (id),
    account_id text        NOT NULL REFERENCES point_accounts (id) CHECK (account_id ~ '^end:'),
    missing    integer     NOT NULL CHECK (missing > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX end_slice_gaps_created_idx ON end_slice_gaps (created_at);

-- +goose StatementBegin
CREATE FUNCTION end_slice_gaps_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'end_slice_gaps is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER end_slice_gaps_no_update_delete
    BEFORE UPDATE OR DELETE ON end_slice_gaps
    FOR EACH ROW EXECUTE FUNCTION end_slice_gaps_append_only();

CREATE TRIGGER end_slice_gaps_no_truncate
    BEFORE TRUNCATE ON end_slice_gaps
    FOR EACH STATEMENT EXECUTE FUNCTION end_slice_gaps_append_only();

-- An end account the moves already took more out of than they put in (a refund of a spend made
-- before the shadow) is seeded at 0; its shortfall becomes gaps of its earliest moves out, so the
-- check below holds from the first run.
INSERT INTO end_slice_gaps (entry_id, account_id, missing, created_at)
WITH change AS (
    SELECT entry_id, account_id, sum(delta) AS delta, min(created_at) AS created_at
    FROM (
        SELECT entry_id, to_account AS account_id, amount::bigint AS delta, created_at FROM entry_moves WHERE to_account LIKE 'end:%'
        UNION ALL
        SELECT entry_id, from_account, -amount::bigint, created_at FROM entry_moves WHERE from_account LIKE 'end:%'
    ) m
    GROUP BY entry_id, account_id
), short AS (
    SELECT account_id, -sum(delta) AS short FROM change GROUP BY account_id HAVING sum(delta) < 0
), outs AS (
    SELECT c.entry_id, c.account_id, c.created_at, -c.delta AS out, s.short,
           sum(-c.delta) OVER (PARTITION BY c.account_id ORDER BY c.entry_id) + c.delta AS before
    FROM change c JOIN short s ON s.account_id = c.account_id
    WHERE c.delta < 0
)
SELECT entry_id, account_id, LEAST(out, short - before), created_at FROM outs WHERE before < short;

-- The account check of 00025 (slices = issue log − earn draws) keeps covering budgets and sponsor
-- accounts: end accounts are not filled by the issue log.
CREATE OR REPLACE VIEW v_account_mismatch AS
WITH moves AS (
    SELECT account_id, amount::bigint AS delta FROM issue_log WHERE status = 'approved'
    UNION ALL
    SELECT from_account, -amount::bigint FROM issue_log WHERE status = 'approved' AND from_account IS NOT NULL
    UNION ALL
    SELECT account_id, -amount::bigint FROM budget_draws WHERE slice IS NOT NULL
),
expected AS (SELECT account_id, sum(delta)::bigint AS expected FROM moves GROUP BY account_id),
held AS (SELECT account_id, sum(balance)::bigint AS held FROM account_slices WHERE account_id NOT LIKE 'end:%' GROUP BY account_id)
SELECT COALESCE(h.account_id, e.account_id)::text AS account_id,
       COALESCE(e.expected, 0)::bigint            AS expected,
       COALESCE(h.held, 0)::bigint                AS held
FROM held h
FULL JOIN expected e ON e.account_id = h.account_id
WHERE COALESCE(e.expected, 0) <> COALESCE(h.held, 0);

-- End accounts whose slices do not hold their moves (in minus out) plus their gaps (cmd/reconcile,
-- intent 0036 req. 9). A negative slice is refused by the CHECK of 00025.
CREATE VIEW v_end_account_mismatch AS
WITH moved AS (
    SELECT to_account AS account_id, amount::bigint AS delta FROM entry_moves WHERE to_account LIKE 'end:%'
    UNION ALL
    SELECT from_account, -amount::bigint FROM entry_moves WHERE from_account LIKE 'end:%'
),
net AS (SELECT account_id, sum(delta)::bigint AS moves_net FROM moved GROUP BY account_id),
held AS (SELECT account_id, sum(balance)::bigint AS slices FROM account_slices WHERE account_id LIKE 'end:%' GROUP BY account_id),
gapped AS (SELECT account_id, sum(missing)::bigint AS gaps FROM end_slice_gaps GROUP BY account_id)
SELECT a.id::text                      AS account_id,
       COALESCE(h.slices, 0)::bigint    AS slices,
       COALESCE(n.moves_net, 0)::bigint AS moves_net,
       COALESCE(g.gaps, 0)::bigint      AS gaps
FROM point_accounts a
LEFT JOIN held h ON h.account_id = a.id
LEFT JOIN net n ON n.account_id = a.id
LEFT JOIN gapped g ON g.account_id = a.id
WHERE a.kind = 'end'
  AND COALESCE(h.slices, 0) <> COALESCE(n.moves_net, 0) + COALESCE(g.gaps, 0);

-- +goose Down
DROP VIEW v_end_account_mismatch;
CREATE OR REPLACE VIEW v_account_mismatch AS
WITH moves AS (
    SELECT account_id, amount::bigint AS delta FROM issue_log WHERE status = 'approved'
    UNION ALL
    SELECT from_account, -amount::bigint FROM issue_log WHERE status = 'approved' AND from_account IS NOT NULL
    UNION ALL
    SELECT account_id, -amount::bigint FROM budget_draws WHERE slice IS NOT NULL
),
expected AS (SELECT account_id, sum(delta)::bigint AS expected FROM moves GROUP BY account_id),
held AS (SELECT account_id, sum(balance)::bigint AS held FROM account_slices GROUP BY account_id)
SELECT COALESCE(h.account_id, e.account_id)::text AS account_id,
       COALESCE(e.expected, 0)::bigint            AS expected,
       COALESCE(h.held, 0)::bigint                AS held
FROM held h
FULL JOIN expected e ON e.account_id = h.account_id
WHERE COALESCE(e.expected, 0) <> COALESCE(h.held, 0);
DROP TABLE end_slice_gaps;
DROP FUNCTION end_slice_gaps_append_only();
DELETE FROM account_slices WHERE account_id LIKE 'end:%';
