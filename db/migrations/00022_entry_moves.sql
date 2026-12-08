-- Entry moves, ledger option C (intent 0029, design M3 and M11): every funder-account change the
-- shadow makes for a ledger entry is stored as one zero-sum move, so a sponsor statement can say
-- whose points were given, redeemed, expired or taken back. point_entries is not altered: the
-- moves sit next to it, keyed by the entry. Written only while ledger.funder_shadow is on.

-- +goose Up
-- Keys: user:{user_id}:{funder}, budget:{category}, sponsor:{sid}, end:{name} (intent 0028). The
-- user id is not checked here (a ':' in it must never fail A's write): readers take the user from
-- point_entries and the funder from the funder column. rule_version is the spend rule of a spend
-- (M11) and set exactly on moves into end:redeemed. created_at is the entry's created_at.
CREATE TABLE entry_moves (
    entry_id     bigint      NOT NULL REFERENCES point_entries (id),
    seq          smallint    NOT NULL CHECK (seq > 0),
    from_account text        NOT NULL,
    to_account   text        NOT NULL,
    funder       text        NOT NULL CHECK (funder ~ '^(tripbuddy|sponsor:[A-Za-z0-9_-]{1,64})$'),
    amount       integer     NOT NULL CHECK (amount > 0),
    rule_version smallint    NULL CHECK (rule_version IN (1, 2)),
    created_at   timestamptz NOT NULL,
    PRIMARY KEY (entry_id, seq),
    CONSTRAINT entry_moves_from_key CHECK (from_account ~ '^(user:.+:(tripbuddy|sponsor:[A-Za-z0-9_-]{1,64})|budget:[a-z][a-z0-9_]{0,63}|sponsor:[A-Za-z0-9_-]{1,64}|end:(redeemed|expired|taken_back|converted))$'),
    CONSTRAINT entry_moves_to_key CHECK (to_account ~ '^(user:.+:(tripbuddy|sponsor:[A-Za-z0-9_-]{1,64})|budget:[a-z][a-z0-9_]{0,63}|sponsor:[A-Za-z0-9_-]{1,64}|end:(redeemed|expired|taken_back|converted))$'),
    -- M3: a move leaves one account for another.
    CONSTRAINT entry_moves_from_to CHECK (from_account <> to_account),
    -- M8: never user -> user; and every entry move touches exactly one user account, whose funder
    -- is the funder column.
    CONSTRAINT entry_moves_no_user_to_user CHECK (NOT (from_account LIKE 'user:%' AND to_account LIKE 'user:%')),
    CONSTRAINT entry_moves_one_user_side CHECK (from_account LIKE 'user:%' OR to_account LIKE 'user:%'),
    CONSTRAINT entry_moves_funder_side CHECK (
        right(CASE WHEN from_account LIKE 'user:%' THEN from_account ELSE to_account END, length(funder) + 1) = ':' || funder),
    -- M11: a spend stamps its spend rule; nothing else does.
    CONSTRAINT entry_moves_rule_version CHECK ((rule_version IS NOT NULL) = (to_account = 'end:redeemed'))
);

-- Sponsor statements read one funder's moves by time; INCLUDE lets them sum from the index alone.
CREATE INDEX entry_moves_funder_time_idx ON entry_moves (funder, created_at) INCLUDE (amount, from_account, to_account);

-- +goose StatementBegin
CREATE FUNCTION entry_moves_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'entry_moves is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER entry_moves_no_update_delete
    BEFORE UPDATE OR DELETE ON entry_moves
    FOR EACH ROW EXECUTE FUNCTION entry_moves_append_only();

CREATE TRIGGER entry_moves_no_truncate
    BEFORE TRUNCATE ON entry_moves
    FOR EACH STATEMENT EXECUTE FUNCTION entry_moves_append_only();

-- +goose Down
DROP TABLE entry_moves;
DROP FUNCTION entry_moves_append_only();
