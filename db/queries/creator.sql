-- Creator eligibility (intent 0041). Lockers of the creators row (0042-0046) call EnsureCreator /
-- LockCreator through internal/creator/pgrepo; only ApplyCreator writes payout_ready.

-- name: EnsureCreator :exec
-- version 0 and payout_ready false are the column defaults: a new row is "never a creator".
INSERT INTO creators (user_id, updated_at) VALUES (@user_id, @updated_at)
ON CONFLICT (user_id) DO NOTHING;

-- name: LockCreator :one
SELECT user_id, version, payout_ready, payout_ready_first_at, updated_at
FROM creators WHERE user_id = @user_id
FOR UPDATE;

-- name: InsertSnapshot :execrows
INSERT INTO creator_eligibility (
    user_id, version, effective_on, occurred_at, payout_ready, founding_from, founding_until,
    target_month, target_met, followers, followers_target, views_30d, views_target, event_id, received_at
) VALUES (
    @user_id, @version, @effective_on, @occurred_at, @payout_ready, sqlc.narg(founding_from), sqlc.narg(founding_until),
    sqlc.narg(target_month), sqlc.narg(target_met), sqlc.narg(followers), sqlc.narg(followers_target),
    sqlc.narg(views_30d), sqlc.narg(views_target), @event_id, @received_at
)
ON CONFLICT (user_id, version) DO NOTHING;

-- name: ApplyCreator :exec
-- A higher version: its flag; ready_at (the snapshot's occurred_at when it is payout-ready, else
-- NULL) only ever moves payout_ready_first_at earlier (LEAST ignores NULL).
UPDATE creators
SET version = @version,
    payout_ready = @payout_ready,
    payout_ready_first_at = LEAST(payout_ready_first_at, sqlc.narg(ready_at)::timestamptz),
    updated_at = @updated_at
WHERE user_id = @user_id;

-- name: EarlierPayoutReady :execrows
-- A late, lower version that was payout-ready earlier than the stored first time moves only it.
UPDATE creators
SET payout_ready_first_at = @ready_at, updated_at = @updated_at
WHERE user_id = @user_id AND version > 0 AND (payout_ready_first_at IS NULL OR payout_ready_first_at > @ready_at);

-- name: GetCreator :one
SELECT user_id, version, payout_ready, payout_ready_first_at, updated_at
FROM creators WHERE user_id = @user_id AND version >= 1;

-- name: SnapshotInForce :one
SELECT user_id, version, effective_on, occurred_at, payout_ready, founding_from, founding_until,
    target_month, target_met, followers, followers_target, views_30d, views_target, event_id, received_at
FROM creator_eligibility
WHERE user_id = @user_id AND effective_on <= @day
ORDER BY version DESC
LIMIT 1;

-- name: LatestSnapshot :one
SELECT user_id, version, effective_on, occurred_at, payout_ready, founding_from, founding_until,
    target_month, target_met, followers, followers_target, views_30d, views_target, event_id, received_at
FROM creator_eligibility
WHERE user_id = @user_id
ORDER BY version DESC
LIMIT 1;

-- name: CreatorHistory :many
SELECT user_id, version, effective_on, occurred_at, payout_ready, founding_from, founding_until,
    target_month, target_met, followers, followers_target, views_30d, views_target, event_id, received_at
FROM creator_eligibility
WHERE user_id = @user_id
ORDER BY version DESC;

-- name: ListCreators :many
-- Creators (version >= 1), newest updated_at first. basis filters on today's basis: the rule of
-- creator.EligibleOn over the snapshot in force on day (TestListBasisMatchesEligibleOn).
SELECT c.user_id, c.version, c.payout_ready, c.payout_ready_first_at, c.updated_at,
    l.founding_from, l.founding_until, l.target_month, l.target_met, l.followers, l.followers_target,
    l.views_30d, l.views_target,
    COALESCE(f.version, 0)::bigint AS day_version, f.founding_from AS day_founding_from, f.founding_until AS day_founding_until,
    f.target_met AS day_target_met
FROM creators c
JOIN LATERAL (
    SELECT e.founding_from, e.founding_until, e.target_month, e.target_met, e.followers, e.followers_target,
        e.views_30d, e.views_target
    FROM creator_eligibility e WHERE e.user_id = c.user_id ORDER BY e.version DESC LIMIT 1
) l ON true
LEFT JOIN LATERAL (
    SELECT e.version, e.founding_from, e.founding_until, e.target_met
    FROM creator_eligibility e WHERE e.user_id = c.user_id AND e.effective_on <= @day
    ORDER BY e.version DESC LIMIT 1
) f ON true
WHERE c.version >= 1
    AND (sqlc.narg(payout_ready)::boolean IS NULL OR c.payout_ready = sqlc.narg(payout_ready)::boolean)
    AND (sqlc.narg(basis)::text IS NULL OR sqlc.narg(basis)::text = CASE
        WHEN f.founding_from <= @day AND @day <= f.founding_until THEN 'founding'
        WHEN f.target_met THEN 'target'
        ELSE 'none' END)
ORDER BY c.updated_at DESC, c.user_id
LIMIT @row_limit;

-- name: SnapshotsUpTo :many
-- Every version effective by day: creator.InForce picks the one in force on each day up to it.
SELECT user_id, version, effective_on, occurred_at, payout_ready, founding_from, founding_until,
    target_month, target_met, followers, followers_target, views_30d, views_target, event_id, received_at
FROM creator_eligibility
WHERE user_id = @user_id AND effective_on <= @day
ORDER BY version;
