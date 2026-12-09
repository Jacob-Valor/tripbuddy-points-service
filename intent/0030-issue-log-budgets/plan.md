# Plan: Issue log, budgets, reserve, campaigns and reclass (from spec.md 2026-12-08)
Status: built (PR a issue log; PR b slices, draws, campaigns, stacked on a). Accepted by: <product owner>, <tech lead>, <date>.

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

PR b (`feature/c-budget-slices` → PR a), as built:
- `db/migrations/00025_account_slices.sql`: `account_slices` (16 per budget and sponsor account,
  CHECK ≥ 0) filled by spreading PR a's balances, `account_balances` dropped and recreated as the
  view of slice sums; `budget_draws` (entry_id PK, slice or null for a gap; append-only trigger);
  view `v_account_mismatch`; `campaigns` (one active per sponsor account, partial unique index);
  `campaign_refunds` (the refund requests an end made).
  `db/roles.sql`: `points_app` reads/updates slices, appends draws, reads the view; `points_admin`
  slices and campaigns, reads the balance view.
- `db/queries/issue.sql` (slice credit/debit/lock, campaigns), `db/queries/ledger.sql`
  (`BudgetSlices`, `DrawBudgetSlice`, `InsertBudgetDraw`, `AccountMismatches`, `BudgetGaps`) → `make sqlc`.
- `internal/ledger/slices.go`: `Spread`, `TakeSlices` (fullest first), `ErrSlicesShort`;
  `accounts.go`: `CategoryBudget` (create → content, daily → habit, visit → visits, play → games);
  `shadow.go`: `FunderTx` gains `BudgetSlices`, `DrawSlice`, `InsertBudgetDraw`; `drawBudget`
  after the funder credit of an earn; `repo.go`/`reconcile.go`: `AccountMismatches`, `BudgetGaps`,
  `ReconcileAccounts`. `internal/ledger/pgrepo/repo.go` implements them.
- `internal/issue/campaign.go` (`CreateCampaign`, `EndCampaign`, `Campaigns`, `CampaignTx`);
  `issue.go` (`Tx` embeds `CampaignTx`, `Repo.Campaigns`); `pgrepo/repo.go` (credits and debits on
  slices, campaigns); `handler/staff.go` and `internal/server/staff/router.go`
  (`GET/POST /campaigns`, `POST /campaigns/{id}/end`, `bp.adjust` to write).
- `cmd/reconcile/main.go`: account check on every run (exit 1 on a mismatch, gaps logged).
- `contracts/http/admin.openapi.json` (+ generated), `ARCHITECTURE.md`, `ops/reconcile.md`,
  `ops/kill-switches.md`.
- Tests: `internal/ledger/budget_test.go`, `memrepo_test.go`; `internal/ledger/pgrepo/budget_test.go`;
  `internal/issue/campaign_test.go`, `issue_test.go`; `internal/issue/pgrepo/repo_test.go`;
  `internal/server/staff/issues_test.go`, `contract_test.go`; `cmd/reconcile/main_test.go`;
  `db/vocabulary_test.go`; `internal/ledger/pgrepo/e2e_test.go` (`noAccessTables`).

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
- PR b departures: entry moves (intent 0033, `entry_moves`, migration 00023) are on develop since
  #53, but earn draws are recorded in their own append-only `budget_draws` (one row per earn, the
  slice or null) instead of being inferred from `entry_moves` or from `point_entries`
  category/funded_by: a move names the budget, not the slice, and the restart runbook clears the
  moves, while category/funded_by would break after a switch off/on, when earns in between drew
  nothing. For a gap, `entry_moves` still records `budget:<category>` → user although no slice
  paid, so the moves and the slices do not agree per budget account, and nothing checks
  `entry_moves` against the slices; reconcile checks the slices against the approved issue log
  and `budget_draws` through `v_account_mismatch`. The account
  check runs on every reconcile, not only while the switch is on: with it off nothing draws, so
  the slices must equal the issue log. A draw reads the 16 slices unlocked and updates one with a
  conditional UPDATE (re-picks up to 16 times if another earn emptied it), so earns never wait on
  all slices; staff moves lock all 16 of an account. End accounts are not sliced yet (spend
  producers are not built). A campaign's end refund is pending requests (a second person
  approves each); one active campaign per sponsor account makes them exactly its unused points.
- Review fixes (PR b): an end with more than `MaxAmount` unused points splits the refund into
  requests of at most 10,000,000 (`RefundChunks`), all linked in the new table `campaign_refunds`
  (`Campaign.refund_ids`, `Ended.refunds`; replaces `campaigns.refund_id`), so every campaign can
  end. `CreateCampaign` is refused (409 `REFUND_PENDING`) while a refund of the sponsor account is
  pending (stale ones are expired first), so a refund sized on the balance never competes with a
  new campaign. `cmd/reconcile` runs every check (wallets, accounts, funder accounts while on) and
  returns them joined: one run reports all failures, still exit 1. After #53 the funder check
  reads the switch inside its own snapshot (`ReconcileFunders`, `Skipped`), so `run` no longer
  reads it separately.
- Lock waits: a staff approval that moves points out of an account locks all 16 of its slices
  until it commits; an earn drawing a slice of that budget waits on that row, at most the pool's
  `lock_timeout`, then fails as a retryable 503 (`pgutil.Busy`) and the backend's outbox retries
  it. Approvals are rare and short; earns never lock more than one slice.
- Not taken: auto-applying small issues without a second person (every issue creates value);
  storing budget moves in `point_entries` (no user is involved and `user_id` is required there).

## Proof
`make check`; `TestPrepare`, `TestApprovalByTheRequesterIsRefused`, `TestMovesNeverGoBelowZero`,
`TestRejectWithdrawAndExpire`, `TestReadsExpireStaleRequests`, `TestRefundOfAnUnknownSponsorIsRefused`, `TestDeltasAreInAccountOrderAndAddUp`;
on Postgres `TestSponsorPurchaseNeedsASecondPerson` (requester refused by the service and the
CHECK; four concurrent approvals move once), `TestRefundNeverBelowZero`, `TestReserveTopupsRaceToZero`,
`TestIssueLogIsAppendOnly`, `TestListAndExpireOnPostgres`, `TestRefundOfAnUnknownSponsorOnPostgres` (also the LAK CHECK); `TestIssueRoutes`, `TestEnumsMatchGo`,
`TestRoutesMatchContract`, `TestIssueLogVocabularyMatchesTheMigration`, `TestEveryTableHasRuntimeGrants`,
`TestForbiddenEdges`, `TestMigrationsDownAndUpAgain`. PR b: `TestSpreadEvensOutTheSlices`,
`TestTakeSlicesNeverBelowZero` (2,000 seeded cases), `TestCategoryBudget`, `TestEarnDrawsOneBudgetSlice`,
`TestEmptyBudgetIsAGapNotARefusal`, `TestDrawPicksAgainWhenAnotherEarnTookTheSlice`,
`TestOnlyTripBuddyEarnsDrawWhileTheSwitchIsOn`, `TestDrawFailureRollsTheEarnBack`,
`TestReconcileAccounts`, `TestCreateCampaignChecks`, `TestCampaignEndSplitsARefundAboveTheCap`,
`TestCampaignEndAboveTheCapOnPostgres`, `TestNoCampaignWhileARefundIsPending`, `TestCampaignEndRefundsExactlyTheUnusedPoints`
(unit and on Postgres); on Postgres as points_app `TestEarnDrawsOneBudgetSliceOnPostgres`,
`TestEmptyBudgetIsAGapOnPostgres`, `TestShadowOffDrawsNothingOnPostgres`,
`TestSlicesAndDrawsHoldTheMoneyRules`, `TestApprovedMovesKeepTheSlicesEven`; `cmd/reconcile`
`TestReconcile` (account mismatch exits 1, switch on or off); `TestCampaignRoutes`,
`TestCampaignStatusesMatchTheCheck`.
