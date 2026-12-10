-- Intent 0052 (Spec §3.3): Buddy Point and the Lucky Wheel are [13]+, sponsor games [18]+. Points
-- keeps no birth date: user.age_changed carries only the Lao dates the user turns 13 and 18 (both
-- null when no birth date is on file). version only goes up per user (T37); an event applies only
-- when its version is higher than the stored one. No row = age unknown.

-- +goose Up
CREATE TABLE user_ages (
    user_id     text        PRIMARY KEY,
    turns_13_on date        NULL,
    turns_18_on date        NULL,
    version     bigint      NOT NULL CHECK (version > 0),
    event_id    text        NOT NULL,
    updated_at  timestamptz NOT NULL,
    CONSTRAINT user_ages_both_or_none CHECK ((turns_13_on IS NULL) = (turns_18_on IS NULL)),
    CONSTRAINT user_ages_order CHECK (turns_18_on > turns_13_on)
);

-- A campaign action refused for age is decided like any other refusal (intent 0037 req. 3).
ALTER TABLE campaign_decisions DROP CONSTRAINT campaign_decisions_outcome_check;
ALTER TABLE campaign_decisions ADD CONSTRAINT campaign_decisions_outcome_check
    CHECK (outcome IN ('paused', 'user_banned', 'not_eligible', 'under_age', 'age_unknown', 'campaign_ended', 'outside_window', 'daily_quota_reached', 'sponsor_empty', 'awarded'));

-- +goose Down
ALTER TABLE campaign_decisions DROP CONSTRAINT campaign_decisions_outcome_check;
ALTER TABLE campaign_decisions ADD CONSTRAINT campaign_decisions_outcome_check
    CHECK (outcome IN ('paused', 'user_banned', 'not_eligible', 'campaign_ended', 'outside_window', 'daily_quota_reached', 'sponsor_empty', 'awarded'));
DROP TABLE user_ages;
