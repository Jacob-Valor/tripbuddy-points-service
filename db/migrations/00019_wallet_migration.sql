-- Old wallet migration (Spec B.0, intent 0025): one record per user carried over from the backend's
-- buddy_point_wallets, written by cmd/import-wallets in the same transaction as the user's ledger
-- entry, wallet update and creator_earnings row. The CHECKs and the guard repeat the B.0 arithmetic so
-- a wrong record cannot commit; inputs are old points (100 LAK) and LAK.

-- +goose Up
CREATE TABLE wallet_migrations (
    user_id             text        PRIMARY KEY CHECK (user_id <> ''),
    old_balance         bigint      NOT NULL CHECK (old_balance >= 0),
    creator_points      bigint      NOT NULL CHECK (creator_points >= 0),
    creator_lak         bigint      NOT NULL CHECK (creator_lak >= 0),
    new_points          integer     NOT NULL CHECK (new_points >= 0),
    -- Creator points already gone from the old balance (old points); the entry is then 0.
    shortfall           bigint      NOT NULL CHECK (shortfall >= 0),
    creator_lak_carried bigint      NOT NULL CHECK (creator_lak_carried >= 0),
    entry_id            bigint      NULL UNIQUE REFERENCES point_entries (id),
    creator_earning_id  bigint      NULL UNIQUE REFERENCES creator_earnings (id),
    migrated_at         timestamptz NOT NULL,
    -- B.0 steps 2-4: new points = (balance - creator points) x 10, or 0 with the shortfall; creator
    -- cash = lak_value - shortfall x 100 LAK, none when that is not above 0.
    CONSTRAINT wallet_migrations_rule CHECK (
        new_points = greatest(old_balance - creator_points, 0) * 10
        AND shortfall = greatest(creator_points - old_balance, 0)
        AND creator_lak_carried = greatest(creator_lak - shortfall * 100, 0)
    ),
    CONSTRAINT wallet_migrations_entry CHECK ((new_points > 0) = (entry_id IS NOT NULL)),
    CONSTRAINT wallet_migrations_creator CHECK ((creator_lak_carried > 0) = (creator_earning_id IS NOT NULL))
);

-- +goose StatementBegin
CREATE FUNCTION wallet_migrations_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.entry_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM point_entries e
        WHERE e.id = NEW.entry_id AND e.user_id = NEW.user_id AND e.type = 'earn' AND e.category = 'admin'
          AND e.source_type = 'migration' AND e.source_id = NEW.user_id AND e.amount = NEW.new_points
          AND e.spendable_after IS NULL
          AND e.rule_key = format('migration:%s:earn:%s:1', NEW.user_id, NEW.user_id)) THEN
        RAISE EXCEPTION 'wallet migration %: entry % is not its migration entry', NEW.user_id, NEW.entry_id
            USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.creator_earning_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM creator_earnings c
        WHERE c.id = NEW.creator_earning_id AND c.user_id = NEW.user_id AND c.kind = 'migration'
          AND c.amount_lak = NEW.creator_lak_carried AND c.idempotency_key = 'migration:' || NEW.user_id) THEN
        RAISE EXCEPTION 'wallet migration %: creator row % is not its migration row', NEW.user_id, NEW.creator_earning_id
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER wallet_migrations_guard_row
    BEFORE INSERT ON wallet_migrations
    FOR EACH ROW EXECUTE FUNCTION wallet_migrations_guard();

-- The record is the proof of what was carried over: never changed (money_append_only, 00014).
CREATE TRIGGER wallet_migrations_no_update_delete
    BEFORE UPDATE OR DELETE ON wallet_migrations
    FOR EACH ROW EXECUTE FUNCTION money_append_only();

CREATE TRIGGER wallet_migrations_no_truncate
    BEFORE TRUNCATE ON wallet_migrations
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();

-- Spec §6: the points spike rules exclude source_type 'migration', so the one-off import neither
-- pages points_spike / points_day_high nor lifts their 7-day averages. cap_streak reads only the
-- counting categories, which never hold a migration entry (category admin). Same columns as 00006.
CREATE OR REPLACE VIEW v_earn_entries AS
SELECT user_id, category, amount, action_day, created_at
FROM point_entries
WHERE type = 'earn' AND source_type <> 'migration';

-- +goose Down
CREATE OR REPLACE VIEW v_earn_entries AS
SELECT user_id, category, amount, action_day, created_at
FROM point_entries
WHERE type = 'earn';

DROP TABLE wallet_migrations;
DROP FUNCTION wallet_migrations_guard();
