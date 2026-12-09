-- Review earning (intent 0050) starts off, as sponsor campaign earns did (00028): a key with no row is
-- on, so without this row reviews would pay the moment the code deploys. A person turns it on after
-- the product owner accepts the rules. A row already there (someone set the key before this
-- migration) is turned off too; either way one audit line records it.

-- +goose Up
WITH seeded AS (
    INSERT INTO kill_switches (key, off, reason, changed_by)
    VALUES ('earn.rule.review', true, 'Review earning starts off (intent 0050)', 'migration')
    ON CONFLICT (key) DO UPDATE
        SET off = true, reason = EXCLUDED.reason, changed_by = EXCLUDED.changed_by, changed_at = now()
        WHERE kill_switches.off = false
    RETURNING key, off, reason, changed_by
)
INSERT INTO kill_switch_changes (key, off, reason, actor_id)
SELECT key, off, reason, changed_by FROM seeded;

-- +goose Down
ALTER TABLE kill_switch_changes DISABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switch_changes WHERE key = 'earn.rule.review' AND actor_id = 'migration';
ALTER TABLE kill_switch_changes ENABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switches WHERE key = 'earn.rule.review' AND changed_by = 'migration'
    AND NOT EXISTS (SELECT 1 FROM kill_switch_changes c WHERE c.key = 'earn.rule.review');
