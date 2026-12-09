-- Funder accounts shadow (intent 0028): refuse turning ledger.funder_shadow on again while
-- funder_accounts still holds rows from an earlier on period. Nothing writes them while the switch is
-- off, so after an off period they are stale and cmd/reconcile would page a money bug that is not one
-- (ops/kill-switches.md: the schema owner clears them first). In the database so every path, the
-- staff API, the signed internal route and a manual UPDATE, is held to it.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION kill_switches_funder_shadow_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    -- Only the off → on change. With ON CONFLICT the BEFORE INSERT trigger also fires for a row that
    -- exists, so the stored row is read instead of TG_OP. No row means on already: not a change.
    IF EXISTS (SELECT 1 FROM kill_switches WHERE key = NEW.key AND off)
       AND EXISTS (SELECT 1 FROM funder_accounts) THEN
        RAISE EXCEPTION 'ledger.funder_shadow: clear funder_accounts before turning it on again'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'kill_switches_funder_shadow_stale';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER kill_switches_funder_shadow_guard_row
    BEFORE INSERT OR UPDATE ON kill_switches
    FOR EACH ROW WHEN (NEW.key = 'ledger.funder_shadow' AND NOT NEW.off)
    EXECUTE FUNCTION kill_switches_funder_shadow_guard();

-- +goose Down
DROP TRIGGER kill_switches_funder_shadow_guard_row ON kill_switches;
DROP FUNCTION kill_switches_funder_shadow_guard();
