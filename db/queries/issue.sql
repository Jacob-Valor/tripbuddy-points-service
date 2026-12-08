-- name: EnsureSponsorAccount :exec
-- A sponsor's points account exists from its first purchase request on.
INSERT INTO point_accounts (id, kind, unit) VALUES (sqlc.arg(id)::text, 'sponsor', 'points')
ON CONFLICT (id) DO NOTHING;

-- name: InsertIssue :one
INSERT INTO issue_log (kind, account_id, from_account, amount, lak_paid, reason, requested_by, created_at, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'pending')
RETURNING *;

-- name: GetIssue :one
SELECT * FROM issue_log WHERE id = $1;

-- name: LockIssue :one
SELECT * FROM issue_log WHERE id = $1 FOR UPDATE;

-- name: DecideIssue :one
UPDATE issue_log
SET status = $2, decided_by = $3, decided_at = $4, decision_reason = $5
WHERE id = $1 AND status = 'pending'
RETURNING *;

-- name: ExpireIssues :many
-- Same rule as adjustment_requests: a request still pending ttl after created_at expires at that instant.
UPDATE issue_log
SET status = 'expired', decided_by = 'system', decided_at = created_at + sqlc.arg(ttl)::interval,
    decision_reason = sqlc.arg(reason)::text
WHERE status = 'pending' AND created_at <= sqlc.arg(cutoff)::timestamptz
RETURNING *;

-- name: ListIssues :many
SELECT * FROM issue_log
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(account_id)::text IS NULL OR account_id = sqlc.narg(account_id) OR from_account = sqlc.narg(account_id))
ORDER BY created_at DESC, id
LIMIT sqlc.arg(row_limit)::int;

-- name: LockSlices :many
-- A staff move locks every slice of the account it takes from (account order, then slice order).
SELECT slice, balance FROM account_slices WHERE account_id = $1 ORDER BY slice FOR UPDATE;

-- name: CreditSlices :exec
-- amounts[i] goes to slice i-1; missing slice rows are created (a new sponsor account).
INSERT INTO account_slices (account_id, slice, balance)
SELECT sqlc.arg(account_id)::text, (u.ord - 1)::smallint, u.amount
FROM unnest(sqlc.arg(amounts)::bigint[]) WITH ORDINALITY AS u(amount, ord)
ON CONFLICT (account_id, slice) DO UPDATE SET balance = account_slices.balance + EXCLUDED.balance, updated_at = now();

-- name: DebitSlices :exec
-- amounts[i] leaves slice i-1; the caller holds the slice locks and never takes more than a slice holds.
UPDATE account_slices AS s SET balance = s.balance - u.amount, updated_at = now()
FROM unnest(sqlc.arg(amounts)::bigint[]) WITH ORDINALITY AS u(amount, ord)
WHERE s.account_id = sqlc.arg(account_id)::text AND s.slice = u.ord - 1 AND u.amount > 0;

-- name: ListAccounts :many
SELECT a.id, a.kind, COALESCE(b.balance, 0)::bigint AS balance
FROM point_accounts a LEFT JOIN account_balances b ON b.account_id = a.id
WHERE a.kind IN ('budget', 'sponsor')
ORDER BY a.id;

-- name: InsertCampaign :one
INSERT INTO campaigns (sponsor_account, activity, quota_per_user_day, points_per_action, starts_at, ends_at, status, created_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, 'active', $7, $8)
RETURNING *;

-- name: LockCampaign :one
-- NO KEY UPDATE: ending changes no key column, and a campaign earn's campaign_decisions insert takes
-- FOR KEY SHARE on this row (its foreign key) while the end waits on the sponsor slices that earn
-- holds; FOR UPDATE would deadlock them (intent 0037).
SELECT * FROM campaigns WHERE id = $1 FOR NO KEY UPDATE;

-- name: EndCampaign :one
UPDATE campaigns
SET status = 'ended', ended_by = $2, ended_at = $3, end_reason = $4
WHERE id = $1 AND status = 'active'
RETURNING *;

-- name: InsertCampaignRefund :exec
INSERT INTO campaign_refunds (issue_id, campaign_id) VALUES ($1, $2);

-- name: HasPendingRefund :one
SELECT EXISTS (SELECT 1 FROM issue_log WHERE account_id = $1 AND kind = 'refund' AND status = 'pending')::bool;

-- name: ListCampaigns :many
SELECT c.*,
       ARRAY(SELECT r.issue_id FROM campaign_refunds r JOIN issue_log i ON i.id = r.issue_id
             WHERE r.campaign_id = c.id ORDER BY i.amount, r.issue_id)::uuid[] AS refund_ids
FROM campaigns c
WHERE (sqlc.narg(status)::text IS NULL OR c.status = sqlc.narg(status))
ORDER BY c.created_at DESC, c.id
LIMIT sqlc.arg(row_limit)::int;

-- name: GetAccount :one
SELECT a.id, a.kind, COALESCE(b.balance, 0)::bigint AS balance
FROM point_accounts a LEFT JOIN account_balances b ON b.account_id = a.id
WHERE a.id = $1 AND a.kind IN ('budget', 'sponsor');

-- name: AccountSlices :many
-- A read for the dashboard: no lock, the slices as last committed.
SELECT slice, balance FROM account_slices WHERE account_id = $1 ORDER BY slice;

-- name: CampaignByID :one
SELECT c.*,
       ARRAY(SELECT r.issue_id FROM campaign_refunds r JOIN issue_log i ON i.id = r.issue_id
             WHERE r.campaign_id = c.id ORDER BY i.amount, r.issue_id)::uuid[] AS refund_ids
FROM campaigns c
WHERE c.id = $1;

-- name: CampaignSummary :many
-- Per outcome: how many actions, how many users and how many points (intent 0037 req. 10).
SELECT outcome, count(*)::int AS actions, count(DISTINCT user_id)::int AS users, COALESCE(sum(amount), 0)::bigint AS points
FROM campaign_decisions WHERE campaign_id = $1
GROUP BY outcome ORDER BY outcome;

-- name: CampaignRefunds :many
SELECT i.* FROM campaign_refunds r JOIN issue_log i ON i.id = r.issue_id
WHERE r.campaign_id = $1
ORDER BY i.amount, i.id;
