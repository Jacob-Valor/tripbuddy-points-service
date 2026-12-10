-- Founding Creator guarantee lines (intent 0044 Part 2): one row per creator and guarantee month,
-- written by cmd/guarantee after the month close. Only a pending line moves, once, to approved or
-- excluded; nothing is ever deleted. The approved top-up itself is a creator_earnings row
-- (guarantee_topup, CHECKs in 00030).

-- +goose Up
CREATE TABLE guarantee_lines (
    user_id       text        NOT NULL CHECK (user_id <> ''),
    period_month  date        NOT NULL REFERENCES creator_month_closes (period_month)
        CHECK (period_month = date_trunc('month', period_month)::date),
    posts         integer     NOT NULL CHECK (posts >= 0),
    earned_lak    bigint      NOT NULL CHECK (earned_lak >= 0),
    guarantee_lak bigint      NOT NULL CHECK (guarantee_lak > 0),
    topup_lak     bigint      NULL,
    outcome       text        NOT NULL CHECK (outcome IN ('guarantee_off', 'not_eligible', 'too_few_posts', 'earned_enough', 'pending', 'approved', 'excluded')),
    entry_id      bigint      NULL UNIQUE REFERENCES creator_earnings (id),
    decided_by    text        NULL CHECK (decided_by <> ''),
    decided_at    timestamptz NULL,
    reason        text        NULL,
    created_at    timestamptz NOT NULL,
    PRIMARY KEY (user_id, period_month),
    CONSTRAINT guarantee_lines_topup CHECK (
        (outcome IN ('pending', 'approved', 'excluded')) = (topup_lak IS NOT NULL)
        AND (topup_lak IS NULL OR (topup_lak = guarantee_lak - earned_lak AND topup_lak > 0))),
    CONSTRAINT guarantee_lines_entry CHECK ((outcome = 'approved') = (entry_id IS NOT NULL)),
    CONSTRAINT guarantee_lines_decided CHECK (
        (outcome IN ('approved', 'excluded')) = (decided_by IS NOT NULL) AND (decided_by IS NULL) = (decided_at IS NULL)),
    CONSTRAINT guarantee_lines_reason CHECK (
        (outcome = 'excluded') = (reason IS NOT NULL) AND (reason IS NULL OR char_length(btrim(reason)) >= 5))
);

-- The approval's limit reads (per month, per creator, distinct creators) scan approved lines only.
CREATE INDEX guarantee_lines_approved_idx ON guarantee_lines (period_month, user_id) WHERE outcome = 'approved';

-- +goose StatementBegin
CREATE FUNCTION guarantee_lines_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.outcome = 'pending' AND NEW.outcome IN ('approved', 'excluded')
        AND (NEW.user_id, NEW.period_month, NEW.posts, NEW.earned_lak, NEW.guarantee_lak, NEW.topup_lak, NEW.created_at)
            IS NOT DISTINCT FROM (OLD.user_id, OLD.period_month, OLD.posts, OLD.earned_lak, OLD.guarantee_lak, OLD.topup_lak, OLD.created_at)
    THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'guarantee_lines: % is not an allowed line change', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER guarantee_lines_guard_row BEFORE UPDATE OR DELETE ON guarantee_lines
    FOR EACH ROW EXECUTE FUNCTION guarantee_lines_guard();
CREATE TRIGGER guarantee_lines_no_truncate BEFORE TRUNCATE ON guarantee_lines
    FOR EACH STATEMENT EXECUTE FUNCTION guarantee_lines_guard();

-- +goose Down
DROP TABLE guarantee_lines;
DROP FUNCTION guarantee_lines_guard();
