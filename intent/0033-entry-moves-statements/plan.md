# Plan: Entry moves and sponsor statements (from spec.md 2026-12-08)
Status: PR-a built; PR-b next (stacked on PR-a). Accepted by: <product owner>, <tech lead>, <date>.

## Files that change
PR-a (`feature/c-entry-moves` → develop), as built:
- `intent/0033-entry-moves-statements/{intent,spec,plan}.md`.
- `db/migrations/00023_entry_moves.sql`: `entry_moves`, CHECKs, index `(funder, created_at)`
  `INCLUDE (amount, from_account, to_account)` (statements sum from the index; review of #56),
  append-only trigger (UPDATE, DELETE, TRUNCATE). `db/roles.sql`: `points_app` SELECT, INSERT;
  `points_admin` INSERT only (adjustments; its SELECT for statements comes with PR-b).
- `db/queries/ledger.sql`: `InsertEntryMove`, `MoveMismatches` → `make sqlc` (`ledgerdb`; the other
  packages' `models.go` gain the `EntryMove` model).
- `internal/ledger/shadow.go`: `EntryMove`, `FunderTx.InsertEntryMoves`, `OpeningBudget`;
  `applyShadow` builds and stores the moves (`userAccount`, `creditSource`, `debitEnd`,
  `debitMoves`, which goes through `drawMoves`, the body of `DrawMoves` with an account
  constructor, so the shadow keeps accepting any user id). `spendrule.go`: `RuleVersion.Valid`
  (exported), `drawMoves`. `reconcile.go`: `MoveMismatch`, `FunderSummary.MoveMismatches` (part of
  `OK`). `repo.go`: `Reader.MoveMismatches`.
- `internal/ledger/pgrepo/repo.go`: `InsertEntryMoves` (refuses a version that is not `Valid`),
  `MoveMismatches`.
- `cmd/reconcile/main.go`: logs `funder account moves mismatch`, exit 1 through `errFunderMismatch`.
- `ops/reconcile.md`, `ops/kill-switches.md` (restart clears both tables, SQL given; deploying 00023
  while the switch is on: off, migrate and roll out, restart SQL, on), `docs/must-test.md`.
- Tests: `internal/ledger/moves_test.go`, `memrepo_test.go`, `funder_cover_test.go`,
  `shadow_test.go`; `internal/ledger/pgrepo/moves_test.go`, `funder_test.go`;
  `internal/adjust/pgrepo/repo_test.go`; `cmd/reconcile/main_test.go`.

PR-b (`feature/c-sponsor-statements` → PR-a):
- `db/queries/report.sql` `SponsorStatement` → `make sqlc` (`reportdb`).
- `internal/report/statement.go` (statement type, port, `Service.SponsorStatement`, month check),
  `internal/report/pgrepo/repo.go`, `internal/report/handler/staff.go`, `internal/server/staff`
  route behind `bp.report`; `cmd/admin` wiring if needed.
- `contracts/http/admin.openapi.json` → `make openapi` (`docs/openapi.json`); `web` types.
- Tests: statement numbers for a known ledger including the Lao-midnight boundary (Postgres),
  unfinished month refused, permission denied without `bp.report`.

## Order of work
1. PR-a: migration, grants, queries, sqlc; port and pgrepo; shadow writes moves; reconcile; tests.
2. PR-b: query and module; route and contract; web types; tests.
3. Merge after #46 (migration 00022; owner decision: teammate PRs first, so this intent moved from
   0029 to 0033 and its migration from 00022 to 00023). Migration order 00022 (#46) → 00023 (#53) →
   00024 (#54) → 00025 (#57) → 00026 (#55).

## Risks
- Riskiest: the moves run inside A's transaction; a database error there (CHECK, grant) rolls back
  A's write. Everything a CHECK tests is built by construction (account keys from fixed parts, amount
  from draws > 0, rule_version only on spends); the user id is not validated so a `:` never fails.
  Rollback is the switch.
- Moves are per funder account key (`user:{u}:{funder}`), not per Lao day: a debit spread over
  several days of one funder is one move. The reconcile check is therefore per (user, funder); the
  day split is covered only by the wallet check. Chosen because the design's key has no day.
- The opening balance has no category; it comes from `budget:opening` (a budget key no category
  uses). Departure from the design, which does not name the opening's source.
- Departure: budget accounts by name, shared with intent 0030 (#54/#57 seed and draw them): a
  TripBuddy credit comes from `CategoryBudget(category)` (daily → habit, create → content, visit →
  visits, play → games); the block in `accounts.go` is copied verbatim from
  `feature/c-budget-slices` so the later merge is identical text. Category admin (staff credits, the
  wallet import) has no earn budget and comes from `budget:system`: owner question (intent.md).
- A shadow restart (switch off, then on) needs the moves cleared with the funder accounts, or
  reconcile reports every reopened user (the reopening move would count twice). The trigger refuses
  TRUNCATE for every role, so the runbook disables it for one statement as the schema owner;
  `TestReconcile` runs that SQL.
- Departures from the design: the moves sit in their own table `entry_moves` instead of new columns
  on `point_entries` (A's table stays unaltered; one entry may need several moves, e.g. a 20 / 480
  spend); `funder` names the user side's funder; `created_at` copies the entry's so statements and
  A's monthly report cut months at the same instant.
- Not taken: one move per Lao-day draw (the key has no day; more rows, no reader); validating user
  keys with `UserAccount` (could fail A's write); a move for a short gap (nothing moved).
- Review of #53: if `ledger.funder_shadow` is on when 00023 is applied, every user with funder
  accounts but no moves fails reconcile; the deploy step (switch off first, restart SQL after the
  rollout) is in `ops/kill-switches.md`. `debitMoves` no longer duplicates `DrawMoves`.

## Proof
`make check`; `TestShadowMovesEarnSponsorSpend` (20 / 480, rule_version 1, retry writes none),
`TestShadowMoveAccounts`, `TestShadowOpeningMove`, `TestShadowShortDebitWritesNoMove`,
`TestShadowMovesAcceptAnyUserID`,
`TestReconcileFindsAccountsThatDisagreeWithMoves`, `TestPostEntryFailureRollsBackEverything`,
`TestShadowOffTouchesNoFunderAccount` (`internal/ledger`); `TestEntryMovesOnPostgres`,
`TestEntryMovesAreAppendOnlyAndChecked`, `TestFunderShadowOffWritesNothing`,
`TestWalletImportMovesFunderShadow`, `TestWalletImportShadowOffWritesNothing`,
`TestEveryTableHasRuntimeGrants` (`internal/ledger/pgrepo`); `TestApprovedAdjustmentMovesInShadow`
(`internal/adjust/pgrepo`, as `points_admin`); `TestReconcile` (`cmd/reconcile`, moves check and the
restart runbook); `TestMigrationsDownAndUpAgain` (`db`).
