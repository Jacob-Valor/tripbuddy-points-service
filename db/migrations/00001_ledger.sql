-- Buddy Point ledger (Spec draft 11, Appendix B).
-- user_id is text to match the Python users.id column (Text primary key); no FK: users live in another database.

-- +goose Up
CREATE TABLE point_entries (
    id                bigserial PRIMARY KEY,
    user_id           text        NOT NULL,
    type              text        NOT NULL CHECK (type IN ('earn', 'spend', 'take_back', 'expiry', 'refund', 'admin')),
    category          text        NULL CHECK (category IN ('daily', 'create', 'visit', 'play', 'admin')),
    amount            integer     NOT NULL CHECK (amount <> 0),
    rule_key          text        NOT NULL UNIQUE,
    action_day        date        NOT NULL,
    funded_by         text        NOT NULL DEFAULT 'tripbuddy',
    reverses_entry_id bigint      NULL REFERENCES point_entries (id),
    spendable_after   timestamptz NULL,
    reason            text        NOT NULL,
    approval_id       text        NULL,
    source_type       text        NOT NULL,
    source_id         text        NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    -- category is set for earn and admin entries only (B.1).
    CONSTRAINT point_entries_category_by_type CHECK ((type IN ('earn', 'admin')) = (category IS NOT NULL))
);

CREATE INDEX point_entries_user_day_idx ON point_entries (user_id, action_day);
CREATE INDEX point_entries_user_locked_idx ON point_entries (user_id, spendable_after) WHERE spendable_after IS NOT NULL;
CREATE INDEX point_entries_reverses_idx ON point_entries (reverses_entry_id) WHERE reverses_entry_id IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION point_entries_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'point_entries is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER point_entries_no_update_delete
    BEFORE UPDATE OR DELETE ON point_entries
    FOR EACH ROW EXECUTE FUNCTION point_entries_append_only();

CREATE TRIGGER point_entries_no_truncate
    BEFORE TRUNCATE ON point_entries
    FOR EACH STATEMENT EXECUTE FUNCTION point_entries_append_only();

-- Cache of the ledger; rebuilt from point_entries, updated in the same transaction as every entry.
CREATE TABLE wallets (
    user_id          text        PRIMARY KEY,
    balance          integer     NOT NULL DEFAULT 0 CHECK (balance >= 0),
    last_activity_at timestamptz NULL,
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE fraud_write_offs (
    id          bigserial PRIMARY KEY,
    user_id     text        NOT NULL,
    source      text        NOT NULL,
    amount      integer     NOT NULL CHECK (amount > 0),
    reason      text        NOT NULL,
    admin_id    text        NULL,
    approval_id text        NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX fraud_write_offs_user_idx ON fraud_write_offs (user_id);

-- Dedupe of Python outbox deliveries. result is the response returned for the first delivery,
-- replayed for duplicates. user_id/action_day/qualified_post_id are dropped by 00002, which moves
-- the per-day post count to post_decisions.
CREATE TABLE inbound_events (
    event_id          text        PRIMARY KEY,
    type              text        NOT NULL,
    received_at       timestamptz NOT NULL DEFAULT now(),
    payload           jsonb       NOT NULL,
    user_id           text        NULL,
    action_day        date        NULL,
    qualified_post_id text        NULL,
    result            jsonb       NULL
);

CREATE INDEX inbound_events_qualified_posts_idx ON inbound_events (user_id, action_day)
    WHERE qualified_post_id IS NOT NULL;

-- +goose Down
DROP TABLE inbound_events;
DROP TABLE fraud_write_offs;
DROP TABLE wallets;
DROP TABLE point_entries;
DROP FUNCTION point_entries_append_only();
