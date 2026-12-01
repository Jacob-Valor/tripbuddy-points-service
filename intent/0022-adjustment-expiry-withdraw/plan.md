# Plan: Adjustment requests expire after 72 h; a requester can withdraw their own (from spec.md 2026-12-01)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `db/migrations/00017_adjustment_expiry_withdraw.sql` (new): status CHECK with `expired` and
  `withdrawn`; `adjustment_second_person` allows `withdrawn`; new `adjustment_withdrawn_by_requester`
  and `adjustment_expired_by_system`. Down restores the 00007 CHECKs (refused while expired or
  withdrawn rows exist).
- `db/queries/adjust.sql`: `ExpireAdjustments`; `AdjustTotals` counts `status IN ('pending',
  'approved')`. `internal/adjust/pgrepo/adjustdb/` regenerated (`make sqlc`).
- `internal/adjust/adjust.go`: statuses, `RequestTTL`, `SystemActor`, `ExpiredReason`,
  `Request.ExpiresAt`, `Tx.Expire`; `decide` (shared by Approve and Reject: lock, closed-status
  answers, expire-commit-then-refuse); Reject withdraws when the actor is the requester; Get and List
  call `expireStale` first. `needSecondPerson`, `lockPending` and `errApproved` replaced by `decide`
  and `errSameApprover`.
- `internal/adjust/pgrepo/repo.go`: `tx.Expire`.
- `internal/adjust/handler/staff.go`: Reject answers "Adjustment withdrawn" for a withdrawal.
- `internal/server/staff/router.go`: `/me` `settings.approval_expiry_hours`.
- `contracts/http/admin.openapi.json` (status enum, `Settings`, approve/reject/list/get texts, 409
  codes), `docs/openapi.json` (`make openapi`).
- Web: `web/src/lib/api/generated/admin.ts` (`bun run types`), `features/adjustments/status.ts`
  (`STATUS_TONES`, `expiresAt`), `components/StatusBadge.tsx`, `components/DecisionButtons.tsx`
  (Withdraw toast), `api.ts` (refresh after a refused decision),
  `routes/_staff/adjustments/$adjustmentId.tsx` (expiry time on a pending request), `locales/en.json`
  and `lo.json`.
- Tests: `internal/adjust/adjust_test.go`, `internal/adjust/pgrepo/repo_test.go`,
  `internal/server/staff/router_test.go` and `contract_test.go`, `cmd/admin/main_test.go`,
  `db/vocabulary_test.go`, `web/src/features/adjustments/status.test.ts`.
- Docs: `ops/dashboard.md` (permissions row, expiry paragraph, two symptoms), `docs/must-test.md`.

## Order of work
1. Migration 00017 and the queries; `make sqlc`.
2. Rules in `internal/adjust` with table tests on the in-memory world (its InTx rolls back on error,
   so an expiry returned from inside the transaction would be caught as lost).
3. `pgrepo.tx.Expire`; integration tests for the CHECKs, the lazy expiry + audit in one transaction
   (rolled back with a failing audit writer), expire-then-refuse committed, no ledger entries, sums.
4. Handler message, `/me` setting, contract, `make openapi`; staff tests and an end-to-end test in
   `cmd/admin` (real router, tokens and Postgres).
5. Dashboard: regenerate types, tones, labels, Withdraw toast, expiry line, refresh after refusal.
6. Runbook and must-test.

## Risks
- **T23 is open** (Decisions #19): option (a) is built; merge waits for Product, Finance and the
  Engineering lead.
- Reads write: `GET` adjustments runs an UPDATE (index `adjustment_requests_status_idx` on
  `(status, requested_at)` keeps it cheap) and can now fail like a write (503 on a lock timeout).
  Not taken: a CronJob (the ticket asked for no new job) or a status computed at read time only
  (the row and the audit log would still say `pending`).
- Concurrency: Approve holds the row lock; a concurrent expiry UPDATE waits and re-checks
  `status = 'pending'`, so it skips an approved row; an Approve after a committed expiry sees
  `expired`. `TestConcurrentApprovalsPostOneEntry` still holds.
- Departures from the ticket: the expiry's `decision_reason` is set (`not decided within 72 h`) so
  the dashboard's Decision card explains it; the audit row's time is when the expiry was stored
  (its `after` carries `decided_at` = the expiry instant). Two CHECKs beyond the ticket's
  (`withdrawn` only by the requester, `expired` only by `system`) back requirements 5 and 2. The
  expiry check runs before `SAME_APPROVER`, so the requester's approve of a stale request answers
  `ADJUSTMENT_EXPIRED`. Approve's 409 now also says `ADJUSTMENT_EXPIRED`; the dashboard shows the
  server's code and message, as for every refusal.
- The dashboard's "Recent staff" card on a member page still lists approved and rejected only.

## Proof
- `internal/adjust`: `TestDecisionAfterRequestTTLExpiresIt` (approve, requester approve, reject,
  withdraw × 72 h, 73 h, 30 days), `TestDecisionJustBeforeRequestTTL`, `TestReadsExpireStaleRequests`,
  `TestRequesterRejectIsWithdrawal`, `TestApproveBySameStaffRejected`,
  `TestDecidedRequestCannotBeWithdrawn`, `TestClosedRequestsDoNotCount`, existing tests.
- `internal/adjust/pgrepo`: `TestStatusChecksOnPostgres`, `TestReadExpiresStaleOnPostgres`,
  `TestDecisionsOnClosedRequestsOnPostgres`, `TestTotalsCountOnlyOpenAndApprovedOnPostgres`,
  `TestDatabaseGuards`.
- `cmd/admin`: `TestStaffWithdrawAndExpiryEndToEnd`; `internal/server/staff`: `TestEnumsMatchGo`,
  `TestMeShowsPermissionsAndPolicy`, `TestRoutesMatchContract`; `db`:
  `TestAdjustmentStatusesMatchTheCheck`.
- Web: `bun test` (`status.test.ts`: every contract status has a tone and en/lo labels; `expiresAt`),
  `bun run typecheck`, `bun run lint`.
- `make sqlc`, `make openapi`, `go build ./...`, `go vet ./...`, `make lint`; `make check` at the join.
