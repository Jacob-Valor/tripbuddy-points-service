-- Daily streak (intent 0040, Spec §1.1, Appendix A "Earn · Daily"): one append-only row per user
-- and decided Lao day. A counted open writes its day (counted, or refused for a banned or
-- not-eligible user) and, first, the missed days a freeze saved. The user's streak is their latest
-- counted or saved row; version orders a user's rows (1, 2, ...), written under the wallet lock.

-- +goose Up
CREATE TABLE streak_days (
    user_id        text        NOT NULL CHECK (user_id <> ''),
    version        integer     NOT NULL CHECK (version > 0),
    lao_day        date        NOT NULL,
    kind           text        NOT NULL CHECK (kind IN ('counted', 'saved', 'refused')),
    outcome        text        NOT NULL CHECK (outcome IN ('awarded', 'daily_cap_reached', 'paused', 'user_banned', 'not_eligible', 'saved')),
    -- The run length including this day; NULL on a refused day (it is not a streak day).
    streak_day     integer     NULL CHECK (streak_day > 0),
    freeze_used    text        NULL CHECK (freeze_used IN ('free', 'bought')),
    -- Bought freezes held after this day (Phase 1b buys them; nothing does yet, so 0).
    bought_freezes smallint    NOT NULL DEFAULT 0 CHECK (bought_freezes BETWEEN 0 AND 2),
    -- A counted, unpaused day that completed a 7-day cycle (its bonus may be capped to 0): the
    -- Lucky Wheel's extra spin (Phase 2) reads these.
    day7           boolean     NOT NULL DEFAULT false,
    points         integer     NOT NULL DEFAULT 0 CHECK (points >= 0),
    entry_id       bigint      NULL REFERENCES point_entries (id),
    bonus_entry_id bigint      NULL REFERENCES point_entries (id),
    event_id       text        NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, version),
    CONSTRAINT streak_days_one_per_day UNIQUE (user_id, lao_day),
    CONSTRAINT streak_days_kind CHECK (
        (kind = 'refused') = (streak_day IS NULL)
        AND (kind = 'saved') = (freeze_used IS NOT NULL)
        AND (kind = 'saved') = (outcome = 'saved')
        AND (kind = 'counted' OR (points = 0 AND NOT day7))
        AND (kind <> 'refused' OR outcome IN ('user_banned', 'not_eligible'))),
    CONSTRAINT streak_days_entries CHECK (
        (points > 0) = (entry_id IS NOT NULL)
        AND (bonus_entry_id IS NULL OR entry_id IS NOT NULL)
        AND (bonus_entry_id IS NULL OR day7))
);

-- The 8 PM reminder reads the last few days of every user.
CREATE INDEX streak_days_lao_day_idx ON streak_days (lao_day, user_id);

-- +goose StatementBegin
CREATE FUNCTION streak_days_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'streak_days is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER streak_days_no_update_delete
    BEFORE UPDATE OR DELETE ON streak_days
    FOR EACH ROW EXECUTE FUNCTION streak_days_append_only();

CREATE TRIGGER streak_days_no_truncate
    BEFORE TRUNCATE ON streak_days
    FOR EACH STATEMENT EXECUTE FUNCTION streak_days_append_only();

-- +goose Down
DROP TABLE streak_days;
DROP FUNCTION streak_days_append_only();
