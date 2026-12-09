-- Budget and sponsor slices, earn draws and campaigns (intent 0030, ledger option C step 3, PR b).
-- Every budget and sponsor account is held in 16 slices so earns of different users rarely wait on
-- one row; account_balances becomes the sum of its slices. While ledger.funder_shadow is on, a
-- TripBuddy earn draws one slice of its category budget, or records that none could pay it.

-- +goose Up
CREATE TABLE account_slices (
    account_id text        NOT NULL REFERENCES point_accounts (id),
    slice      smallint    NOT NULL CHECK (slice BETWEEN 0 AND 15),
    balance    bigint      NOT NULL CHECK (balance >= 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, slice)
);

-- The balances of PR a, spread like an approved credit (ledger.Spread: the remainder on the lowest
-- slices).
INSERT INTO account_slices (account_id, slice, balance)
SELECT a.id, s, COALESCE(b.balance, 0) / 16 + CASE WHEN s < COALESCE(b.balance, 0) % 16 THEN 1 ELSE 0 END
FROM point_accounts a
LEFT JOIN account_balances b ON b.account_id = a.id
CROSS JOIN generate_series(0, 15) AS s
WHERE a.kind IN ('budget', 'sponsor');

DROP TABLE account_balances;
CREATE VIEW account_balances AS
SELECT account_id, sum(balance)::bigint AS balance FROM account_slices GROUP BY account_id;

-- One row per TripBuddy earn the shadow drew a budget for: the slice that paid it, or none (slice
-- null: no slice held the amount, a hard stop C would have refused; A paid it anyway).
CREATE TABLE budget_draws (
    entry_id   bigint      PRIMARY KEY REFERENCES point_entries (id),
    account_id text        NOT NULL REFERENCES point_accounts (id) CHECK (account_id ~ '^budget:'),
    slice      smallint    NULL CHECK (slice BETWEEN 0 AND 15),
    amount     integer     NOT NULL CHECK (amount > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX budget_draws_gaps_idx ON budget_draws (created_at) WHERE slice IS NULL;

-- +goose StatementBegin
CREATE FUNCTION budget_draws_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'budget_draws is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER budget_draws_no_update_delete
    BEFORE UPDATE OR DELETE ON budget_draws
    FOR EACH ROW EXECUTE FUNCTION budget_draws_append_only();

CREATE TRIGGER budget_draws_no_truncate
    BEFORE TRUNCATE ON budget_draws
    FOR EACH STATEMENT EXECUTE FUNCTION budget_draws_append_only();

-- Accounts whose slices do not hold what the approved issue log put in minus what earns drew out
-- (cmd/reconcile, design M5). A negative slice is refused by the CHECK above.
CREATE VIEW v_account_mismatch AS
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

-- A sponsor's campaign (design §5). Ending it asks for the refund of what the sponsor account still
-- holds (campaign_refunds: issue_log refunds of at most 10,000,000 points each, approved by a second
-- person). One active campaign per sponsor account, so those refunds are exactly its unused points.
CREATE TABLE campaigns (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    sponsor_account    text        NOT NULL REFERENCES point_accounts (id) CHECK (sponsor_account ~ '^sponsor:'),
    activity           text        NOT NULL CHECK (activity ~ '^[a-z][a-z0-9_]{0,63}$'),
    quota_per_user_day integer     NOT NULL CHECK (quota_per_user_day > 0),
    starts_at          timestamptz NOT NULL,
    ends_at            timestamptz NOT NULL,
    status             text        NOT NULL CHECK (status IN ('active', 'ended')),
    created_by         text        NOT NULL CHECK (created_by <> ''),
    created_at         timestamptz NOT NULL,
    ended_by           text        NULL,
    ended_at           timestamptz NULL,
    end_reason         text        NULL CHECK (char_length(btrim(end_reason)) >= 5),
    CONSTRAINT campaigns_dates CHECK (ends_at > starts_at),
    CONSTRAINT campaigns_ended CHECK ((status = 'ended') = (ended_by IS NOT NULL AND ended_at IS NOT NULL AND end_reason IS NOT NULL))
);

CREATE UNIQUE INDEX campaigns_one_active ON campaigns (sponsor_account) WHERE status = 'active';

-- The refund requests an ended campaign made (several when its unused points exceed one request's
-- cap). Written in the same transaction as the end; no role updates or deletes them.
CREATE TABLE campaign_refunds (
    issue_id    uuid PRIMARY KEY REFERENCES issue_log (id),
    campaign_id uuid NOT NULL REFERENCES campaigns (id)
);

CREATE INDEX campaign_refunds_campaign_idx ON campaign_refunds (campaign_id);

-- +goose Down
DROP TABLE campaign_refunds;
DROP TABLE campaigns;
DROP VIEW v_account_mismatch;
DROP TABLE budget_draws;
DROP FUNCTION budget_draws_append_only();
DROP VIEW account_balances;
CREATE TABLE account_balances (
    account_id text        PRIMARY KEY REFERENCES point_accounts (id),
    balance    bigint      NOT NULL CHECK (balance >= 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO account_balances (account_id, balance)
SELECT account_id, sum(balance) FROM account_slices GROUP BY account_id HAVING sum(balance) > 0;
DROP TABLE account_slices;
