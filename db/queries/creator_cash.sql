-- Creator pay from views (intent 0042). Only internal/creatorcash/pgrepo runs these; it inserts the
-- creator_earnings kinds the creatorcash module owns (here: post_day, month_close).

-- name: LockMonthShared :exec
-- A count for Lao month M (req. 17): shared, so counts run in parallel; the close takes it exclusive.
SELECT pg_advisory_xact_lock_shared(@lock_class::int, @month_key::int);

-- name: LockMonthExclusive :exec
SELECT pg_advisory_xact_lock(@lock_class::int, @month_key::int);

-- name: MonthClosed :one
SELECT EXISTS (SELECT 1 FROM creator_month_closes WHERE period_month = @period_month) AS closed;

-- name: GetPost :one
SELECT post_id, user_id, metric, posted_at, eligible, eligibility_basis, eligibility_version
FROM creator_posts WHERE post_id = @post_id;

-- name: InsertPost :exec
INSERT INTO creator_posts (post_id, user_id, metric, posted_at, eligible, eligibility_basis, eligibility_version, event_id, created_at)
VALUES (@post_id, @user_id, @metric, @posted_at, @eligible, @eligibility_basis, sqlc.narg(eligibility_version), @event_id, @created_at);

-- name: GetViewCount :one
SELECT quantity FROM creator_view_counts WHERE post_id = @post_id AND earn_day = @earn_day AND revision = @revision;

-- name: MaxRevision :one
SELECT COALESCE(max(revision), 0)::int AS revision FROM creator_view_counts WHERE post_id = @post_id AND earn_day = @earn_day;

-- name: InsertViewCount :exec
INSERT INTO creator_view_counts (post_id, earn_day, revision, quantity, event_id, created_at)
VALUES (@post_id, @earn_day, @revision, @quantity, @event_id, @created_at);

-- name: DayDecided :one
SELECT EXISTS (SELECT 1 FROM creator_post_days WHERE post_id = @post_id AND earn_day = @earn_day) AS decided;

-- name: InsertPostDay :exec
INSERT INTO creator_post_days (post_id, earn_day, user_id, outcome, rate_lak, entry_id, event_id, created_at)
VALUES (@post_id, @earn_day, @user_id, @outcome, (@rate_lak::text)::numeric, sqlc.narg(entry_id), @event_id, @created_at);

-- name: InsertPostDayEarning :one
INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, post_id, earn_day, metric, quantity, rate_lak, created_by, created_at)
VALUES (@user_id, 'post_day', @amount_lak, @idempotency_key, @post_id, @earn_day, @metric, @quantity, (@rate_lak::text)::numeric,
    'creator.views_qualified', @created_at)
RETURNING id;

-- name: UserBanned :one
SELECT EXISTS (SELECT 1 FROM user_status WHERE user_id = @user_id AND banned) AS banned;

-- name: CountedDays :many
-- Every counted day of the month with its highest revision's quantity and the day's stored rate
-- (req. 14), creators in user_id byte order (the close's lock order).
SELECT d.user_id, v.quantity, d.rate_lak::text AS rate_lak
FROM creator_post_days d
JOIN LATERAL (
    SELECT c.quantity FROM creator_view_counts c
    WHERE c.post_id = d.post_id AND c.earn_day = d.earn_day
    ORDER BY c.revision DESC LIMIT 1
) v ON true
WHERE d.outcome = 'counted' AND d.earn_day >= @first_day AND d.earn_day < @next_first_day
ORDER BY d.user_id COLLATE "C", d.post_id, d.earn_day;

-- name: Estimate :one
-- The creator's post_day rows with earn_day in the month: the estimate (req. 12).
SELECT COALESCE(sum(amount_lak), 0)::bigint AS estimate_lak
FROM creator_earnings
WHERE user_id = @user_id AND kind = 'post_day' AND earn_day >= @first_day AND earn_day < @next_first_day;

-- name: InsertMonthCloseEarning :one
INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, period_month, created_by, created_at)
VALUES (@user_id, 'month_close', @amount_lak, @idempotency_key, @period_month, 'creatorclose', @created_at)
RETURNING id;

-- name: InsertMonthLine :exec
INSERT INTO creator_month_lines (period_month, user_id, full_lak, capped_lak, cut_lak, held_lak, final_lak, estimate_lak,
    month_close_entry_id, created_at)
VALUES (@period_month, @user_id, @full_lak, @capped_lak, @cut_lak, @held_lak, @final_lak, @estimate_lak, @month_close_entry_id, @created_at);

-- name: InsertHold :exec
INSERT INTO creator_budget_holds (period_month, user_id, amount_lak, created_at)
VALUES (@period_month, @user_id, @amount_lak, @created_at);

-- name: InsertMonthClose :exec
INSERT INTO creator_month_closes (period_month, budget_lak, cap_lak, reel_rate_lak, reel_floor_lak, photo_rate_lak, photo_floor_lak,
    floor_ratio_num, floor_ratio_den, full_lak, capped_lak, cut_lak, held_lak, final_lak, factor_num, factor_den, started_at, finished_at)
VALUES (@period_month, @budget_lak, @cap_lak, (@reel_rate_lak::text)::numeric, (@reel_floor_lak::text)::numeric,
    (@photo_rate_lak::text)::numeric, (@photo_floor_lak::text)::numeric, @floor_ratio_num, @floor_ratio_den,
    @full_lak, @capped_lak, @cut_lak, @held_lak, @final_lak, @factor_num, @factor_den, @started_at, @finished_at);

-- name: CreatorDays :many
-- One creator's decided days of a month: the latest count, the decision and the post_day amount.
SELECT d.post_id, d.earn_day, p.metric, v.quantity, v.revision, d.outcome, COALESCE(e.amount_lak, 0)::bigint AS amount_lak
FROM creator_post_days d
JOIN creator_posts p ON p.post_id = d.post_id
JOIN LATERAL (
    SELECT c.quantity, c.revision FROM creator_view_counts c
    WHERE c.post_id = d.post_id AND c.earn_day = d.earn_day
    ORDER BY c.revision DESC LIMIT 1
) v ON true
LEFT JOIN creator_earnings e ON e.id = d.entry_id
WHERE d.user_id = @user_id AND d.earn_day >= @first_day AND d.earn_day < @next_first_day
ORDER BY d.earn_day, d.post_id;

-- name: GetMonthClose :one
SELECT period_month, budget_lak, cap_lak, reel_rate_lak::text AS reel_rate_lak, reel_floor_lak::text AS reel_floor_lak,
    photo_rate_lak::text AS photo_rate_lak, photo_floor_lak::text AS photo_floor_lak, floor_ratio_num, floor_ratio_den,
    full_lak, capped_lak, cut_lak, held_lak, final_lak, factor_num, factor_den, started_at, finished_at
FROM creator_month_closes WHERE period_month = @period_month;

-- name: ListMonthCloses :many
SELECT period_month, budget_lak, cap_lak, reel_rate_lak::text AS reel_rate_lak, reel_floor_lak::text AS reel_floor_lak,
    photo_rate_lak::text AS photo_rate_lak, photo_floor_lak::text AS photo_floor_lak, floor_ratio_num, floor_ratio_den,
    full_lak, capped_lak, cut_lak, held_lak, final_lak, factor_num, factor_den, started_at, finished_at
FROM creator_month_closes ORDER BY period_month DESC;

-- name: MonthLines :many
SELECT period_month, user_id, full_lak, capped_lak, cut_lak, held_lak, final_lak, estimate_lak, month_close_entry_id
FROM creator_month_lines WHERE period_month = @period_month ORDER BY user_id COLLATE "C";

-- name: GetMonthLine :one
SELECT period_month, user_id, full_lak, capped_lak, cut_lak, held_lak, final_lak, estimate_lak, month_close_entry_id
FROM creator_month_lines WHERE period_month = @period_month AND user_id = @user_id;

-- name: ListHolds :many
-- Holds, newest month first; user_id narrows to one creator. A hold's request (intent 0045) is its
-- approved one, else its pending one still inside the 72 h expiry (requested after stale_before).
SELECT h.id, h.period_month, h.user_id, h.amount_lak, h.created_at,
    r.id AS request_id, COALESCE(r.status, '')::text AS request_status, COALESCE(r.creator_kind, '')::text AS request_kind
FROM creator_budget_holds h
LEFT JOIN LATERAL (
    SELECT a.id, a.status, a.creator_kind FROM adjustment_requests a
    WHERE a.hold_id = h.id AND (a.status = 'approved' OR (a.status = 'pending' AND a.requested_at > @stale_before::timestamptz))
    LIMIT 1
) r ON true
WHERE sqlc.narg(user_id)::text IS NULL OR h.user_id = sqlc.narg(user_id)::text
ORDER BY h.period_month DESC, h.user_id COLLATE "C";

-- name: GuaranteeTopup :one
-- The creator's approved Founding Creator top-up T for month M (0 when none), and whether M's
-- guarantee line still waits for a decision (intent 0044 req. 13).
SELECT COALESCE((SELECT sum(amount_lak) FROM creator_earnings
        WHERE user_id = sqlc.arg(user_id)::text AND kind = 'guarantee_topup' AND period_month = sqlc.arg(period_month)::date), 0)::bigint AS topup_lak,
    EXISTS (SELECT 1 FROM guarantee_lines
        WHERE user_id = sqlc.arg(user_id)::text AND period_month = sqlc.arg(period_month)::date AND outcome = 'pending') AS pending;

-- name: FoundingCandidates :many
-- Every user with a founding window in some snapshot effective by day, in the creators lock order;
-- creatorcash.Founding.IsGuaranteeMonth then keeps those whose window in force covers the month.
SELECT user_id FROM creator_eligibility
WHERE effective_on <= @day AND founding_from IS NOT NULL
GROUP BY user_id
ORDER BY user_id COLLATE "C";

-- name: GuaranteePosts :one
-- Eligible posts of the month (intent 0044 req. 7): posted on one of its Lao days, with a counted
-- day whose highest revision's quantity is > 0.
SELECT count(*)::bigint AS posts
FROM creator_posts p
WHERE p.user_id = @user_id AND p.posted_at >= @from_at AND p.posted_at < @to_at
  AND EXISTS (
    SELECT 1 FROM creator_post_days d
    JOIN LATERAL (
        SELECT c.quantity FROM creator_view_counts c
        WHERE c.post_id = d.post_id AND c.earn_day = d.earn_day
        ORDER BY c.revision DESC LIMIT 1
    ) v ON true
    WHERE d.post_id = p.post_id AND d.outcome = 'counted' AND v.quantity > 0
  );

-- name: GuaranteeEarned :one
-- Earned for the guarantee (intent 0044 req. 8): F of the month's line (0 without one) plus the
-- hold_release rows already written for the creator's hold of that month.
SELECT (COALESCE((SELECT l.final_lak FROM creator_month_lines l
        WHERE l.period_month = sqlc.arg(period_month)::date AND l.user_id = sqlc.arg(user_id)::text), 0)
    + COALESCE((SELECT sum(e.amount_lak) FROM creator_budget_holds h
        JOIN creator_earnings e ON e.user_id = h.user_id AND e.kind = 'hold_release' AND e.idempotency_key = 'hold_release:' || h.id::text
        WHERE h.period_month = sqlc.arg(period_month)::date AND h.user_id = sqlc.arg(user_id)::text), 0))::bigint AS earned_lak;

-- name: InsertGuaranteeLine :execrows
-- A re-run of cmd/guarantee inserts nothing for a line an earlier run wrote.
INSERT INTO guarantee_lines (user_id, period_month, posts, earned_lak, guarantee_lak, topup_lak, outcome, created_at)
VALUES (@user_id, @period_month, @posts, @earned_lak, @guarantee_lak, sqlc.narg(topup_lak), @outcome, @created_at)
ON CONFLICT (user_id, period_month) DO NOTHING;

-- name: InsertCorrectionEarning :one
-- An approved creator cash request's row (intent 0045): adjustment, fraud_deduction or hold_release.
INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, reason, created_by, created_at)
VALUES (@user_id, @kind, @amount_lak, @idempotency_key, @approval_id, @reason, @created_by, @created_at)
RETURNING id;

-- name: UnapprovedCreatorCash :many
SELECT entry_id, user_id, kind, amount_lak FROM v_creator_cash_unapproved ORDER BY entry_id;

-- name: LockGuaranteeLine :one
SELECT user_id, period_month, posts, earned_lak, guarantee_lak, topup_lak, outcome, entry_id, decided_by, decided_at, reason, created_at
FROM guarantee_lines WHERE user_id = @user_id AND period_month = @period_month
FOR UPDATE;

-- name: GuaranteeApprovedCounts :one
-- The approved lines the limits of intent 0044 req. 9.6 count, read under the guarantee lock.
SELECT count(*) FILTER (WHERE period_month = sqlc.arg(period_month)::date)::int AS month_lines,
    COALESCE(sum(topup_lak) FILTER (WHERE period_month = sqlc.arg(period_month)::date), 0)::bigint AS month_lak,
    count(*) FILTER (WHERE user_id = sqlc.arg(user_id)::text)::int AS creator_lines,
    count(DISTINCT user_id)::int AS creators
FROM guarantee_lines WHERE outcome = 'approved';

-- name: InsertGuaranteeTopup :one
-- The approved line is the approval record: approval_id is the key (00030's CHECK).
INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, period_month, approval_id, reason, created_by, created_at)
VALUES (@user_id, 'guarantee_topup', @amount_lak, @idempotency_key, @period_month, @idempotency_key, @reason, @created_by, @created_at)
RETURNING id;

-- name: DecideGuaranteeLine :execrows
UPDATE guarantee_lines
SET outcome = @outcome, entry_id = sqlc.narg(entry_id), decided_by = @decided_by, decided_at = @decided_at, reason = sqlc.narg(reason)
WHERE user_id = @user_id AND period_month = @period_month AND outcome = 'pending';

-- name: GuaranteeMonthLines :many
SELECT user_id, period_month, posts, earned_lak, guarantee_lak, topup_lak, outcome, entry_id, decided_by, decided_at, reason, created_at
FROM guarantee_lines WHERE period_month = @period_month
ORDER BY user_id COLLATE "C";

-- name: GuaranteeLines :many
SELECT user_id, period_month, posts, earned_lak, guarantee_lak, topup_lak, outcome, entry_id, decided_by, decided_at, reason, created_at
FROM guarantee_lines
ORDER BY user_id COLLATE "C", period_month;

-- name: GuaranteeWindows :many
-- Every creator whose highest snapshot has a founding window, or who has a guarantee line, with
-- that snapshot's window (intent 0044 req. 3).
WITH latest AS (
    SELECT DISTINCT ON (e.user_id) e.user_id, e.founding_from, e.founding_until
    FROM creator_eligibility e
    ORDER BY e.user_id, e.version DESC
)
SELECT u.user_id::text AS user_id, l.founding_from, l.founding_until
FROM (SELECT user_id FROM latest WHERE founding_from IS NOT NULL UNION SELECT user_id FROM guarantee_lines) u
LEFT JOIN latest l ON l.user_id = u.user_id
ORDER BY u.user_id COLLATE "C";
