# Plan: Month close and earn trail (from spec.md 2026-12-08)
Status: built (PR `feature/c-month-close`). Accepted by: <product owner>, <tech lead>, <date>.

## Files that change
- `intent/0031-month-close-earn-trail/{intent,spec,plan}.md`.
- `db/migrations/00026_period_closes.sql`; `db/roles.sql` (points_report SELECT, INSERT).
- `db/queries/ledger.sql` (six close queries) → `make sqlc` (`ledgerdb`; every package's
  `models.go` gains `PeriodClose`).
- `internal/ledger/trail.go` (new), `internal/ledger/close.go` (new), `internal/ledger/spendrule.go`
  (`compare`, `takeOrder` extracted), `internal/ledger/shadow.go` (`funderOf` extracted).
- `internal/ledger/pgrepo/close.go` (new).
- `internal/platform/config/close.go` (new), `report.go` (`parseMonth` shared).
- `cmd/close/main.go` (new).
- `Dockerfile` (`/close`), `k8s/uat/manifests.yaml` (CronJob `points-close`),
  `k8s/README.md`, `docker/compose.yaml` (`close`), `ops/close.md` (new), `ARCHITECTURE.md`,
  `README.md`.
- Tests: `internal/ledger/trail_test.go`, `internal/ledger/close_test.go`,
  `internal/platform/config/close_test.go`, `cmd/close/main_test.go`; `noAccessTables` in
  `internal/ledger/pgrepo/e2e_test.go`.

## Order of work
1. Trail (pure) and its table tests.
2. Close rules with an in-memory store; chain recipe checked against `sha256sum`.
3. Migration, grants, queries, sqlc, adapter.
4. `cmd/close`, config, integration tests as `points_report`.
5. Image, CronJob, compose, runbook, docs.

## Risks
- Riskiest: the close's `users:*` lines come from a replay, not from `funder_accounts`. Chosen because
  the stored accounts are caches with no history: a snapshot taken at 02:30 on the 1st would already
  hold the 1st's activity and could never be verified later. The replay is deterministic from
  append-only rows, so verify can recompute it at any time.
- `wallets:total` is the ledger sum at the month end, not `sum(wallets.balance)` at run time (same
  reason; reconcile keeps them equal).
- Users are paged through `wallets` (A writes a wallet row with every entry); a user with entries but
  no wallet makes the funder lines short of the totals and the close refuses (exit 1), never stores a
  wrong close.
- Review fixes: months close with no gap (a skipped month could otherwise never be closed), and the
  stored chain is re-checked before a new month is appended, so a rewritten earlier month fails the
  scheduled job, not only a verify run. Proof `TestCloseRefusesAGapThenClosesTheMissedMonth`,
  `TestCloseChecksTheStoredChainBeforeAppending`.
- Concurrency: the CronJob forbids overlap; two runs by hand still serialise on the advisory lock,
  and the second verifies.
- Migration number 00026 (owner decision: #46 takes 00022, so the C migrations shift by one). Merge
  after #46, #53, #54, #57; order 00022 (#46) → 00023 (#53) → 00024 (#54) → 00025 (#57) → 00026 (#55).
- Departure: `k8s/prod/manifests.yaml` is not changed (AGENTS.md: agents never touch production
  unless the lead asks in writing). Production CronJob: for the lead to add to k8s/prod after UAT runs a close; the PR body
  carries the exact snippet (same as uat).
- Not taken: a new database role (one more secret for one table); hashing the whole month as one
  text (a per-row chain names the changed row); storing the trail (no reader yet; it is recomputed).
- Departure from the assignment text: no `point_accounts` lines yet, because those accounts have no
  balances until account slices land; the account CHECK already accepts their keys.

## Proof
`make check`; `TestEarnTrail` (v1 and v2 order, partial earns, oldest entry first, take-back own
funder first, short, locked, refund), `TestEarnTrailRefusesBadInput`, `TestCloseStoresChainedLines`,
`TestCloseTwiceVerifiesAndNeverRewrites`, `TestCloseChainsAfterThePreviousMonthAndInOrder`, `TestCloseRefusesAGapThenClosesTheMissedMonth`,
`TestCloseChecksTheStoredChainBeforeAppending`,
`TestCloseRefusesAnUnfinishedMonth`, `TestVerifyDetectsTampering`,
`TestChainHashIsTheDocumentedRecipe`, `TestCloseRefusesWhenFunderAccountsDisagreeWithWallets`,
`TestCloseReplaysEveryPageOfUsers`, `TestCloseErrors`, `TestLoadClose`; integration (`cmd/close`, as
`points_report`): `TestCloseTwiceIsIdempotentAndHashStable`, `TestVerifyDetectsATamperedClosing`,
`TestCloseRefusesAnUnfinishedMonth`, `TestReportRoleCannotRewriteAClose`;
`TestEveryTableHasRuntimeGrants`, `TestMigrationsDownAndUpAgain`; `scripts/cover-check.sh`.
