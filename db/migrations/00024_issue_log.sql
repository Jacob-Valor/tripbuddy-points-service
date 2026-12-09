-- Issue log, budgets and reserve (intent 0030, ledger option C step 3, PR a). Every point that
-- enters a budget or sponsor account, or moves between budgets, is one issue_log row a second
-- person approved; the approval moves account_balances in the same transaction. Users are never
-- touched here. account_balances is one row per account until PR b splits it into 16 slices.

-- +goose Up
-- The reserve and the seven category budgets (design §2). Sponsor accounts are added when the
-- first purchase is requested.
INSERT INTO point_accounts (id, kind, unit) VALUES
    ('budget:reserve', 'budget', 'points'),
    ('budget:welcome', 'budget', 'points'),
    ('budget:habit', 'budget', 'points'),
    ('budget:content', 'budget', 'points'),
    ('budget:visits', 'budget', 'points'),
    ('budget:social', 'budget', 'points'),
    ('budget:games', 'budget', 'points'),
    ('budget:system', 'budget', 'points');

-- Points an account holds. Only an approved issue_log row changes it (and, in PR b, the earns
-- that draw a budget); a debit that would go below 0 is refused.
CREATE TABLE account_balances (
    account_id text        PRIMARY KEY REFERENCES point_accounts (id),
    balance    bigint      NOT NULL CHECK (balance >= 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- amount: + into account_id (issue, reserve_topup, reclass), − out of it (refund). from_account is
-- the budget a top-up or reclass takes from. lak_paid: LAK the sponsor paid (issue) or gets back
-- (refund); 0 for budgets.
CREATE TABLE issue_log (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    kind            text        NOT NULL CHECK (kind IN ('issue', 'refund', 'reserve_topup', 'reclass')),
    account_id      text        NOT NULL REFERENCES point_accounts (id),
    from_account    text        NULL REFERENCES point_accounts (id),
    amount          integer     NOT NULL CHECK (amount <> 0),
    lak_paid        bigint      NOT NULL CHECK (lak_paid >= 0),
    reason          text        NOT NULL CHECK (char_length(btrim(reason)) >= 5),
    requested_by    text        NOT NULL CHECK (requested_by <> ''),
    created_at      timestamptz NOT NULL,
    status          text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'expired', 'withdrawn')),
    decided_by      text        NULL,
    decided_at      timestamptz NULL,
    decision_reason text        NULL,
    CONSTRAINT issue_log_shape CHECK (CASE kind
        WHEN 'issue' THEN amount > 0 AND from_account IS NULL AND account_id ~ '^(budget|sponsor):'
        WHEN 'refund' THEN amount < 0 AND from_account IS NULL AND account_id ~ '^sponsor:'
        WHEN 'reserve_topup' THEN amount > 0 AND from_account = 'budget:reserve'
            AND account_id ~ '^budget:' AND account_id <> 'budget:reserve'
        WHEN 'reclass' THEN amount > 0 AND from_account ~ '^budget:' AND from_account <> 'budget:reserve'
            AND account_id ~ '^budget:' AND account_id <> from_account
    END),
    -- [12] LAK a sponsor point (issue.LAKPerSponsorPoint); only issue and refund reach a sponsor.
    CONSTRAINT issue_log_lak CHECK (CASE WHEN account_id ~ '^sponsor:' THEN lak_paid = abs(amount::bigint) * 12 ELSE lak_paid = 0 END),
    -- approved_by of the design: the decider of an approved row, never its requester.
    CONSTRAINT issue_log_second_person CHECK (status NOT IN ('approved', 'rejected') OR decided_by <> requested_by),
    CONSTRAINT issue_log_withdrawn_by_requester CHECK (status <> 'withdrawn' OR decided_by = requested_by),
    CONSTRAINT issue_log_expired_by_system CHECK (status <> 'expired' OR decided_by = 'system'),
    CONSTRAINT issue_log_decided CHECK ((status = 'pending') = (decided_by IS NULL AND decided_at IS NULL))
);

CREATE INDEX issue_log_status_idx ON issue_log (status, created_at DESC);
CREATE INDEX issue_log_account_idx ON issue_log (account_id, created_at DESC);

-- A row is written once and decided once: no DELETE, and an UPDATE only moves a pending row to a
-- decision without changing what was requested.
-- +goose StatementBegin
CREATE FUNCTION issue_log_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF OLD.status = 'pending'
            AND (NEW.id, NEW.kind, NEW.account_id, NEW.from_account, NEW.amount, NEW.lak_paid, NEW.reason, NEW.requested_by, NEW.created_at)
                IS NOT DISTINCT FROM
                (OLD.id, OLD.kind, OLD.account_id, OLD.from_account, OLD.amount, OLD.lak_paid, OLD.reason, OLD.requested_by, OLD.created_at)
        THEN
            RETURN NEW;
        END IF;
    END IF;
    RAISE EXCEPTION 'issue_log rows are append-only; only a pending row may be decided (%)', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER issue_log_append_only
    BEFORE UPDATE OR DELETE ON issue_log
    FOR EACH ROW EXECUTE FUNCTION issue_log_guard();

CREATE TRIGGER issue_log_no_truncate
    BEFORE TRUNCATE ON issue_log
    FOR EACH STATEMENT EXECUTE FUNCTION issue_log_guard();

-- +goose Down
DROP TABLE issue_log;
DROP FUNCTION issue_log_guard();
DROP TABLE account_balances;
DELETE FROM point_accounts WHERE kind IN ('budget', 'sponsor');
