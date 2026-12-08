# Plan: End-account slices (from spec.md 2026-12-08)
Status: built on `feature/c-end-slices` (stacked on `feature/c-integration`, migrations up to 00026
there; 00022 is #46, not merged). Accepted by: <product owner>, <tech lead>, <date>.

## Before the code starts
Must be on `develop` first, in the owner's merge order: #46 (00022) → #53 (intent 0033, 00023
`entry_moves`) → #54 (00024 issue log) → #57 (intent 0030, 00025 `account_slices`) → #55 (00026
`period_closes`). This work needs #53 and #57; #55 only for the migration number. #52 (`post.deleted`)
and #60 (`cmd/expire`) are producers that will exercise end slices but are not required. Branch
`feature/c-end-slices` from `develop` after those merge; one PR, `Intent:
intent/0036-end-account-slices`.

## Files that change
- `db/migrations/00027_end_account_slices.sql` (new; 00028 if intent 0037's migration merges
  first): end slice rows seeded from `entry_moves` (spec req. 2), `end_slice_gaps` + append-only
  trigger function `end_slice_gaps_append_only`, `v_account_mismatch` redefined without end
  accounts, `v_end_account_mismatch`; full Down.
- `db/roles.sql`: grants of spec "Design".
- `db/queries/ledger.sql`: `CreditEndSlice`, `DebitEndSliceIfHeld`, `LockEndSlices`,
  `DebitEndSlice`, `InsertEndSliceGap`, `EndAccountMismatches`, `EndSliceGaps` → `make sqlc`
  (`ledgerdb`; other packages' `models.go` gain `EndSliceGap`).
- `internal/ledger/slices.go`: `TakeEnd` (home slice whole, else `TakeSlices` clamped, returns the
  missing part).
- `internal/ledger/shadow.go`: `EndChange`, `applyEndSlice` (after `InsertEntryMoves` in
  `applyShadow`), `EndSliceGap`; `FunderTx` gains the five slice/gap methods.
- `internal/ledger/repo.go` (`Reader.EndAccountMismatches`, `EndSliceGaps`),
  `internal/ledger/reconcile.go` (`EndMismatch`, `ReconcileEndAccounts`, part of the summary `OK`).
- `internal/ledger/pgrepo/repo.go`: implements the port (adjustment transactions get it through
  `ledger/pgrepo.WithTx`, so `adjust/pgrepo` needs no change).
- `cmd/reconcile/main.go`: logs `end account mismatch` and end gaps; exit 1 joined with the others.
- `ops/kill-switches.md`: restart SQL adds `UPDATE account_slices SET balance = 0 WHERE account_id
  LIKE 'end:%'` and the `end_slice_gaps` TRUNCATE (trigger disabled for the one statement), in the
  same transaction; "Deploying migration 00027" (switch off, migrate, roll out, restart SQL, on).
  `ops/reconcile.md`: the new finding and what to check. `docs/must-test.md`: end slice lines.
- Tests (below). No contract, OpenAPI, web or env change.

## Order of work
1. Pure: `EndChange`, `TakeEnd` and their table tests.
2. Migration, grants, queries, `make sqlc`; vocabulary and grant tests pass.
3. Port + pgrepo; `applyEndSlice` in the shadow; memrepo implementation for the unit tests.
4. Reconcile check and `cmd/reconcile`; runbooks.
5. Postgres tests, concurrency test, `make check`.

## Switch gating
`ledger.funder_shadow` only (seeded off, migration 00021): on = end slices move with every entry's
moves; off = nothing read or written. No new kill-switch key, so no migration redefines the key
CHECK. Rollback: switch off; the slices stay as they were and reconcile still holds.

## Risks
- Riskiest: the end slice write runs inside A's transaction; a database error there (grant, CHECK)
  rolls back A's write. Everything a CHECK tests is built by construction (a debit is clamped
  before the UPDATE; the account comes from `debitEnd`/`creditSource`). Rollback is the switch.
- Hot slice: a single very active user always hits one slice; harmless (their wallet lock already
  serialises them). A short home slice locks all 16 (see spec "Areas of concern").
- Seeding from moves is exact only when no move lands during the migration: the deploy step turns
  the switch off first (spec req. 10); seeded off in every environment today.
- Restart: forgetting one of the three resets fails reconcile loudly. `TestReconcile` runs the
  runbook SQL.
- Departures from the design: end slices are chosen by user (`HomeSlice(user_id)`), not "picked"
  with skip-empty like budgets: an end account only fills from users and a credit never fails, so
  picking is only needed for debits, where the user's own slice is the one that holds their points.
  The gap table mirrors `funder_shadow_gaps` and `budget_draws` (shadow never refuses A).
- Not taken: one row per end account (the lock contention this intent exists to avoid); a slice
  column on `entry_moves` (altering a committed append-only table for a per-slice check nobody
  reads; the per-account identity is what M5 needs); slicing by entry id (a refund could not find
  the user's points without a lookup).

## Tests to add (money rule 2 and 3 proof)
- `internal/ledger`: `TestEndChangeOneAccountPerEntry` (spend, expiry, take-back, refund, lifted ban;
  two end accounts → error), `TestTakeEndHomeSliceFirst`, `TestTakeEndNeverBelowZero` (2,000 seeded
  random cases: no slice < 0, taken + missing = need: **rule 2**), `TestShadowSpendCreditsOneEndSlice`
  (20 / 480 spend → `end:redeemed` home slice +500), `TestShadowRefundTakesHomeSliceThenFullest`,
  `TestShadowRefundOfPreShadowSpendIsAGap` (A's refund unchanged, gap = missing),
  `TestShadowRetryMovesNoEndSliceTwice` (same `rule_key` twice: one slice change, no second gap:
  **rule 3**), `TestShadowOffTouchesNoEndSlice`, `TestReconcileEndAccounts`.
- `internal/ledger/pgrepo` (as `points_app`): `TestEndSlicesOnPostgres` (spend, expiry via
  `PostEntry`, take-back, refund; slices = moves + gaps), `TestEndSlicesNeverBelowZeroOnPostgres`
  (a direct UPDATE below 0 is refused by the CHECK; concurrent refunds of 32 users race one short
  account: no slice < 0, gaps add up), `TestEndSlicesSpreadConcurrentSpends` (64 users, 16 slices:
  totals exact, no deadlock), `TestEndSliceGapsAreAppendOnly`, `TestEndSlicesSeededFromMoves`
  (migration down to 00026, moves written, up: slices = spread of the net),
  `TestEveryTableHasRuntimeGrants`.
- `internal/adjust/pgrepo` (as `points_admin`): `TestApprovedDebitMovesEndSlice`.
- `cmd/reconcile`: `TestReconcile` (end mismatch exits 1 with the switch on or off; restart SQL
  resets all three), `db`: `TestMigrationsDownAndUpAgain`.

## Proof
`make check` (paste output); the tests above by name; `go run ./cmd/reconcile` against the compose
stack with the switch on after `scripts/send-event.sh` and a staff debit (exit 0).

## As built (departures from the plan above)
- Migration is **00027** as planned. The seed is exact also when the stored moves took more out of
  an end account than they put in (a refund of a spend made before the shadow): the spec only said
  "spread the net". Such an account is seeded at 0 and its shortfall becomes `end_slice_gaps` rows
  of its earliest moves out (entry order, each at most what that entry took out, `created_at` = the
  entry's), so `v_end_account_mismatch` is empty right after the migration.
- `applyEndSlice` runs after `InsertEntryMoves` on both paths; on the credit path it runs after
  `drawBudget`, so the lock order stays wallet → funder accounts → budget slice → end slice (no
  entry does both today: an earn never reaches an end account).
- Reconcile: `EndSummary` is its own summary (`OK`, `Mismatches`, `Gaps`) with its own exit error
  `errEndMismatch` ("end accounts disagree with their moves"), joined with the others in
  `cmd/reconcile` and run whatever the switch says; the plan's "part of the summary `OK`" read as
  that.
- "Lifted ban / lifted take-back": the `point_entries_amount_sign_by_type` CHECK (00003) allows no
  positive take_back or expiry entry, so today only a refund (from `end:redeemed`) moves out of an
  end account. The code and the unit tests handle any end account; the Postgres tests use refunds.
- `CreditEndSlice` and `DebitEndSlice` are `:exec`: the 16 rows of each end account are created by
  00027, no runtime role deletes `account_slices` rows and no code inserts end slice rows, so a
  missing row cannot occur; if it ever did, reconcile reports the account rather than the shadow
  refusing A's write. `points_admin` keeps the INSERT on `account_slices` it already had (00025,
  a new sponsor account's slices); `points_app` gets none.
- **No home-slice fast path for debits** (review of #65): spec req. 6 took the home slice with a
  conditional `UPDATE … AND balance >= amount` first and locked all 16 only when that failed. Under
  READ COMMITTED a conditional UPDATE whose re-check fails after waiting on a concurrent writer
  keeps the row locked, so the debit then held its home slice while locking 0→15 and two refunds on
  different home slices could deadlock (40P01 → 503 refusing A's refund). Every move out of an end
  account now locks all 16 slices of the account in slice order first (`LockEndSlices`), then takes
  the home slice when it holds all of it, else the fullest (`TakeEnd`, unchanged). The query
  `DebitEndSliceIfHeld` is gone. A credit still locks only its home slice and nothing after it, so
  it never waits while holding an end slice. Cost: refunds of one end account run one at a time
  (refunds are rare; spends, expiries and take-backs still spread over 16 slices).
  `TestEndSliceRefundsDoNotDeadlock` (16 racers per round, half the home slices holding the refund,
  20 rounds) fails on the old fast path with `SERVICE_BUSY` and passes now.
- Extra test: `TestEndSliceFailureRollsTheEntryBack` (a failing slice or gap write rolls back A's
  entry: one transaction per write). `TestReconcile` also checks a partial state (a gap with its
  slice) and that the restart SQL leaves both TRUNCATE triggers on. `ARCHITECTURE.md` lists the new
  table and view under `ledger`.
- Not run: `go run ./cmd/reconcile` against the compose stack with the switch on (no `docker/.env`
  on the build machine). The same path is covered on Postgres by `TestEndSlicesOnPostgres`
  (points_app), `TestApprovedDebitMovesEndSlice` (points_admin) and `cmd/reconcile` `TestReconcile`.
