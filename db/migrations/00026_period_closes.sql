-- Month close (intent 0031, ledger option C, design §5 period_closes): the closing balance of every
-- account at the end of a Lao month, written once by cmd/close and never changed. sha256 chains each
-- row to the one before it (month, then account by bytes); ops/close.md gives the exact text hashed.

-- +goose Up
CREATE TABLE period_closes (
    month     date        NOT NULL CHECK (extract(day FROM month) = 1),
    account   text        NOT NULL CHECK (account ~ '^(wallets:total|entries:[a-z_]{1,32}|users:(tripbuddy|sponsor:[A-Za-z0-9_-]{1,64})|budget:[a-z][a-z0-9_]{0,63}|sponsor:[A-Za-z0-9_-]{1,64}|end:(redeemed|expired|taken_back|converted))$'),
    closing   bigint      NOT NULL,
    sha256    text        NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    closed_at timestamptz NOT NULL,
    PRIMARY KEY (month, account),
    -- Only A's per-type totals can be negative (spends, take-backs, expiry); no account goes below 0.
    CONSTRAINT period_closes_not_negative CHECK (account LIKE 'entries:%' OR closing >= 0)
);

-- +goose StatementBegin
CREATE FUNCTION period_closes_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'period_closes is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER period_closes_no_update_delete
    BEFORE UPDATE OR DELETE ON period_closes
    FOR EACH ROW EXECUTE FUNCTION period_closes_append_only();

CREATE TRIGGER period_closes_no_truncate
    BEFORE TRUNCATE ON period_closes
    FOR EACH STATEMENT EXECUTE FUNCTION period_closes_append_only();

-- +goose Down
DROP TABLE period_closes;
DROP FUNCTION period_closes_append_only();
