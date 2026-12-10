-- Creator cash kinds and switches (intent 0042 req. 22): every creator_earnings kind of the 0b
-- intents and both creator switch keys, in one place. 0044 (guarantee_topup) and 0046 (to_points)
-- rely on these CHECKs and never redefine them; 00014 is never edited.

-- +goose Up
ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_kind_check;
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_kind_check CHECK (kind IN ('post_day', 'migration', 'month_close', 'payout', 'fraud_deduction', 'adjustment', 'hold_release', 'guarantee_topup', 'to_points'));

ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_sign_by_kind;
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_sign_by_kind CHECK (
    (kind IN ('post_day', 'migration', 'hold_release', 'guarantee_topup') AND amount_lak > 0)
    OR (kind IN ('payout', 'fraud_deduction', 'to_points') AND amount_lak < 0)
    OR (kind = 'adjustment' AND amount_lak <> 0)
    OR kind = 'month_close'
);

ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_approval;
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_approval CHECK (
    (kind IN ('payout', 'fraud_deduction', 'adjustment', 'hold_release', 'guarantee_topup')) = (approval_id IS NOT NULL)
);

-- reason IS NOT NULL: a CHECK that evaluates to NULL passes, so a missing reason must be refused explicitly.
ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_reason;
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_reason CHECK (
    kind NOT IN ('fraud_deduction', 'adjustment', 'migration', 'hold_release', 'guarantee_topup', 'to_points')
    OR (reason IS NOT NULL AND char_length(btrim(reason)) >= 5)
);

-- One close row and at most one guarantee top-up per creator per month.
ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_month_close;
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_month_close CHECK (
    (kind IN ('month_close', 'guarantee_topup')) = (period_month IS NOT NULL)
    AND (kind <> 'month_close' OR idempotency_key = format('month_close:%s:%s', user_id, to_char(period_month, 'YYYY-MM')))
    AND (kind <> 'guarantee_topup' OR idempotency_key = format('guarantee_topup:%s:%s', user_id, to_char(period_month, 'YYYY-MM')))
);

-- 0044 req. 11: the guarantee line is the approval record.
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_guarantee_topup CHECK (
    kind <> 'guarantee_topup' OR approval_id = idempotency_key
);

-- 0046 req. 7: one return to points per creator, written by the system.
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_to_points CHECK (
    kind <> 'to_points' OR (idempotency_key = 'to_points:' || user_id AND created_by = 'system')
);

ALTER TABLE kill_switches DROP CONSTRAINT kill_switches_key_check;
ALTER TABLE kill_switches ADD CONSTRAINT kill_switches_key_check CHECK (key ~ '^(earn\.rule\.[a-z][a-z0-9_]{0,63}|earn\.category\.(daily|create|visit|play)|redeem\.all|redeem\.vendor\.[A-Za-z0-9_-]{1,64}|payout\.all|game\.wheel|game\.sponsor\.[A-Za-z0-9_-]{1,64}|ledger\.funder_shadow|creator\.earn|creator\.guarantee)$');

-- A key with no row is on; both creator switches start off, each with its audit line.
INSERT INTO kill_switches (key, off, reason, changed_by) VALUES
    ('creator.earn', true, 'Creator cash earning starts off (intent 0042)', 'migration'),
    ('creator.guarantee', true, 'Founding guarantee starts off (intent 0042)', 'migration');
INSERT INTO kill_switch_changes (key, off, reason, actor_id) VALUES
    ('creator.earn', true, 'Creator cash earning starts off (intent 0042)', 'migration'),
    ('creator.guarantee', true, 'Founding guarantee starts off (intent 0042)', 'migration');

-- +goose Down
ALTER TABLE kill_switch_changes DISABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switch_changes WHERE key IN ('creator.earn', 'creator.guarantee');
ALTER TABLE kill_switch_changes ENABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switches WHERE key IN ('creator.earn', 'creator.guarantee');
ALTER TABLE kill_switches DROP CONSTRAINT kill_switches_key_check;
ALTER TABLE kill_switches ADD CONSTRAINT kill_switches_key_check CHECK (key ~ '^(earn\.rule\.[a-z][a-z0-9_]{0,63}|earn\.category\.(daily|create|visit|play)|redeem\.all|redeem\.vendor\.[A-Za-z0-9_-]{1,64}|payout\.all|game\.wheel|game\.sponsor\.[A-Za-z0-9_-]{1,64}|ledger\.funder_shadow)$');

ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_to_points;
ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_guarantee_topup;
ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_month_close;
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_month_close CHECK (
    (kind = 'month_close') = (period_month IS NOT NULL)
    AND (kind <> 'month_close' OR idempotency_key = format('month_close:%s:%s', user_id, to_char(period_month, 'YYYY-MM')))
);
ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_reason;
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_reason CHECK (kind NOT IN ('fraud_deduction', 'adjustment', 'migration') OR (reason IS NOT NULL AND char_length(btrim(reason)) >= 5));
ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_approval;
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_approval CHECK ((kind IN ('payout', 'fraud_deduction', 'adjustment')) = (approval_id IS NOT NULL));
ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_sign_by_kind;
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_sign_by_kind CHECK (
    (kind IN ('post_day', 'migration') AND amount_lak > 0)
    OR (kind IN ('payout', 'fraud_deduction') AND amount_lak < 0)
    OR (kind = 'adjustment' AND amount_lak <> 0)
    OR kind = 'month_close'
);
ALTER TABLE creator_earnings DROP CONSTRAINT creator_earnings_kind_check;
ALTER TABLE creator_earnings ADD CONSTRAINT creator_earnings_kind_check CHECK (kind IN ('post_day', 'migration', 'month_close', 'payout', 'fraud_deduction', 'adjustment'));
