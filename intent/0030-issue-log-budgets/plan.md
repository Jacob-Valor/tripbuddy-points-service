# Plan: Issue log, budgets, reserve, campaigns and reclass (from spec.md 2026-12-08)
Status: PR a built; PR b next (stacked on a). Accepted by: <product owner>, <tech lead>, <date>.

## Files that change
PR a (`feature/c-issue-log` → develop), as built:
- `intent/0030-issue-log-budgets/{intent,spec,plan}.md`.
- `db/migrations/00024_issue_log.sql`: budget rows of `point_accounts` (reserve + 7), table
  `account_balances` (one row per account, CHECK ≥ 0), table `issue_log` (kind/shape CHECKs,
  second person, withdrawn/expired, decided) with trigger `issue_log_guard` (no DELETE/TRUNCATE;
  UPDATE only pending → decision). `db/roles.sql`: `points_admin` gets the two tables and INSERT
  on `point_accounts`.
- `db/queries/issue.sql` → `internal/issue/pgrepo/issuedb` (`sqlc.yaml`).
- `internal/ledger/accounts.go`: the seven category budget names (`CategoryBudgets`).
- `internal/issue/issue.go` (new module): kinds, statuses, `Prepare`, `Service`
  (`Request`, `Approve`, `Reject`, `Get`, `List`, `Accounts`, expiry), `Deltas`.
  `internal/issue/pgrepo/repo.go`, `internal/issue/handler/staff.go`.
- `internal/server/staff/router.go` (routes `/issues…`, `/accounts`), `cmd/admin/main.go` (wiring).
- `contracts/http/admin.openapi.json` (+ `docs/openapi.json`, `web/src/lib/api/generated/admin.ts`
  regenerated), `internal/arch_test.go` (module, adapter, edges), `ARCHITECTURE.md`.
- Tests: `internal/issue/issue_test.go`, `internal/issue/pgrepo/repo_test.go`,
  `internal/server/staff/issues_test.go`, `contract_test.go` (enums), `db/vocabulary_test.go`,
  `internal/ledger/pgrepo/e2e_test.go` (`noAccessTables`).

PR b (`feature/c-budget-slices` → PR a): see below once built.

## Order of work
1. PR a: migration, grants, queries, module, routes, contract, tests.
2. PR b: slices migration (spread the PR a balances), ledger slice rules and shadow draw,
   campaigns, reconcile, tests.

## Risks
- Riskiest (PR b): the draw runs in A's earn transaction; a database error there rolls A's earn
  back. A shortfall never errors (gap row), and the switch is the rollback.
- Lock order: staff moves lock accounts in account-id order (`Deltas`), so two reclasses between
  the same budgets cannot deadlock; an earn holds the wallet and funder accounts before one slice.
- Departures from the design: routes are `/issues` (plural, like `/adjustments`) instead of
  `/issue`; the design's `approved_by` is `decided_by` of an approved row (one column for every
  decision, as `adjustment_requests`), with the CHECK on approved and rejected rows; PR a keeps
  one `account_balances` row per account, PR b splits it into slices; the reserve is sliced like
  the other budgets (design: unsliced) so every account has one shape.
- Review fixes (PR a): only a purchase (`issue`) adds a sponsor account; a refund naming an
  unknown one is refused 422 (the FK, mapped to `issue.ErrUnknownAccount`), no row added. CHECK
  `issue_log_lak`: a sponsor row's `lak_paid` = |amount| × [12] (tied to `LAKPerSponsorPoint` by
  the vocabulary test), 0 otherwise. The list's `status` filter is checked against the statuses (422).
- Migration order (owner decision): 00022 (#46) → 00023 (#53) → 00024 issue log (this PR, #54)
  → 00025 slices (#57) → 00026 (#55). Merge after #46 and #53.
- Not taken: auto-applying small issues without a second person (every issue creates value);
  storing budget moves in `point_entries` (no user is involved and `user_id` is required there).

## Proof
`make check`; `TestPrepare`, `TestApprovalByTheRequesterIsRefused`, `TestMovesNeverGoBelowZero`,
`TestRejectWithdrawAndExpire`, `TestReadsExpireStaleRequests`, `TestRefundOfAnUnknownSponsorIsRefused`, `TestDeltasAreInAccountOrderAndAddUp`;
on Postgres `TestSponsorPurchaseNeedsASecondPerson` (requester refused by the service and the
CHECK; four concurrent approvals move once), `TestRefundNeverBelowZero`, `TestReserveTopupsRaceToZero`,
`TestIssueLogIsAppendOnly`, `TestListAndExpireOnPostgres`, `TestRefundOfAnUnknownSponsorOnPostgres` (also the LAK CHECK); `TestIssueRoutes`, `TestEnumsMatchGo`,
`TestRoutesMatchContract`, `TestIssueLogVocabularyMatchesTheMigration`, `TestEveryTableHasRuntimeGrants`,
`TestForbiddenEdges`, `TestMigrationsDownAndUpAgain`.
