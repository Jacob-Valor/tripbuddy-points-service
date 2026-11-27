# Spec: Creator Points API (from intent.md 2026-11-26)
Status: draft. Skills applied: none.

## Requirements
1. Routes under `/api/v1/creator/points`, Bearer access token (`type = access`, user = `sub`), the
   same verification as the wallet. Bodies are bare JSON, camelCase as in the app's `creator.ts`;
   errors use the service's error envelope; datetimes are UTC ISO-8601.
2. `GET /overview?range=7d|month|all` (default `7d`): `availablePoints` = earn entries of views and
   clicks whose `available_at` has passed, minus cash-outs, plus refunds; `pendingPoints` = earn
   entries not yet available; `activityPoints` = activity entries, never cashable. `lakPerPoint`,
   `minCashOutPoints`, `payoutDays {min,max}` and the view and click rates come from config
   ([10], [5,000], [1,3], [100] per 1,000 views, [2] per click). Range totals are by `created_at`:
   `7d` = the last 7 UTC days, `month` = this UTC month so far, `all`; deltas compare with the 7 days
   before or the previous month, and are `null` when there is none (`all`, or a previous total of 0).
   `daily` is the last 7 UTC days, oldest first, zero-filled.
3. `GET /posts?sort=points|views|clicks&range=` lists posts with entries in the range, at most
   [200], `total` = how many; `GET /posts/{postId}/insights` is one post, 404 `POST_NOT_FOUND` if the
   caller has no entries on it. Fields the platform does not send yet are zero or empty, never made up.
4. `GET /payout-account` is `{ "account": ... | null }` (only a verified account); `GET /cash-outs`
   is `{ "items": [...] }` newest first; `GET /cash-outs/{id}` is 404 `CASH_OUT_NOT_FOUND` for
   anyone but its owner.
5. `POST /cash-outs {points, accountId, idempotencyKey}`: pause check, then under the creator's
   lock in one transaction: a known key returns the first request (200); `points` below the minimum
   is 422 `BELOW_MINIMUM`; above `availablePoints` 422 `INSUFFICIENT_POINTS`; an `accountId` that is
   not the creator's verified account 422 `NO_PAYOUT_ACCOUNT`; else the debit entry and the request
   are written together (201) with `remainingPoints`. The kill switch `payout.all` off answers 503
   `CASH_OUT_PAUSED` and writes nothing.
6. Creator points never touch `point_entries`, `wallets` or `cmd/reconcile`.

## Design
Migration `00015_creator_points.sql`: `creator_point_entries` (append-only trigger, shape CHECK),
`creator_payout_accounts`, `creator_cash_outs` (`UNIQUE (user_id, idempotency_key)`). `points_app`
gets SELECT and INSERT on entries and cash-outs, SELECT on accounts (db/roles.sql). Area
`internal/creatorpoints` (rules, ports), adapter `creatorpoints/pgrepo` (sqlc package
`creatorpointsdb` from `db/queries/creator_points.sql`), routes in `internal/api/creator_points.go`.
The balance lock is `pg_advisory_xact_lock` on the user id, as `adjust` does. New `apperr.Unavailable`
(503, no retry hint) carries `CASH_OUT_PAUSED`.

## Money and security check
Integer points and LAK. A balance cannot go below 0: the debit is checked under the lock and the
entry shape CHECK forbids a positive `cash_out`. Entries are append-only (trigger, and no UPDATE or
DELETE grant). Every query filters by the token's `sub`, so a creator reads only their own data.
Only the last 4 digits of an account are stored.

## Areas of concern
- C1 is open (intent.md); the app flag stays off.
- Rejected cash-outs are returned with status `rejected`, which the app's `CashOutStatus` does not
  list; the refund and notification are the later staff path. Owner: app and finance.

## Open questions carried from intent.md
Who writes earn entries and payout accounts.
