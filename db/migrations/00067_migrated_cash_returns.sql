-- Migrated creator cash returned to points (intent 0046): one record per user, written by
-- cmd/return-migrated-cash in the same transaction as the user's to_points creator_earnings row and
-- migrated_cash earn entry. The CHECKs and the guard repeat the rule (req. 6-8), so a wrong record
-- cannot commit. 00030 already allows kind to_points; this migration does not redefine its CHECKs.

-- +goose Up
CREATE TABLE migrated_cash_returns (
    user_id            text        PRIMARY KEY CHECK (user_id <> ''),
    migration_lak      bigint      NOT NULL CHECK (migration_lak > 0),
    returned_lak       bigint      NOT NULL CHECK (returned_lak > 0 AND returned_lak <= migration_lak),
    -- 10 LAK a point, rounded up (req. 6).
    points             integer     NOT NULL CHECK (points = (returned_lak + 9) / 10),
    launch_day         date        NOT NULL,
    deadline           timestamptz NOT NULL,
    creator_earning_id bigint      NOT NULL UNIQUE REFERENCES creator_earnings (id),
    entry_id           bigint      NOT NULL UNIQUE REFERENCES point_entries (id),
    returned_at        timestamptz NOT NULL,
    -- creator.Deadline: launch day + 6 calendar months (month end when shorter) at 00:00 Lao.
    CONSTRAINT migrated_cash_returns_deadline CHECK (
        deadline = (launch_day + interval '6 months')::timestamp AT TIME ZONE 'Asia/Vientiane'
    ),
    CONSTRAINT migrated_cash_returns_after_deadline CHECK (returned_at >= deadline)
);

-- +goose StatementBegin
CREATE FUNCTION migrated_cash_returns_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    migration bigint;
    balance   bigint;
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM creator_earnings c
        WHERE c.id = NEW.creator_earning_id AND c.user_id = NEW.user_id AND c.kind = 'to_points'
          AND c.amount_lak = -NEW.returned_lak AND c.idempotency_key = 'to_points:' || NEW.user_id) THEN
        RAISE EXCEPTION 'migrated cash return %: creator row % is not its to_points row', NEW.user_id, NEW.creator_earning_id
            USING ERRCODE = 'check_violation';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM point_entries e
        WHERE e.id = NEW.entry_id AND e.user_id = NEW.user_id AND e.type = 'earn' AND e.category = 'admin'
          AND e.source_type = 'migrated_cash' AND e.source_id = NEW.user_id AND e.amount = NEW.points
          AND e.spendable_after IS NULL
          AND e.rule_key = format('migrated_cash:%s:earn:%s:1', NEW.user_id, NEW.user_id)) THEN
        RAISE EXCEPTION 'migrated cash return %: entry % is not its migrated_cash entry', NEW.user_id, NEW.entry_id
            USING ERRCODE = 'check_violation';
    END IF;
    -- The to_points row is already in the balance: before it the balance was balance + returned_lak.
    SELECT coalesce(sum(amount_lak) FILTER (WHERE kind = 'migration'), 0), coalesce(sum(amount_lak), 0)
    INTO migration, balance
    FROM creator_earnings WHERE user_id = NEW.user_id;
    IF NEW.migration_lak <> migration OR NEW.returned_lak <> least(migration, balance + NEW.returned_lak) OR balance < 0 THEN
        RAISE EXCEPTION 'migrated cash return %: % LAK returned is not min(migration % LAK, balance % LAK)',
            NEW.user_id, NEW.returned_lak, migration, balance + NEW.returned_lak
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER migrated_cash_returns_guard_row
    BEFORE INSERT ON migrated_cash_returns
    FOR EACH ROW EXECUTE FUNCTION migrated_cash_returns_guard();

CREATE TRIGGER migrated_cash_returns_no_update_delete
    BEFORE UPDATE OR DELETE ON migrated_cash_returns
    FOR EACH ROW EXECUTE FUNCTION money_append_only();

CREATE TRIGGER migrated_cash_returns_no_truncate
    BEFORE TRUNCATE ON migrated_cash_returns
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();

-- Spec §6 (req. 12): the return, like the import, never pages points_spike or points_day_high.
CREATE OR REPLACE VIEW v_earn_entries AS
SELECT user_id, category, amount, action_day, created_at
FROM point_entries
WHERE type = 'earn' AND source_type NOT IN ('migration', 'migrated_cash');

-- +goose Down
CREATE OR REPLACE VIEW v_earn_entries AS
SELECT user_id, category, amount, action_day, created_at
FROM point_entries
WHERE type = 'earn' AND source_type <> 'migration';

DROP TABLE migrated_cash_returns;
DROP FUNCTION migrated_cash_returns_guard();
