-- Kill switch redeem.issue (intent 0034 review): an emergency stop for voucher issue, the spend
-- path. redeem.all and redeem.vendor.<id> stop scans only, so without it stopping spends needs a
-- deploy. It is a stop, not a new earn: seeded on (off = false) with its audit line, so it shows in
-- the switch list from the start and issuing keeps working.

-- +goose Up
ALTER TABLE kill_switches DROP CONSTRAINT kill_switches_key_check;
ALTER TABLE kill_switches ADD CONSTRAINT kill_switches_key_check CHECK (key ~ '^(earn\.rule\.[a-z][a-z0-9_]{0,63}|earn\.category\.(daily|create|visit|play)|redeem\.all|redeem\.issue|redeem\.vendor\.[A-Za-z0-9_-]{1,64}|payout\.all|game\.wheel|game\.sponsor\.[A-Za-z0-9_-]{1,64}|ledger\.funder_shadow|creator\.earn|creator\.guarantee)$');

INSERT INTO kill_switches (key, off, reason, changed_by)
VALUES ('redeem.issue', false, 'Voucher issue stop starts on (intent 0034)', 'migration');
INSERT INTO kill_switch_changes (key, off, reason, actor_id)
VALUES ('redeem.issue', false, 'Voucher issue stop starts on (intent 0034)', 'migration');

-- +goose Down
ALTER TABLE kill_switch_changes DISABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switch_changes WHERE key = 'redeem.issue';
ALTER TABLE kill_switch_changes ENABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switches WHERE key = 'redeem.issue';
ALTER TABLE kill_switches DROP CONSTRAINT kill_switches_key_check;
ALTER TABLE kill_switches ADD CONSTRAINT kill_switches_key_check CHECK (key ~ '^(earn\.rule\.[a-z][a-z0-9_]{0,63}|earn\.category\.(daily|create|visit|play)|redeem\.all|redeem\.vendor\.[A-Za-z0-9_-]{1,64}|payout\.all|game\.wheel|game\.sponsor\.[A-Za-z0-9_-]{1,64}|ledger\.funder_shadow|creator\.earn|creator\.guarantee)$');
