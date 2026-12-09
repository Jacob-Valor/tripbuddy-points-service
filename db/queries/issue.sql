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

-- name: CreditAccount :exec
INSERT INTO account_balances (account_id, balance) VALUES (sqlc.arg(account_id)::text, sqlc.arg(amount)::bigint)
ON CONFLICT (account_id) DO UPDATE SET balance = account_balances.balance + EXCLUDED.balance, updated_at = now();

-- name: DebitAccount :execrows
-- No row changed: the account holds less than amount (it never goes below 0).
UPDATE account_balances SET balance = balance - sqlc.arg(amount)::bigint, updated_at = now()
WHERE account_id = sqlc.arg(account_id)::text AND balance >= sqlc.arg(amount)::bigint;

-- name: ListAccounts :many
SELECT a.id, a.kind, COALESCE(b.balance, 0)::bigint AS balance
FROM point_accounts a LEFT JOIN account_balances b ON b.account_id = a.id
WHERE a.kind IN ('budget', 'sponsor')
ORDER BY a.id;
