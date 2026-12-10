-- name: InsertInboundEvent :execrows
INSERT INTO inbound_events (event_id, type, payload, payload_sha256)
VALUES ($1, $2, $3, $4)
ON CONFLICT (event_id) DO NOTHING;

-- name: GetInboundEvent :one
SELECT result, payload_sha256 FROM inbound_events WHERE event_id = $1;

-- name: CompleteInboundEvent :exec
UPDATE inbound_events SET result = $2 WHERE event_id = $1;

-- name: PruneInboundPayloads :execrows
-- One batch of cmd/retention: drop raw bodies received before the cutoff; keeps event_id, type,
-- payload_sha256, result and received_at, which dedupe replay needs.
-- ANY(ARRAY(...)), not IN (...): IN plans a seq scan of the whole table per batch; the array is an
-- InitPlan and the update goes through the primary key.
UPDATE inbound_events SET payload = NULL
WHERE event_id = ANY (ARRAY(
    SELECT k.event_id FROM inbound_events k
    WHERE k.payload IS NOT NULL AND k.received_at < sqlc.arg(before)::timestamptz
    ORDER BY k.received_at
    LIMIT sqlc.arg(row_limit)::int
    FOR UPDATE SKIP LOCKED
));

-- name: EnsureWallet :exec
INSERT INTO wallets (user_id) VALUES ($1)
ON CONFLICT (user_id) DO NOTHING;

-- name: LockWallet :one
SELECT user_id, balance, last_activity_at, updated_at
FROM wallets WHERE user_id = $1
FOR UPDATE;

-- name: WalletWithLocked :one
-- GET /wallet in one statement: a statement reads one snapshot, so a concurrent earn cannot split
-- the balance from the locked points. Locked = earn/refund entries still inside their lock window,
-- minus what was already taken back from each: the take_back entries reversing it, plus the
-- write-off of its take-back (intent 0032: the part the balance no longer held is gone too). That
-- write-off's source is the entry's take-back rule_key, {source_type}:{source_id}:take_back:{user_id}:1
-- (Spec B.1; earn.PostTakeBackRuleKey for posts).
SELECT w.balance, w.last_activity_at,
       (SELECT COALESCE(sum(GREATEST(e.amount + COALESCE(tb.taken, 0) - COALESCE(wo.amount, 0), 0)), 0)
        FROM point_entries e
        LEFT JOIN LATERAL (
            SELECT sum(t.amount) AS taken
            FROM point_entries t
            WHERE t.reverses_entry_id = e.id AND t.type = 'take_back'
        ) tb ON true
        LEFT JOIN LATERAL (
            SELECT sum(f.amount) AS amount
            FROM fraud_write_offs f
            WHERE f.user_id = e.user_id
              AND f.source = e.source_type || ':' || e.source_id || ':take_back:' || e.user_id || ':1'
        ) wo ON true
        WHERE e.user_id = w.user_id AND e.type IN ('earn', 'refund')
          AND e.spendable_after > sqlc.arg(now)::timestamptz)::int AS locked
FROM wallets w
WHERE w.user_id = sqlc.arg(user_id);

-- name: PostDecidedBefore :one
SELECT EXISTS (
    SELECT 1 FROM post_decisions WHERE user_id = $1 AND post_id = $2
) AS decided;

-- name: CountQualifiedPostsOnDay :one
SELECT count(*)::int AS posts
FROM post_decisions
WHERE user_id = $1 AND action_day = $2 AND qualified;

-- name: InsertPostDecision :exec
INSERT INTO post_decisions (user_id, post_id, action_day, qualified, outcome, event_id)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: SumCountingEarnOnDay :one
SELECT COALESCE(sum(amount), 0)::int AS earned
FROM point_entries
WHERE user_id = $1 AND action_day = $2 AND type = 'earn'
  AND category = ANY (sqlc.arg(categories)::text[]);

-- name: UpsertUserStatus :execrows
-- Version guard (T37): 1 row when inserted or replaced by a higher version, 0 when the stored
-- version is equal or higher (stale event, nothing changes).
INSERT INTO user_status (user_id, banned, version, event_id, updated_at)
VALUES ($1, $2, $3, $4, now())
ON CONFLICT (user_id) DO UPDATE
SET banned = EXCLUDED.banned, version = EXCLUDED.version, event_id = EXCLUDED.event_id, updated_at = EXCLUDED.updated_at
WHERE user_status.version < EXCLUDED.version;

-- name: UserBanned :one
SELECT EXISTS (
    SELECT 1 FROM user_status WHERE user_id = $1 AND banned
) AS banned;

-- name: UpsertEarnEligibility :execrows
-- Version guard (T37): 1 row when inserted or replaced by a higher version, 0 when the stored
-- version is equal or higher (stale event, nothing changes).
INSERT INTO earn_eligibility (user_id, can_earn, reason, version, event_id, updated_at)
VALUES ($1, $2, $3, $4, $5, now())
ON CONFLICT (user_id) DO UPDATE
SET can_earn = EXCLUDED.can_earn, reason = EXCLUDED.reason, version = EXCLUDED.version,
    event_id = EXCLUDED.event_id, updated_at = EXCLUDED.updated_at
WHERE earn_eligibility.version < EXCLUDED.version;

-- name: UserCanEarn :one
-- No row = can earn (a normal user).
SELECT NOT EXISTS (
    SELECT 1 FROM earn_eligibility WHERE user_id = $1 AND NOT can_earn
) AS can_earn;

-- name: InsertEntry :one
-- created_at is passed in so spendable_after and the wallet's last_activity_at derive from the same instant.
INSERT INTO point_entries (
    user_id, type, category, amount, rule_key, action_day, funded_by,
    spendable_after, reason, source_type, source_id, created_at, approval_id, phone_id, device_id,
    reverses_entry_id
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
ON CONFLICT (rule_key) DO NOTHING
RETURNING id;

-- name: ApplyToWallet :exec
UPDATE wallets
SET balance = balance + sqlc.arg(amount)::int,
    last_activity_at = GREATEST(last_activity_at, sqlc.narg(activity_at)::timestamptz),
    updated_at = now()
WHERE user_id = $1;

-- name: WalletMismatches :many
-- Wallets whose cache disagrees with the ledger (view defined in migration 00006).
SELECT user_id, wallet_balance, ledger_balance, wallet_last_activity_at, ledger_last_activity_at
FROM v_wallet_ledger_mismatch
ORDER BY user_id;

-- name: EntriesAfter :many
-- No created_at filter here: ledger.Feed cuts the page at the first row inside FeedHorizon, so a
-- younger row with a lower id is never jumped over.
SELECT id, user_id, type, amount, rule_key, source_type, source_id, created_at
FROM point_entries
WHERE id > sqlc.arg(after)::bigint
ORDER BY id
LIMIT sqlc.arg(row_limit)::int;

-- name: UserEntries :many
SELECT id, user_id, type, COALESCE(category, '')::text AS category, amount, rule_key, reason, source_type, source_id, created_at, spendable_after
FROM point_entries
WHERE user_id = sqlc.arg(user_id) AND (sqlc.arg(before)::bigint = 0 OR id < sqlc.arg(before)::bigint)
ORDER BY id DESC
LIMIT sqlc.arg(row_limit)::int;

-- name: GetWalletMigrationInputs :one
-- The file values a user was migrated with; a re-run compares them (same: skip, other: refuse).
SELECT user_id, old_balance, creator_points, creator_lak
FROM wallet_migrations WHERE user_id = $1;

-- name: InsertMigrationCreatorEarning :one
-- Opening creator cash of the old wallet migration (Spec B.0 step 3); one per user.
INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
VALUES (sqlc.arg(user_id), 'migration', sqlc.arg(amount_lak), 'migration:' || sqlc.arg(user_id)::text,
        sqlc.arg(reason)::text, sqlc.arg(created_by), sqlc.arg(created_at))
ON CONFLICT (idempotency_key) DO NOTHING
RETURNING id;

-- name: InsertWalletMigration :execrows
INSERT INTO wallet_migrations (user_id, old_balance, creator_points, creator_lak, new_points, shortfall,
    creator_lak_carried, entry_id, creator_earning_id, migrated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (user_id) DO NOTHING;

-- name: WalletMigrationStates :many
-- Spec B.0 step 4 after writing: every record with what the ledger and creator_earnings now hold for
-- the user (all migration entries and rows, so a stray one shows as a difference).
SELECT m.user_id, m.old_balance, m.creator_points, m.creator_lak, m.shortfall,
       (SELECT COALESCE(sum(e.amount), 0) FROM point_entries e
         WHERE e.user_id = m.user_id AND e.source_type = 'migration')::bigint AS ledger_points,
       (SELECT COALESCE(sum(c.amount_lak), 0) FROM creator_earnings c
         WHERE c.user_id = m.user_id AND c.kind = 'migration')::bigint AS creator_rows_lak
FROM wallet_migrations m
ORDER BY m.user_id;

-- Migrated creator cash returned to points (migration 00067, intent 0046).

-- name: MigratedCashFacts :many
-- Every user with a migration row (or only user_id) and what ledger.DecideReturn decides on. A
-- deletion is pending inside or after its grace; held is any open 0043 hold; an open line is one
-- of a pending or approved batch whose transfer is not recorded.
SELECT m.user_id,
       m.amount_lak AS migration_lak,
       (SELECT sum(b.amount_lak) FROM creator_earnings b WHERE b.user_id = m.user_id)::bigint AS balance_lak,
       c.payout_ready_first_at,
       EXISTS (SELECT FROM creator_earnings t WHERE t.user_id = m.user_id AND t.kind = 'to_points')::boolean AS returned,
       coalesce(s.banned, false)::boolean AS banned,
       coalesce(d.pending, false)::boolean AS deleting,
       EXISTS (SELECT FROM creator_payout_holds h WHERE h.user_id = m.user_id AND h.outcome IS NULL)::boolean AS held,
       EXISTS (SELECT FROM creator_payout_lines l WHERE l.user_id = m.user_id AND l.status = 'open')::boolean AS open_line
FROM creator_earnings m
LEFT JOIN creators c ON c.user_id = m.user_id
LEFT JOIN user_status s ON s.user_id = m.user_id
LEFT JOIN account_deletions d ON d.user_id = m.user_id
WHERE m.kind = 'migration' AND (sqlc.narg(user_id)::text IS NULL OR m.user_id = sqlc.narg(user_id))
ORDER BY m.user_id COLLATE "C";

-- name: InsertToPoints :one
-- One return per user: 00030's CHECK fixes the key and created_by = 'system'.
INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
VALUES (sqlc.arg(user_id), 'to_points', -sqlc.arg(returned_lak)::bigint, 'to_points:' || sqlc.arg(user_id)::text,
        sqlc.arg(reason)::text, 'system', sqlc.arg(created_at))
ON CONFLICT (idempotency_key) DO NOTHING
RETURNING id;

-- name: InsertCashReturn :exec
INSERT INTO migrated_cash_returns (user_id, migration_lak, returned_lak, points, launch_day, deadline,
    creator_earning_id, entry_id, returned_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: CashReturnStates :many
-- Every record, to_points row or migrated_cash entry with what creator_earnings and the ledger now
-- hold for the user (all of them, so a stray one shows as a difference).
WITH users AS (
    SELECT user_id FROM migrated_cash_returns
    UNION
    SELECT user_id FROM creator_earnings WHERE kind = 'to_points'
    UNION
    SELECT user_id FROM point_entries WHERE source_type = 'migrated_cash'
)
SELECT u.user_id,
       (r.user_id IS NOT NULL)::boolean AS recorded,
       coalesce(r.migration_lak, 0)::bigint AS record_migration_lak,
       coalesce(r.returned_lak, 0)::bigint AS record_returned_lak,
       coalesce(r.points, 0)::bigint AS record_points,
       (SELECT coalesce(sum(c.amount_lak), 0) FROM creator_earnings c
         WHERE c.user_id = u.user_id AND c.kind = 'migration')::bigint AS migration_lak,
       (SELECT coalesce(-sum(c.amount_lak), 0) FROM creator_earnings c
         WHERE c.user_id = u.user_id AND c.kind = 'to_points')::bigint AS returned_lak,
       (SELECT coalesce(sum(e.amount), 0) FROM point_entries e
         WHERE e.user_id = u.user_id AND e.source_type = 'migrated_cash')::bigint AS points
FROM users u
LEFT JOIN migrated_cash_returns r ON r.user_id = u.user_id
ORDER BY u.user_id;

-- Funder accounts (migration 00021, intent 0028), written in shadow inside the ledger write.

-- name: LockFunderAccounts :many
-- Lock order: the wallet row first (the caller holds it), then these by funder and day.
SELECT funder, lao_day, balance, spendable_after
FROM funder_accounts
WHERE user_id = $1
ORDER BY funder, lao_day
FOR UPDATE;

-- name: CreditFunderAccount :exec
-- One spendable_after per (user, funder, day): the latest lock wins, so the shadow never treats a
-- locked point as spendable.
INSERT INTO funder_accounts (user_id, funder, lao_day, balance, spendable_after)
VALUES ($1, $2, $3, sqlc.arg(amount)::int, sqlc.narg(spendable_after)::timestamptz)
ON CONFLICT (user_id, funder, lao_day) DO UPDATE
SET balance = funder_accounts.balance + EXCLUDED.balance,
    spendable_after = GREATEST(funder_accounts.spendable_after, EXCLUDED.spendable_after),
    updated_at = now();

-- name: DebitFunderAccount :execrows
-- A separate UPDATE (not an upsert): an INSERT checks balance >= 0 before ON CONFLICT is reached.
UPDATE funder_accounts
SET balance = balance - sqlc.arg(amount)::int, updated_at = now()
WHERE user_id = $1 AND funder = $2 AND lao_day = $3;

-- name: InsertFunderShadowGap :exec
INSERT INTO funder_shadow_gaps (entry_id, user_id, reason, missing) VALUES ($1, $2, $3, $4);

-- name: FunderMismatches :many
-- Users whose funder accounts do not add up to the wallet, or hold a negative balance (the CHECK
-- already refuses one; reconcile states it as M2/M4).
SELECT f.user_id, COALESCE(w.balance, 0)::int AS wallet_balance, f.total::int AS funder_balance,
       f.negatives::int AS negative_accounts
FROM (SELECT user_id, sum(balance) AS total, count(*) FILTER (WHERE balance < 0) AS negatives
      FROM funder_accounts GROUP BY user_id) f
LEFT JOIN wallets w ON w.user_id = f.user_id
WHERE f.total <> COALESCE(w.balance, 0) OR f.negatives > 0
ORDER BY f.user_id;

-- name: InsertEntryMove :exec
-- One funder-account move of a ledger entry, written with it while the shadow is on (00023).
INSERT INTO entry_moves (entry_id, seq, from_account, to_account, funder, amount, rule_version, created_at)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.narg(rule_version)::smallint, $7);

-- name: MoveMismatches :many
-- User funder accounts (user, funder; Lao days together) whose balance is not moves in minus moves
-- out. The user is the entry's; the user side of a move is the one starting with 'user:' (00023).
WITH moved AS (
    SELECT e.user_id, m.funder,
           sum(CASE WHEN m.to_account LIKE 'user:%' THEN m.amount ELSE -m.amount END) AS net
    FROM entry_moves m
    JOIN point_entries e ON e.id = m.entry_id
    GROUP BY e.user_id, m.funder
), held AS (
    SELECT user_id, funder, sum(balance) AS balance FROM funder_accounts GROUP BY user_id, funder
)
SELECT COALESCE(h.user_id, m.user_id)::text AS user_id, COALESCE(h.funder, m.funder)::text AS funder,
       COALESCE(h.balance, 0)::int AS account_balance, COALESCE(m.net, 0)::int AS moves_net
FROM held h
FULL JOIN moved m ON m.user_id = h.user_id AND m.funder = h.funder
WHERE COALESCE(h.balance, 0) <> COALESCE(m.net, 0)
ORDER BY 1, 2;

-- name: FunderShadowGaps :many
SELECT entry_id, user_id, reason, missing
FROM funder_shadow_gaps
WHERE created_at >= sqlc.arg(since)::timestamptz
ORDER BY entry_id;

-- name: EntryByRuleKey :one
SELECT id, amount FROM point_entries WHERE rule_key = $1;

-- name: EarnToTakeBack :one
-- post.deleted (intent 0032): the earn entry a take-back reverses, and whether it was already taken
-- back: a take_back entry reversing it, or the write-off of a take-back clamped to nothing (it has
-- no entry; its source is the take-back's rule_key).
SELECT e.id, e.amount, e.action_day, e.funded_by, e.spendable_after,
       (EXISTS (SELECT 1 FROM point_entries t WHERE t.reverses_entry_id = e.id AND t.type = 'take_back')
        OR EXISTS (SELECT 1 FROM fraud_write_offs w
                   WHERE w.user_id = e.user_id AND w.source = sqlc.arg(take_back_key)::text))::bool AS taken_back
FROM point_entries e
WHERE e.rule_key = sqlc.arg(earn_key)::text;

-- name: WriteOffBySource :one
-- PostEntry's write-off for one take-back: source is the take-back's rule_key.
SELECT COALESCE(sum(amount), 0)::int AS amount, count(*)::int AS n
FROM fraud_write_offs
WHERE user_id = $1 AND source = $2;

-- name: InsertWriteOff :exec
INSERT INTO fraud_write_offs (user_id, source, amount, reason) VALUES ($1, $2, $3, $4);

-- name: ShadowSwitchOn :one
-- Read inside the write transaction after the wallet lock; a key with no row is on.
SELECT COALESCE((SELECT NOT off FROM kill_switches WHERE key = sqlc.arg(key)::text), true)::bool AS on;

-- Month close (intent 0031): cmd/close runs these as points_report.

-- name: CloseEntryTotals :many
-- Every entry type's total amount written before the month end.
SELECT type, sum(amount)::bigint AS total
FROM point_entries
WHERE created_at < sqlc.arg(month_end)::timestamptz
GROUP BY type;

-- name: CloseUsersAfter :many
SELECT user_id FROM wallets WHERE user_id > sqlc.arg(after)::text ORDER BY user_id LIMIT sqlc.arg(row_limit);

-- name: CloseTrailEntries :many
-- reverses_day: the shadow takes a post-deleted take-back from the reversed entry's day first.
SELECT e.user_id, e.id, e.type, e.amount, e.funded_by, e.action_day, e.spendable_after, e.created_at,
       r.action_day AS reverses_day
FROM point_entries e
LEFT JOIN point_entries r ON r.id = e.reverses_entry_id
WHERE e.user_id = ANY(sqlc.arg(user_ids)::text[]) AND e.created_at < sqlc.arg(month_end)::timestamptz
ORDER BY e.user_id, e.id;

-- name: LockPeriodCloses :exec
-- One close at a time: a month chains after the row read under this lock.
SELECT pg_advisory_xact_lock(hashtextextended('period_closes', 0));

-- name: PeriodCloses :many
SELECT month, account, closing, sha256, closed_at FROM period_closes;

-- name: InsertPeriodClose :exec
INSERT INTO period_closes (month, account, closing, sha256, closed_at) VALUES ($1, $2, $3, $4, $5);

-- name: ExpiryCandidates :many
-- Wallets with points whose last activity is before the expiry cutoff (Spec B.2), by user_id after
-- the keyset; the expiry job re-checks each under the wallet lock.
SELECT user_id, balance, last_activity_at
FROM wallets
WHERE balance > 0 AND last_activity_at < sqlc.arg(before)::timestamptz
  AND user_id > sqlc.arg(after_user)::text
ORDER BY user_id
LIMIT sqlc.arg(row_limit)::int;

-- name: CountUserExpiries :one
-- The seq of a user's next expiry rule_key (Spec B.1 `wallet:{user}:expiry:{user}:{seq}`); deletion
-- forfeits (also type expiry, source_type deletion) count their own seq.
SELECT count(*)::int FROM point_entries WHERE user_id = $1 AND type = 'expiry' AND source_type = 'wallet';

-- name: BudgetSlices :many
-- No lock: an earn draws one slice and DrawBudgetSlice re-checks it under that row's lock.
SELECT slice, balance FROM account_slices WHERE account_id = $1 ORDER BY slice;

-- name: DrawBudgetSlice :execrows
-- Lock order: wallet → the user's funder accounts → this one slice. No row: the slice no longer holds it.
UPDATE account_slices SET balance = balance - sqlc.arg(amount)::bigint, updated_at = now()
WHERE account_id = sqlc.arg(account_id)::text AND slice = sqlc.arg(slice)::smallint AND balance >= sqlc.arg(amount)::bigint;

-- name: InsertBudgetDraw :exec
INSERT INTO budget_draws (entry_id, account_id, slice, amount) VALUES ($1, $2, $3, $4);

-- Campaign earns (intent 0037).

-- name: CampaignForEarn :one
SELECT id, sponsor_account, activity, points_per_action, quota_per_user_day, starts_at, ends_at, status
FROM campaigns WHERE id = $1;

-- name: GateSponsorSlices :exec
-- An earn holds slice 0 of the sponsor account FOR KEY SHARE before it reads the campaign's status:
-- ending locks the slices FOR UPDATE after the campaign row, so it waits for earns in flight (their
-- draws are in the refund) and an earn after it sees the end. Earn draws (no key update) do not
-- conflict with each other's gate.
SELECT slice FROM account_slices WHERE account_id = $1 AND slice = 0 FOR KEY SHARE;

-- name: CampaignDecided :one
SELECT EXISTS (SELECT 1 FROM campaign_decisions WHERE user_id = $1 AND activity_id = $2)::bool;

-- name: CampaignPaidOnDay :one
SELECT COALESCE(sum(amount), 0)::int FROM campaign_decisions
WHERE campaign_id = $1 AND user_id = $2 AND lao_day = $3;

-- name: InsertCampaignDecision :exec
INSERT INTO campaign_decisions (user_id, activity_id, campaign_id, lao_day, outcome, amount, entry_id, slice, event_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: LockSponsorSlices :many
-- When no single slice holds an earn: lock every slice in slice order (NO KEY UPDATE, so the gates
-- above do not block it) and take the fullest first.
SELECT slice, balance FROM account_slices WHERE account_id = $1 ORDER BY slice FOR NO KEY UPDATE;

-- name: TakeSponsorSlices :exec
-- amounts[i] leaves slice i-1; the caller holds the slice locks and never takes more than a slice holds.
UPDATE account_slices AS s SET balance = s.balance - u.amount, updated_at = now()
FROM unnest(sqlc.arg(amounts)::bigint[]) WITH ORDINALITY AS u(amount, ord)
WHERE s.account_id = sqlc.arg(account_id)::text AND s.slice = u.ord - 1 AND u.amount > 0;

-- name: AccountMismatches :many
SELECT account_id, expected, held FROM v_account_mismatch ORDER BY account_id;

-- name: BudgetGaps :many
SELECT entry_id, account_id, amount FROM budget_draws
WHERE slice IS NULL AND created_at >= sqlc.arg(since)::timestamptz
ORDER BY entry_id;

-- End-account slices (intent 0036): the shadow moves the end account an entry's moves reach.

-- name: CreditEndSlice :exec
-- Lock order: wallet → funder accounts → budget slice → this one end slice.
UPDATE account_slices SET balance = balance + sqlc.arg(amount)::bigint, updated_at = now()
WHERE account_id = sqlc.arg(account_id)::text AND slice = sqlc.arg(slice)::smallint;

-- name: LockEndSlices :many
-- Every move out of an end account locks all 16 slices in slice order, never one slice first, so
-- two such moves cannot deadlock (a conditional UPDATE that fails its re-check still locks its row).
SELECT slice, balance FROM account_slices WHERE account_id = $1 ORDER BY slice FOR UPDATE;

-- name: DebitEndSlice :exec
-- The caller holds the slice locks and takes at most what the slice holds (ledger.TakeEnd).
UPDATE account_slices SET balance = balance - sqlc.arg(amount)::bigint, updated_at = now()
WHERE account_id = sqlc.arg(account_id)::text AND slice = sqlc.arg(slice)::smallint;

-- name: InsertEndSliceGap :exec
INSERT INTO end_slice_gaps (entry_id, account_id, missing) VALUES ($1, $2, $3);

-- name: EndAccountMismatches :many
SELECT account_id, slices, moves_net, gaps FROM v_end_account_mismatch ORDER BY account_id;

-- name: EndSliceGaps :many
SELECT entry_id, account_id, missing FROM end_slice_gaps
WHERE created_at >= sqlc.arg(since)::timestamptz
ORDER BY entry_id;

-- Vouchers (intent 0034, Spec §2.1–§2.2, migrations 00014 and 00050).

-- name: UpsertRewardSnapshot :execrows
-- Version guard (T37): 1 row when inserted or replaced by a higher version, 0 when stale.
INSERT INTO reward_snapshots (reward_id, vendor_id, cost_points, face_value_lak, tripbuddy_share_lak,
    funded_by, min_bill_lak, min_age, stock_limit, hidden_from, version, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, sqlc.narg(stock_limit), sqlc.narg(hidden_from), $9, $10)
ON CONFLICT (reward_id) DO UPDATE
SET vendor_id = EXCLUDED.vendor_id, cost_points = EXCLUDED.cost_points, face_value_lak = EXCLUDED.face_value_lak,
    tripbuddy_share_lak = EXCLUDED.tripbuddy_share_lak, funded_by = EXCLUDED.funded_by,
    min_bill_lak = EXCLUDED.min_bill_lak, min_age = EXCLUDED.min_age, stock_limit = EXCLUDED.stock_limit,
    hidden_from = EXCLUDED.hidden_from, version = EXCLUDED.version, updated_at = EXCLUDED.updated_at
WHERE reward_snapshots.version < EXCLUDED.version;

-- name: UpsertVendorStaff :execrows
-- Version guard per (vendor, user), as UpsertRewardSnapshot.
INSERT INTO vendor_staff (vendor_id, user_id, active, version, updated_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (vendor_id, user_id) DO UPDATE
SET active = EXCLUDED.active, version = EXCLUDED.version, updated_at = EXCLUDED.updated_at
WHERE vendor_staff.version < EXCLUDED.version;

-- name: LockRewardSnapshot :one
-- Serialises issues of one reward, so the stock count cannot race.
SELECT reward_id, vendor_id, cost_points, face_value_lak, tripbuddy_share_lak, funded_by, min_bill_lak,
       min_age, stock_limit, hidden_from
FROM reward_snapshots WHERE reward_id = $1
FOR UPDATE;

-- name: VendorStaffActive :one
SELECT EXISTS (
    SELECT 1 FROM vendor_staff WHERE vendor_id = $1 AND user_id = $2 AND active
) AS active;

-- name: CountLiveVouchersOfReward :one
SELECT count(*)::int FROM vouchers WHERE reward_id = $1 AND status IN ('issued', 'redeemed');

-- name: CountUserVendorVouchers :one
-- Spec §4.1 per-vendor limit: open or redeemed vouchers issued at or after since.
SELECT count(*)::int FROM vouchers
WHERE user_id = $1 AND vendor_id = $2 AND status IN ('issued', 'redeemed') AND issued_at >= sqlc.arg(since)::timestamptz;

-- name: NextVoucherID :one
SELECT nextval('vouchers_id_seq')::bigint AS id;

-- name: InsertVoucher :one
INSERT INTO vouchers (id, user_id, reward_id, vendor_id, code, cost_points, face_value_lak, tripbuddy_share_lak,
    funded_by, min_bill_lak, spend_entry_id, issued_at, expires_at, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 'issued')
RETURNING *;

-- name: VoucherIssueRequest :one
SELECT r.request_sha256, v.*
FROM voucher_issue_requests r
JOIN vouchers v ON v.id = r.voucher_id
WHERE r.user_id = $1 AND r.request_id = $2;

-- name: InsertVoucherIssueRequest :exec
INSERT INTO voucher_issue_requests (user_id, request_id, request_sha256, voucher_id, created_at)
VALUES ($1, $2, $3, $4, $5);

-- name: LockVoucher :one
SELECT * FROM vouchers WHERE id = $1 FOR UPDATE;

-- name: LockVoucherByCode :one
SELECT * FROM vouchers WHERE code = $1 FOR UPDATE;

-- name: GetVoucher :one
SELECT * FROM vouchers WHERE id = $1;

-- name: UserVouchers :many
-- A user's vouchers newest first; before = 0 starts at the newest.
SELECT * FROM vouchers
WHERE user_id = $1 AND (sqlc.arg(before)::bigint = 0 OR id < sqlc.arg(before)::bigint)
ORDER BY id DESC
LIMIT sqlc.arg(row_limit)::int;

-- name: CloseVoucher :one
-- Cancel, expire or refuse an issued voucher (00014 trigger: only once, only closing columns).
UPDATE vouchers
SET status = $2, closed_at = $3, cancel_reason = sqlc.narg(cancel_reason), refund_entry_id = sqlc.narg(refund_entry_id)
WHERE id = $1 AND status = 'issued'
RETURNING *;

-- name: RedeemVoucher :one
UPDATE vouchers
SET status = 'redeemed', closed_at = sqlc.arg(received_at), scan_id = $2, bill_amount_lak = $3,
    scanned_at = sqlc.narg(scanned_at), received_at = sqlc.arg(received_at)
WHERE id = $1 AND status = 'issued'
RETURNING *;

-- name: GetVoucherScan :one
SELECT * FROM voucher_scans WHERE scan_id = $1;

-- name: InsertVoucherScan :execrows
-- A concurrent request with the same scan_id inserts nothing and reads the stored row instead.
INSERT INTO voucher_scans (scan_id, request_sha256, code, voucher_id, vendor_id, staff_user_id, device_id,
    bill_amount_lak, scanned_at, received_at, result)
VALUES ($1, $2, $3, sqlc.narg(voucher_id), $4, $5, sqlc.narg(device_id), sqlc.narg(bill_amount_lak),
    sqlc.narg(scanned_at), $6, $7)
ON CONFLICT (scan_id) DO NOTHING;

-- name: OpenWriteOff :one
-- Spec §2.2 step 1: what the user's take-backs wrote off and voucher refunds have not yet recovered.
SELECT (COALESCE((SELECT sum(amount) FROM fraud_write_offs f WHERE f.user_id = $1), 0)
      - COALESCE((SELECT sum(amount) FROM write_off_recoveries r WHERE r.user_id = $1), 0))::int AS open;

-- name: InsertWriteOffRecovery :exec
INSERT INTO write_off_recoveries (user_id, source, amount, created_at) VALUES ($1, $2, $3, $4);

-- name: WriteOffRecoveryBySource :one
SELECT COALESCE(sum(amount), 0)::int AS amount FROM write_off_recoveries WHERE source = $1;

-- name: OpenVouchersOfVendor :many
SELECT id FROM vouchers WHERE vendor_id = $1 AND status = 'issued' ORDER BY id;

-- name: ExpiredOpenVouchers :many
-- Issued vouchers whose validity ended before now, oldest first, keyset by id.
SELECT id FROM vouchers
WHERE status = 'issued' AND expires_at <= sqlc.arg(now)::timestamptz AND id > sqlc.arg(after_id)::bigint
ORDER BY id
LIMIT sqlc.arg(row_limit)::int;

-- Reviews (migration 00052, intent 0050).

-- name: GetReview :one
SELECT * FROM reviews WHERE review_id = $1;

-- name: LockReview :one
-- After the user's wallet lock (lock order wallet → review, as the event path).
SELECT * FROM reviews WHERE review_id = $1 FOR UPDATE;

-- name: InsertReview :exec
INSERT INTO reviews (
    review_id, user_id, place_id, vendor_id, written_at, action_day, stars, text_length, text_sha256,
    photo_count, video_count, visited, qualified, points, outcome, status, flags, spot_check, queued_at,
    entry_id, paid, event_id
) VALUES (
    sqlc.arg(review_id), sqlc.arg(user_id), sqlc.narg(place_id), sqlc.narg(vendor_id), sqlc.arg(written_at),
    sqlc.arg(action_day), sqlc.arg(stars), sqlc.arg(text_length), sqlc.narg(text_sha256), sqlc.arg(photo_count),
    sqlc.arg(video_count), sqlc.arg(visited), sqlc.arg(qualified), sqlc.arg(points), sqlc.arg(outcome),
    sqlc.arg(status), sqlc.arg(flags)::text[], sqlc.arg(spot_check), sqlc.narg(queued_at), sqlc.narg(entry_id),
    sqlc.arg(paid), sqlc.arg(event_id)
);

-- name: UpdateReview :execrows
-- The fields a staff decision or a deletion moves; the decision itself never changes.
UPDATE reviews
SET outcome = sqlc.arg(outcome), status = sqlc.arg(status), spot_checked_at = sqlc.narg(spot_checked_at),
    entry_id = sqlc.narg(entry_id), paid = sqlc.arg(paid), taken_back = sqlc.arg(taken_back),
    written_off = sqlc.arg(written_off), decided_by = sqlc.narg(decided_by), decided_at = sqlc.narg(decided_at),
    decision_reason = sqlc.narg(decision_reason), updated_at = now()
WHERE review_id = sqlc.arg(review_id);

-- name: InsertReviewMedia :exec
INSERT INTO review_media (user_id, sha256, review_id)
SELECT sqlc.arg(user_id), h, sqlc.arg(review_id) FROM unnest(sqlc.arg(hashes)::text[]) AS h
ON CONFLICT DO NOTHING;

-- name: ReviewSlots :one
-- The user's qualified reviews on the Lao day, and whether one of the place was written within the window.
SELECT (SELECT count(*) FROM reviews d
        WHERE d.user_id = sqlc.arg(user_id) AND d.action_day = sqlc.arg(action_day) AND d.qualified)::int AS on_day,
       EXISTS (SELECT 1 FROM reviews p
               WHERE p.user_id = sqlc.arg(user_id) AND p.place_id = sqlc.arg(place_id) AND p.qualified
                 AND p.written_at > sqlc.arg(place_from)::timestamptz
                 AND p.written_at < sqlc.arg(place_to)::timestamptz) AS place_reviewed;

-- name: ReviewTextUsed :one
-- Exact duplicate text by any account within the window (Spec §1.3).
SELECT EXISTS (
    SELECT 1 FROM reviews
    WHERE text_sha256 = sqlc.arg(text_sha256) AND review_id <> sqlc.arg(review_id)
      AND written_at > sqlc.arg(from_at)::timestamptz AND written_at < sqlc.arg(to_at)::timestamptz
) AS used;

-- name: ReviewMediaUsed :one
-- A file of this review already used by the same account in another review (Spec §1.3).
SELECT EXISTS (
    SELECT 1 FROM review_media
    WHERE user_id = sqlc.arg(user_id) AND sha256 = ANY (sqlc.arg(hashes)::text[]) AND review_id <> sqlc.arg(review_id)
) AS used;

-- name: ActiveVendorStaff :one
-- Spec §4.1: vendor staff earn no review points at their own venue (vendor_staff, migration 00014).
SELECT EXISTS (
    SELECT 1 FROM vendor_staff WHERE vendor_id = $1 AND user_id = $2 AND active
) AS staff;

-- name: ReviewQueue :many
-- Pending staff items, earliest due first (ledger.Review.Due): flagged ones are due flagged_due after
-- they were queued, sampled approved reviews not yet checked spot_check_due after they were written.
SELECT * FROM reviews
WHERE (status = 'flagged' AND sqlc.arg(kind)::text IN ('', 'flagged'))
   OR (status = 'approved' AND spot_check AND spot_checked_at IS NULL AND sqlc.arg(kind)::text IN ('', 'spot_check'))
ORDER BY CASE WHEN status = 'flagged' THEN queued_at + sqlc.arg(flagged_due)::interval
              ELSE written_at + sqlc.arg(spot_check_due)::interval END,
         review_id
LIMIT sqlc.arg(row_limit)::int;

-- Daily streak (intent 0051): one append-only streak_days row per user and decided Lao day.

-- name: StreakState :one
-- The user's latest streak day (counted or saved; NULLs when none), the last free freeze, the
-- earliest refused day after the latest streak day (no freeze can save it), and the latest decided
-- day of any kind with the user's highest version (0 when none).
SELECT
    COALESCE((SELECT max(a.version) FROM streak_days a WHERE a.user_id = sqlc.arg(user_id)::text), 0)::int AS version,
    (SELECT max(a.lao_day) FROM streak_days a WHERE a.user_id = sqlc.arg(user_id)::text)::date AS last_decided_day,
    (SELECT max(f.lao_day) FROM streak_days f WHERE f.user_id = sqlc.arg(user_id)::text AND f.freeze_used = 'free')::date AS last_free_freeze,
    (SELECT d.lao_day FROM streak_days d WHERE d.user_id = sqlc.arg(user_id)::text AND d.kind IN ('counted', 'saved')
     ORDER BY d.lao_day DESC LIMIT 1)::date AS last_day,
    COALESCE((SELECT d.streak_day FROM streak_days d WHERE d.user_id = sqlc.arg(user_id)::text AND d.kind IN ('counted', 'saved')
     ORDER BY d.lao_day DESC LIMIT 1), 0)::int AS streak_day,
    COALESCE((SELECT d.bought_freezes FROM streak_days d WHERE d.user_id = sqlc.arg(user_id)::text AND d.kind IN ('counted', 'saved')
     ORDER BY d.lao_day DESC LIMIT 1), 0)::int AS bought_freezes,
    (SELECT min(r.lao_day) FROM streak_days r WHERE r.user_id = sqlc.arg(user_id)::text AND r.kind = 'refused'
     AND r.lao_day > COALESCE((SELECT max(c.lao_day) FROM streak_days c WHERE c.user_id = sqlc.arg(user_id)::text
     AND c.kind IN ('counted', 'saved')), '-infinity'::date))::date AS first_refused;

-- name: InsertStreakDay :exec
-- The caller holds the user's wallet lock; the primary key and the one-per-day key are the backstop.
INSERT INTO streak_days (user_id, version, lao_day, kind, outcome, streak_day, freeze_used, bought_freezes, day7, points,
    entry_id, bonus_entry_id, event_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: StreakReminderCandidates :many
-- 8 PM push (Spec §1.1): users whose latest streak day falls in [since, day) and who have no row on
-- day or later, in user order after the cursor. The service projects each run onto day (freezes)
-- and keeps the runs of 2+ days.
SELECT s.user_id::text AS user_id, s.lao_day::date AS lao_day, s.streak_day::int AS streak_day,
    s.bought_freezes::int AS bought_freezes,
    (SELECT max(f.lao_day) FROM streak_days f WHERE f.user_id = s.user_id AND f.freeze_used = 'free')::date AS last_free_freeze,
    (SELECT min(r.lao_day) FROM streak_days r WHERE r.user_id = s.user_id AND r.kind = 'refused'
     AND r.lao_day > s.lao_day)::date AS first_refused
FROM (
    SELECT DISTINCT ON (d.user_id) d.user_id, d.lao_day, d.streak_day, d.bought_freezes
    FROM streak_days d
    WHERE d.kind IN ('counted', 'saved') AND d.lao_day >= sqlc.arg(since)::date AND d.lao_day < sqlc.arg(day)::date
      AND d.user_id > sqlc.arg(after)::text
    ORDER BY d.user_id, d.lao_day DESC
) s
WHERE NOT EXISTS (SELECT 1 FROM streak_days t WHERE t.user_id = s.user_id AND t.lao_day >= sqlc.arg(day)::date)
ORDER BY s.user_id
LIMIT sqlc.arg(row_limit)::int;
-- name: UpsertUserAge :execrows
-- Version guard (T37), as UpsertEarnEligibility: 1 row when inserted or replaced by a higher
-- version, 0 when the stored version is equal or higher.
INSERT INTO user_ages (user_id, turns_13_on, turns_18_on, version, event_id, updated_at)
VALUES ($1, $2, $3, $4, $5, now())
ON CONFLICT (user_id) DO UPDATE
SET turns_13_on = EXCLUDED.turns_13_on, turns_18_on = EXCLUDED.turns_18_on, version = EXCLUDED.version,
    event_id = EXCLUDED.event_id, updated_at = EXCLUDED.updated_at
WHERE user_ages.version < EXCLUDED.version;

-- name: UserAge :many
-- No row = age unknown. :many so the adapter tells "no row" from a row with null dates.
SELECT turns_13_on, turns_18_on FROM user_ages WHERE user_id = $1;

-- name: UpsertAccountDeletion :execrows
-- Version guard (T37): 1 row when inserted or replaced by a higher version.
INSERT INTO account_deletions (user_id, pending, requested_at, version, event_id, updated_at)
VALUES ($1, $2, $3, $4, $5, now())
ON CONFLICT (user_id) DO UPDATE
SET pending = EXCLUDED.pending, requested_at = EXCLUDED.requested_at, version = EXCLUDED.version,
    event_id = EXCLUDED.event_id, updated_at = EXCLUDED.updated_at
WHERE account_deletions.version < EXCLUDED.version;

-- name: AccountDeletion :many
-- The user's deletion state; no row = never asked.
SELECT pending, requested_at, version FROM account_deletions WHERE user_id = $1;

-- name: DeletionsDue :many
-- Pending deletions whose grace ended before the cutoff and whose wallet still holds points or who
-- still hold an open voucher (its refund is forfeited with the rest, intent 0034), with the points
-- in those vouchers, by user_id after the keyset; cmd/deletion re-checks each under the wallet lock.
SELECT d.user_id, d.requested_at::timestamptz AS requested_at, d.version, w.balance,
  o.points::int AS open_voucher_points
FROM account_deletions d
JOIN wallets w ON w.user_id = d.user_id
CROSS JOIN LATERAL (SELECT count(*) AS n, COALESCE(sum(v.cost_points), 0) AS points FROM vouchers v
  WHERE v.user_id = d.user_id AND v.status = 'issued') o
WHERE d.pending AND d.requested_at < sqlc.arg(before)::timestamptz
  AND (w.balance > 0 OR o.n > 0)
  AND d.user_id > sqlc.arg(after_user)::text
ORDER BY d.user_id
LIMIT sqlc.arg(row_limit)::int;

-- name: CountDeletionForfeits :one
-- The seq of the next forfeit entry of one deletion request (rule_key deletion:{version}:expiry:{user}:{seq}).
SELECT count(*)::int FROM point_entries
WHERE user_id = sqlc.arg(user_id)::text AND source_type = 'deletion' AND source_id = sqlc.arg(source_id)::text;

-- name: TestGroupRun :many
-- The latest test group change: the state of the test. No row = no test ever ran.
SELECT id, running, split, changed_at FROM test_group_changes ORDER BY id DESC LIMIT 1;

-- name: TestGroupMember :many
SELECT run_id, in_test, bucket, split_bp, assigned_at FROM test_group_members WHERE user_id = $1;

-- name: TestGroupCounts :one
-- Members of one run per group. Read without a lock: two first sightings at once may both count
-- the same total, so a group can pass its minimum by a few users.
SELECT count(*) FILTER (WHERE in_test)::int AS in_test, count(*) FILTER (WHERE NOT in_test)::int AS in_control
FROM test_group_members WHERE run_id = $1;

-- name: InsertTestGroupMember :exec
-- Under the user's wallet lock; ON CONFLICT keeps the first assignment.
INSERT INTO test_group_members (user_id, run_id, in_test, bucket, split_bp, assigned_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id) DO NOTHING;

-- name: InsertTestGroupChange :one
INSERT INTO test_group_changes (running, split, reason, changed_by)
VALUES ($1, $2, $3, $4)
RETURNING id, running, split, changed_at;

-- name: LastTestGroupStart :many
-- The latest run that was started (its id is the members' run_id), running or ended since.
SELECT id, split, changed_at FROM test_group_changes WHERE running ORDER BY id DESC LIMIT 1;

-- name: LockTestGroup :exec
-- Serialises staff starts and ends of the test group (one transaction-scoped advisory lock).
SELECT pg_advisory_xact_lock(43004300);

-- name: StaffUserState :one
-- The staff user status view (intent 0057): the four per-user states the signed user events keep,
-- in one statement. A table with no row for the user leaves its columns null (its version is
-- never null in a row, so a null version means "no record").
SELECT s.banned, s.version AS ban_version, s.updated_at AS ban_recorded_at,
       e.can_earn, e.reason AS earn_reason, e.version AS earn_version, e.updated_at AS earn_recorded_at,
       d.pending AS deletion_pending, d.requested_at AS deletion_requested_at,
       d.version AS deletion_version, d.updated_at AS deletion_recorded_at,
       a.turns_13_on, a.turns_18_on, a.version AS age_version, a.updated_at AS age_recorded_at
FROM (SELECT sqlc.arg(user_id)::text AS user_id) u
LEFT JOIN user_status s ON s.user_id = u.user_id
LEFT JOIN earn_eligibility e ON e.user_id = u.user_id
LEFT JOIN account_deletions d ON d.user_id = u.user_id
LEFT JOIN user_ages a ON a.user_id = u.user_id;
-- Staff voucher reads (intent 0056): the dashboard's voucher lookup, rewards and staff lists.

-- name: GetVoucherByCode :one
SELECT * FROM vouchers WHERE code = $1;

-- name: VoucherScansOf :many
SELECT * FROM voucher_scans WHERE voucher_id = $1 ORDER BY received_at, scan_id;

-- name: ListRewardSnapshots :many
-- Keyset by reward_id; vendor_id NULL lists every vendor.
SELECT * FROM reward_snapshots
WHERE (sqlc.narg(vendor_id)::text IS NULL OR vendor_id = sqlc.narg(vendor_id))
  AND reward_id > sqlc.arg(after)::text
ORDER BY reward_id
LIMIT sqlc.arg(row_limit)::int;

-- name: ListVendorStaff :many
SELECT * FROM vendor_staff WHERE vendor_id = $1 ORDER BY active DESC, user_id;

-- name: OpenVouchersOfUser :many
-- A deleted account's open vouchers (cmd/deletion), by id; each is locked again before its refund.
SELECT id FROM vouchers WHERE user_id = sqlc.arg(user_id)::text AND status = 'issued' ORDER BY id;
