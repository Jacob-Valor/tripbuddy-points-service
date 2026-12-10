-- The daily streak (intent 0051) starts off: a key with no row is on, so without this row streak
-- earning would go live on deploy. A person turns it on after the product owner accepts intent 0051.
-- A row already there (a person set the key, e.g. before a Down and Up again) is turned off too only
-- when it is on; either way one audit line records what this migration did. earn.category.daily is
-- not seeded: it is an existing category switch, and turning a category off belongs to an incident.

-- +goose Up
WITH seeded AS (
    INSERT INTO kill_switches (key, off, reason, changed_by)
    VALUES ('earn.rule.streak', true, 'Daily streak starts off (intent 0051)', 'migration')
    ON CONFLICT (key) DO UPDATE
        SET off = true, reason = EXCLUDED.reason, changed_by = EXCLUDED.changed_by, changed_at = now()
        WHERE kill_switches.off = false
    RETURNING key, off, reason, changed_by
)
INSERT INTO kill_switch_changes (key, off, reason, actor_id)
SELECT key, off, reason, changed_by FROM seeded;

-- +goose Down
-- Removes only this migration's own audit lines; the switch row goes only when this migration set it
-- last and no change of it is left (same as 00054), so a person's change and its state survive.
ALTER TABLE kill_switch_changes DISABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switch_changes WHERE key = 'earn.rule.streak' AND actor_id = 'migration';
ALTER TABLE kill_switch_changes ENABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switches WHERE key = 'earn.rule.streak' AND changed_by = 'migration'
    AND NOT EXISTS (SELECT 1 FROM kill_switch_changes c WHERE c.key = 'earn.rule.streak');
