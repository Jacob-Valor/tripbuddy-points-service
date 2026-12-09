-- Creator eligibility (intent 0041): identity's creator.eligibility_changed snapshots, kept as
-- append-only history, and one row per creator with the highest applied version, its payout_ready
-- flag and the first time any snapshot was payout-ready. No money moves here; intents 0042-0046
-- lock the creators row first (FOR UPDATE) before writing or reading owed creator cash.

-- +goose Up
CREATE TABLE creators (
    user_id               text        PRIMARY KEY CHECK (user_id <> ''),
    version               bigint      NOT NULL DEFAULT 0 CHECK (version >= 0),
    payout_ready          boolean     NOT NULL DEFAULT false,
    payout_ready_first_at timestamptz NULL,
    updated_at            timestamptz NOT NULL,
    CHECK (version > 0 OR (NOT payout_ready AND payout_ready_first_at IS NULL)),
    CHECK (NOT payout_ready OR payout_ready_first_at IS NOT NULL)
);

CREATE TABLE creator_eligibility (
    user_id          text        NOT NULL REFERENCES creators (user_id),
    version          bigint      NOT NULL CHECK (version > 0),
    effective_on     date        NOT NULL,
    occurred_at      timestamptz NOT NULL,
    payout_ready     boolean     NOT NULL,
    founding_from    date        NULL,
    founding_until   date        NULL,
    target_month     date        NULL CHECK (extract(day FROM target_month) = 1),
    target_met       boolean     NULL,
    followers        integer     NULL CHECK (followers >= 0),
    followers_target integer     NULL CHECK (followers_target >= 100),
    views_30d        bigint      NULL CHECK (views_30d >= 0),
    views_target     bigint      NULL CHECK (views_target >= 1500),
    event_id         text        NOT NULL UNIQUE,
    received_at      timestamptz NOT NULL,
    PRIMARY KEY (user_id, version),
    CHECK ((founding_from IS NULL) = (founding_until IS NULL)),
    CHECK (founding_until >= founding_from),
    CHECK (num_nulls(target_month, target_met, followers, followers_target, views_30d, views_target) IN (0, 6)),
    CHECK (target_met = (followers >= followers_target AND views_30d >= views_target))
);

-- The snapshot in force on a day: the highest version with effective_on <= day.
CREATE INDEX creator_eligibility_in_force ON creator_eligibility (user_id, effective_on, version DESC);

CREATE TRIGGER creator_eligibility_no_update_delete
    BEFORE UPDATE OR DELETE ON creator_eligibility
    FOR EACH ROW EXECUTE FUNCTION money_append_only();

CREATE TRIGGER creator_eligibility_no_truncate
    BEFORE TRUNCATE ON creator_eligibility
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();

-- +goose Down
DROP TABLE creator_eligibility;
DROP TABLE creators;
