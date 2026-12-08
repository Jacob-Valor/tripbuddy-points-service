-- Campaign earns (intent 0037): a sponsor campaign pays users points per completed activity, at most
-- its quota per user per Lao day, drawn from the sponsor's slices (the hard stop). Every decided
-- action is one campaign_decisions row; the account check subtracts what they drew.

-- +goose Up
-- Null only for campaigns made before this change (they cannot pay: the event answers 422).
ALTER TABLE campaigns ADD COLUMN points_per_action integer NULL
    CONSTRAINT campaigns_points_per_action CHECK (points_per_action > 0 AND points_per_action <= quota_per_user_day);

CREATE TABLE campaign_decisions (
    user_id     text        NOT NULL CHECK (user_id <> ''),
    activity_id text        NOT NULL CHECK (char_length(activity_id) BETWEEN 1 AND 128),
    campaign_id uuid        NOT NULL REFERENCES campaigns (id),
    lao_day     date        NOT NULL,
    outcome     text        NOT NULL CHECK (outcome IN ('paused', 'user_banned', 'not_eligible', 'campaign_ended', 'outside_window', 'daily_quota_reached', 'sponsor_empty', 'awarded')),
    amount      integer     NOT NULL CHECK (amount >= 0),
    entry_id    bigint      NULL REFERENCES point_entries (id),
    slice       smallint    NULL CHECK (slice BETWEEN 0 AND 15),
    event_id    text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, activity_id),
    CONSTRAINT campaign_decisions_awarded CHECK ((outcome = 'awarded') = (entry_id IS NOT NULL AND amount > 0))
);

-- The quota: what a user received from a campaign on one Lao day.
CREATE INDEX campaign_decisions_quota_idx ON campaign_decisions (campaign_id, user_id, lao_day) INCLUDE (amount);

-- +goose StatementBegin
CREATE FUNCTION campaign_decisions_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'campaign_decisions is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER campaign_decisions_no_update_delete
    BEFORE UPDATE OR DELETE ON campaign_decisions
    FOR EACH ROW EXECUTE FUNCTION campaign_decisions_append_only();

CREATE TRIGGER campaign_decisions_no_truncate
    BEFORE TRUNCATE ON campaign_decisions
    FOR EACH STATEMENT EXECUTE FUNCTION campaign_decisions_append_only();

-- The account check also subtracts what awarded campaign earns drew from their sponsor's slices.
CREATE OR REPLACE VIEW v_account_mismatch AS
WITH moves AS (
    SELECT account_id, amount::bigint AS delta FROM issue_log WHERE status = 'approved'
    UNION ALL
    SELECT from_account, -amount::bigint FROM issue_log WHERE status = 'approved' AND from_account IS NOT NULL
    UNION ALL
    SELECT account_id, -amount::bigint FROM budget_draws WHERE slice IS NOT NULL
    UNION ALL
    SELECT c.sponsor_account, -d.amount::bigint FROM campaign_decisions d JOIN campaigns c ON c.id = d.campaign_id
    WHERE d.outcome = 'awarded'
),
expected AS (SELECT account_id, sum(delta)::bigint AS expected FROM moves GROUP BY account_id),
held AS (SELECT account_id, sum(balance)::bigint AS held FROM account_slices WHERE account_id NOT LIKE 'end:%' GROUP BY account_id)
SELECT COALESCE(h.account_id, e.account_id)::text AS account_id,
       COALESCE(e.expected, 0)::bigint            AS expected,
       COALESCE(h.held, 0)::bigint                AS held
FROM held h
FULL JOIN expected e ON e.account_id = h.account_id
WHERE COALESCE(e.expected, 0) <> COALESCE(h.held, 0);

-- A key with no row is on; nothing pays until a person turns the rule on after the Legal check.
INSERT INTO kill_switches (key, off, reason, changed_by)
VALUES ('earn.rule.sponsor_activity', true, 'Campaign earns start off (intent 0037)', 'migration');
INSERT INTO kill_switch_changes (key, off, reason, actor_id)
VALUES ('earn.rule.sponsor_activity', true, 'Campaign earns start off (intent 0037)', 'migration');

-- +goose Down
ALTER TABLE kill_switch_changes DISABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switch_changes WHERE key = 'earn.rule.sponsor_activity';
ALTER TABLE kill_switch_changes ENABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switches WHERE key = 'earn.rule.sponsor_activity';
CREATE OR REPLACE VIEW v_account_mismatch AS
WITH moves AS (
    SELECT account_id, amount::bigint AS delta FROM issue_log WHERE status = 'approved'
    UNION ALL
    SELECT from_account, -amount::bigint FROM issue_log WHERE status = 'approved' AND from_account IS NOT NULL
    UNION ALL
    SELECT account_id, -amount::bigint FROM budget_draws WHERE slice IS NOT NULL
),
expected AS (SELECT account_id, sum(delta)::bigint AS expected FROM moves GROUP BY account_id),
held AS (SELECT account_id, sum(balance)::bigint AS held FROM account_slices WHERE account_id NOT LIKE 'end:%' GROUP BY account_id)
SELECT COALESCE(h.account_id, e.account_id)::text AS account_id,
       COALESCE(e.expected, 0)::bigint            AS expected,
       COALESCE(h.held, 0)::bigint                AS held
FROM held h
FULL JOIN expected e ON e.account_id = h.account_id
WHERE COALESCE(e.expected, 0) <> COALESCE(h.held, 0);
DROP TABLE campaign_decisions;
DROP FUNCTION campaign_decisions_append_only();
ALTER TABLE campaigns DROP COLUMN points_per_action;
