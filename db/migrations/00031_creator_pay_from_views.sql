-- Creator pay from qualified views (intent 0042): the counts and decisions creator_earnings
-- post_day rows are built from (req. 10), the month close (req. 16) and the held overage (req. 18).
-- Every table is append-only (money_append_only, 00014); none holds owed money except through
-- creator_earnings.

-- +goose Up
-- The fixed facts of a post, stored with its first count; eligibility is decided once per post
-- from the snapshot in force on the Lao day of posted_at (0041 req. 8).
CREATE TABLE creator_posts (
    post_id             text        PRIMARY KEY CHECK (octet_length(post_id) BETWEEN 1 AND 128),
    user_id             text        NOT NULL CHECK (user_id <> ''),
    metric              text        NOT NULL CHECK (metric IN ('reel_views_40s', 'photo_clicks_10s')),
    posted_at           timestamptz NOT NULL,
    eligible            boolean     NOT NULL,
    eligibility_basis   text        NOT NULL CHECK (eligibility_basis IN ('founding', 'target', 'none')),
    eligibility_version bigint      NULL CHECK (eligibility_version > 0),
    event_id            text        NOT NULL CHECK (event_id <> ''),
    created_at          timestamptz NOT NULL,
    CHECK (eligible = (eligibility_basis IN ('founding', 'target'))),
    CHECK (NOT eligible OR eligibility_version IS NOT NULL)
);

-- One decision per post and Lao day: the first count decides it, later revisions never change it.
CREATE TABLE creator_post_days (
    post_id    text          NOT NULL REFERENCES creator_posts (post_id),
    earn_day   date          NOT NULL,
    user_id    text          NOT NULL CHECK (user_id <> ''),
    outcome    text          NOT NULL CHECK (outcome IN ('paused', 'user_banned', 'not_eligible', 'outside_window', 'counted')),
    rate_lak   numeric(12,4) NOT NULL CHECK (rate_lak > 0),
    entry_id   bigint        NULL UNIQUE REFERENCES creator_earnings (id),
    event_id   text          NOT NULL CHECK (event_id <> ''),
    created_at timestamptz   NOT NULL,
    PRIMARY KEY (post_id, earn_day),
    CHECK (entry_id IS NULL OR outcome = 'counted')
);

CREATE INDEX creator_post_days_user_day ON creator_post_days (user_id, earn_day);
CREATE INDEX creator_post_days_counted_day ON creator_post_days (earn_day) WHERE outcome = 'counted';

-- Every count the backend sent, one row per revision; the close reads the highest (req. 14).
CREATE TABLE creator_view_counts (
    post_id    text        NOT NULL REFERENCES creator_posts (post_id),
    earn_day   date        NOT NULL,
    revision   integer     NOT NULL CHECK (revision >= 1),
    quantity   integer     NOT NULL CHECK (quantity BETWEEN 0 AND 1000000),
    event_id   text        NOT NULL CHECK (event_id <> ''),
    created_at timestamptz NOT NULL,
    PRIMARY KEY (post_id, earn_day, revision)
);

-- One run per Lao month (req. 16). Its presence is "M is closed" for counts (month_closed), 0043
-- and 0044's cmd/guarantee. The factor is factor_num / factor_den, at most 1.
CREATE TABLE creator_month_closes (
    period_month    date          PRIMARY KEY CHECK (extract(day FROM period_month) = 1),
    budget_lak      bigint        NOT NULL CHECK (budget_lak > 0),
    cap_lak         bigint        NOT NULL CHECK (cap_lak > 0),
    reel_rate_lak   numeric(12,4) NOT NULL CHECK (reel_rate_lak > 0),
    reel_floor_lak  numeric(12,4) NOT NULL CHECK (reel_floor_lak >= 0 AND reel_floor_lak <= reel_rate_lak),
    photo_rate_lak  numeric(12,4) NOT NULL CHECK (photo_rate_lak > 0),
    photo_floor_lak numeric(12,4) NOT NULL CHECK (photo_floor_lak >= 0 AND photo_floor_lak <= photo_rate_lak),
    floor_ratio_num bigint        NOT NULL CHECK (floor_ratio_num >= 0),
    floor_ratio_den bigint        NOT NULL CHECK (floor_ratio_den > 0 AND floor_ratio_num <= floor_ratio_den),
    full_lak        bigint        NOT NULL CHECK (full_lak >= 0),
    capped_lak      bigint        NOT NULL CHECK (capped_lak >= 0 AND capped_lak <= full_lak),
    cut_lak         bigint        NOT NULL CHECK (cut_lak >= 0 AND cut_lak <= capped_lak),
    held_lak        bigint        NOT NULL CHECK (held_lak >= 0),
    final_lak       bigint        NOT NULL CHECK (final_lak = cut_lak - held_lak AND final_lak <= budget_lak),
    factor_num      bigint        NOT NULL CHECK (factor_num >= 0),
    factor_den      bigint        NOT NULL CHECK (factor_den > 0 AND factor_num <= factor_den),
    started_at      timestamptz   NOT NULL,
    finished_at     timestamptz   NOT NULL CHECK (finished_at >= started_at)
);

-- One line per creator with a counted day in the month: A, K, P, H, F (req. 14-16). The run row is
-- written last in the close transaction, so the reference is checked at commit.
CREATE TABLE creator_month_lines (
    period_month         date        NOT NULL REFERENCES creator_month_closes (period_month) DEFERRABLE INITIALLY DEFERRED,
    user_id              text        NOT NULL CHECK (user_id <> ''),
    full_lak             bigint      NOT NULL CHECK (full_lak >= 0),
    capped_lak           bigint      NOT NULL CHECK (capped_lak >= 0 AND capped_lak <= full_lak),
    cut_lak              bigint      NOT NULL CHECK (cut_lak >= 0 AND cut_lak <= capped_lak),
    held_lak             bigint      NOT NULL CHECK (held_lak >= 0),
    final_lak            bigint      NOT NULL CHECK (final_lak = cut_lak - held_lak),
    estimate_lak         bigint      NOT NULL CHECK (estimate_lak >= 0),
    month_close_entry_id bigint      NOT NULL UNIQUE REFERENCES creator_earnings (id),
    created_at           timestamptz NOT NULL,
    PRIMARY KEY (period_month, user_id)
);

-- Money over the budget, held for Finance to release or cancel once (0045). Not owed, so not a
-- creator_earnings kind.
CREATE TABLE creator_budget_holds (
    id           bigserial   PRIMARY KEY,
    period_month date        NOT NULL REFERENCES creator_month_closes (period_month) DEFERRABLE INITIALLY DEFERRED,
    user_id      text        NOT NULL CHECK (user_id <> ''),
    amount_lak   bigint      NOT NULL CHECK (amount_lak > 0),
    created_at   timestamptz NOT NULL,
    UNIQUE (period_month, user_id),
    FOREIGN KEY (period_month, user_id) REFERENCES creator_month_lines (period_month, user_id)
);

CREATE TRIGGER creator_posts_no_update_delete BEFORE UPDATE OR DELETE ON creator_posts
    FOR EACH ROW EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_posts_no_truncate BEFORE TRUNCATE ON creator_posts
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_post_days_no_update_delete BEFORE UPDATE OR DELETE ON creator_post_days
    FOR EACH ROW EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_post_days_no_truncate BEFORE TRUNCATE ON creator_post_days
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_view_counts_no_update_delete BEFORE UPDATE OR DELETE ON creator_view_counts
    FOR EACH ROW EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_view_counts_no_truncate BEFORE TRUNCATE ON creator_view_counts
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_month_closes_no_update_delete BEFORE UPDATE OR DELETE ON creator_month_closes
    FOR EACH ROW EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_month_closes_no_truncate BEFORE TRUNCATE ON creator_month_closes
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_month_lines_no_update_delete BEFORE UPDATE OR DELETE ON creator_month_lines
    FOR EACH ROW EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_month_lines_no_truncate BEFORE TRUNCATE ON creator_month_lines
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_budget_holds_no_update_delete BEFORE UPDATE OR DELETE ON creator_budget_holds
    FOR EACH ROW EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_budget_holds_no_truncate BEFORE TRUNCATE ON creator_budget_holds
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();

-- +goose Down
DROP TABLE creator_budget_holds;
DROP TABLE creator_month_lines;
DROP TABLE creator_month_closes;
DROP TABLE creator_view_counts;
DROP TABLE creator_post_days;
DROP TABLE creator_posts;
