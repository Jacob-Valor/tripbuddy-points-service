-- Intent 0016: Creator Points (decision C1 in draft 16). Creators earn points from counted views and
-- clicks, shown separately from the Buddy Point wallet, and cash them out on demand. Own tables:
-- creator points are cashable and Buddy Points are not (Spec B.3), so they never share point_entries,
-- wallets or their reconcile.
--
-- creator_point_entries is the append-only ledger (signed points; earn is paid by the nightly count
-- job, cash_out debits, refund credits back a rejected request). An earn entry counts as available
-- once available_at has passed (the 7-day fake-view check); activity points are never cashable.

-- +goose Up
CREATE TABLE creator_point_entries (
    id           bigserial   PRIMARY KEY,
    user_id      text        NOT NULL,
    points       integer     NOT NULL CHECK (points <> 0),
    kind         text        NOT NULL CHECK (kind IN ('earn', 'cash_out', 'refund')),
    source       text        NOT NULL CHECK (source IN ('views', 'clicks', 'activity', 'cash_out')),
    post_id      text        NULL,
    count        integer     NOT NULL DEFAULT 0 CHECK (count >= 0),
    rule_key     text        NOT NULL UNIQUE,
    available_at timestamptz NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT creator_point_entries_shape CHECK (
        (kind = 'earn' AND points > 0 AND source <> 'cash_out')
        OR (kind = 'cash_out' AND points < 0 AND source = 'cash_out')
        OR (kind = 'refund' AND points > 0 AND source = 'cash_out'))
);

CREATE INDEX creator_point_entries_user_idx ON creator_point_entries (user_id, created_at);
CREATE INDEX creator_point_entries_post_idx ON creator_point_entries (user_id, post_id) WHERE post_id IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION creator_point_entries_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'creator_point_entries is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER creator_point_entries_no_update_delete
    BEFORE UPDATE OR DELETE ON creator_point_entries
    FOR EACH ROW EXECUTE FUNCTION creator_point_entries_append_only();

CREATE TRIGGER creator_point_entries_no_truncate
    BEFORE TRUNCATE ON creator_point_entries
    FOR EACH STATEMENT EXECUTE FUNCTION creator_point_entries_append_only();

-- One payout account per creator. Only the last 4 digits are kept; the ID check that sets verified
-- (Spec 5.1) runs outside this service, which only reads the row.
CREATE TABLE creator_payout_accounts (
    id           text        PRIMARY KEY DEFAULT gen_random_uuid()::text,
    user_id      text        NOT NULL UNIQUE,
    bank_name    text        NOT NULL CHECK (btrim(bank_name) <> ''),
    account_name text        NOT NULL CHECK (btrim(account_name) <> ''),
    last4        text        NOT NULL CHECK (last4 ~ '^[0-9]{4}$'),
    verified     boolean     NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- A cash-out request and the debit entry it created. remaining_points is the balance left right
-- after the request, kept so an idempotent replay returns the first response unchanged.
CREATE TABLE creator_cash_outs (
    id                text        PRIMARY KEY DEFAULT gen_random_uuid()::text,
    user_id           text        NOT NULL,
    points            integer     NOT NULL CHECK (points > 0),
    lak               bigint      NOT NULL CHECK (lak > 0),
    account_id        text        NOT NULL REFERENCES creator_payout_accounts (id),
    status            text        NOT NULL DEFAULT 'requested' CHECK (status IN ('requested', 'checking', 'paid', 'rejected')),
    idempotency_key   text        NOT NULL CHECK (char_length(idempotency_key) BETWEEN 1 AND 128),
    requested_at      timestamptz NOT NULL DEFAULT now(),
    check_within_days integer     NOT NULL CHECK (check_within_days > 0),
    remaining_points  integer     NOT NULL CHECK (remaining_points >= 0),
    entry_id          bigint      NOT NULL REFERENCES creator_point_entries (id),
    UNIQUE (user_id, idempotency_key)
);

CREATE INDEX creator_cash_outs_user_idx ON creator_cash_outs (user_id, requested_at DESC);

-- +goose Down
DROP TABLE creator_cash_outs;
DROP TABLE creator_payout_accounts;
DROP TABLE creator_point_entries;
DROP FUNCTION creator_point_entries_append_only();
