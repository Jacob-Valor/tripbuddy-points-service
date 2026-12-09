-- Intents 0041-0043 meet reviews (0039) and the streak (0040): a review or an app open refused by
-- EarnRefusal stores deletion_pending, under_age, age_unknown or test_group. Without this a refused
-- review or open of such a user failed the CHECK (HTTP 500). A refused streak day stays kind
-- 'refused' (not a streak day, no points), as for a ban.

-- +goose Up
ALTER TABLE reviews DROP CONSTRAINT reviews_outcome_check;
ALTER TABLE reviews ADD CONSTRAINT reviews_outcome_check
    CHECK (outcome IN ('paused', 'user_banned', 'not_eligible', 'deletion_pending', 'under_age', 'age_unknown', 'test_group', 'phone_unverified',
                       'own_venue', 'place_review_limit', 'daily_review_limit', 'daily_cap_reached', 'awarded',
                       'held_for_review', 'review_deleted'));

ALTER TABLE streak_days DROP CONSTRAINT streak_days_outcome_check;
ALTER TABLE streak_days ADD CONSTRAINT streak_days_outcome_check
    CHECK (outcome IN ('awarded', 'daily_cap_reached', 'paused', 'user_banned', 'not_eligible', 'deletion_pending', 'under_age', 'age_unknown', 'test_group', 'saved'));

ALTER TABLE streak_days DROP CONSTRAINT streak_days_kind;
ALTER TABLE streak_days ADD CONSTRAINT streak_days_kind CHECK (
    (kind = 'refused') = (streak_day IS NULL)
    AND (kind = 'saved') = (freeze_used IS NOT NULL)
    AND (kind = 'saved') = (outcome = 'saved')
    AND (kind = 'counted' OR (points = 0 AND NOT day7))
    AND (kind <> 'refused' OR outcome IN ('user_banned', 'not_eligible', 'deletion_pending', 'under_age', 'age_unknown', 'test_group')));

-- +goose Down
ALTER TABLE streak_days DROP CONSTRAINT streak_days_kind;
ALTER TABLE streak_days ADD CONSTRAINT streak_days_kind CHECK (
    (kind = 'refused') = (streak_day IS NULL)
    AND (kind = 'saved') = (freeze_used IS NOT NULL)
    AND (kind = 'saved') = (outcome = 'saved')
    AND (kind = 'counted' OR (points = 0 AND NOT day7))
    AND (kind <> 'refused' OR outcome IN ('user_banned', 'not_eligible')));

ALTER TABLE streak_days DROP CONSTRAINT streak_days_outcome_check;
ALTER TABLE streak_days ADD CONSTRAINT streak_days_outcome_check
    CHECK (outcome IN ('awarded', 'daily_cap_reached', 'paused', 'user_banned', 'not_eligible', 'saved'));

ALTER TABLE reviews DROP CONSTRAINT reviews_outcome_check;
ALTER TABLE reviews ADD CONSTRAINT reviews_outcome_check
    CHECK (outcome IN ('paused', 'user_banned', 'not_eligible', 'phone_unverified',
                       'own_venue', 'place_review_limit', 'daily_review_limit', 'daily_cap_reached', 'awarded',
                       'held_for_review', 'review_deleted'));
