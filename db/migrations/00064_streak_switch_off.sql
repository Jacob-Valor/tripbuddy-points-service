-- +goose Up
-- The daily streak (intent 0051) starts off: a key with no row is on, so without this row streak
-- earning would go live on deploy. A person turns it on after the product owner accepts intent 0051.
-- earn.category.daily is not seeded: it is an existing category switch (every daily earn rule), and
-- turning a category off belongs to an incident, not to one rule's launch.
INSERT INTO kill_switches (key, off, reason, changed_by)
VALUES ('earn.rule.streak', true, 'Daily streak starts off (intent 0051)', 'migration');
INSERT INTO kill_switch_changes (key, off, reason, actor_id)
VALUES ('earn.rule.streak', true, 'Daily streak starts off (intent 0051)', 'migration');

-- +goose Down
ALTER TABLE kill_switch_changes DISABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switch_changes WHERE key = 'earn.rule.streak';
ALTER TABLE kill_switch_changes ENABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switches WHERE key = 'earn.rule.streak';
