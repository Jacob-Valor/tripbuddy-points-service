# Plan: Funder accounts, step 2 (from spec.md 2026-12-07)
Status: built (PR A pure rules; PR B shadow, stacked on A). Accepted by: <product owner>, <tech lead>, <date>.

## Files that change
PR A (`feature/funder-accounts-rules`):
- `intent/0028-funder-accounts/{intent,spec,plan}.md`.
- `internal/ledger/accounts.go` (keys, `Move`, `ValidateMoves`), `spendrule.go` (`RuleVersion`,
  `Order`, `Spend`, `Take`, `DrawMoves`), `slices.go` (`HomeSlice`, `PickSlice`).
- `internal/ledger/accounts_test.go` (table tests).

PR B (`feature/funder-accounts-shadow`, stacked on A), as built:
- `db/migrations/00021_funder_accounts.sql`: `point_accounts` (four end accounts seeded),
  `funder_accounts`, `funder_shadow_gaps`; kill switch key grammar + seeded row
  `ledger.funder_shadow` off (with its `kill_switch_changes` line). `db/roles.sql`: `points_app`
  and `points_admin` read/write `funder_accounts`, append `funder_shadow_gaps`; `points_app` reads
  `point_accounts`.
- `db/queries/ledger.sql` (`LockFunderAccounts`, `CreditFunderAccount`, `DebitFunderAccount`,
  `InsertFunderShadowGap`, `FunderMismatches`, `FunderShadowGaps`) → `make sqlc`.
- `internal/killswitch/killswitch.go` (grammar), `db/vocabulary_test.go` (reads 00021).
- `internal/ledger/shadow.go` (new): `ShadowSwitchKey`, `ShadowRule` (= v1), `FunderTx`,
  `ShadowGap`, `OpeningDay`, `applyShadow` (reads the switch itself through `FunderTx.ShadowOn`,
  in the transaction after the wallet lock). `spendrule.go`: `TakeFirst` (entry's funder first).
  `post.go` (new): `Service.PostEntry`, the one-entry posting step for the producers to come
  (spend, take-back, expiry, refund): wallet lock, prior posting by rule_key (`Tx.PriorPosting`),
  take-back clamp with its `fraud_write_offs` row (`Tx.InsertWriteOff`), insert, wallet, shadow.
  `repo.go`: `AdjustmentTx` embeds `FunderTx`; `Tx` gains `PriorPosting`, `InsertWriteOff`;
  `Reader` gains `FunderMismatches`, `ShadowGaps`. `service.go` (`applyPost`) and `adjust.go`:
  call the shadow after A's wallet update; the earn kill switches stay read before the
  transaction. Queries `ShadowSwitchOn`, `EntryByRuleKey`, `WriteOffBySource`, `InsertWriteOff`.
  `reconcile.go`:
  `FunderMismatch`, `FunderSummary`, `ShadowOn`, `ReconcileFunders`.
- `internal/ledger/pgrepo/repo.go` (the port), `cmd/reconcile/main.go` (switch, funder check).
- `ops/kill-switches.md`, `ops/reconcile.md`.
- Tests: `internal/ledger/shadow_test.go`, `memrepo_test.go`; `internal/ledger/pgrepo/funder_test.go`;
  `cmd/reconcile/main_test.go`.

## Order of work
1. PR A: pure rules and tests.
2. PR B: migration, grants, queries, sqlc; switch key; port and pgrepo; shadow writer; reconcile;
   integration tests.

## Risks
- Riskiest: the shadow runs inside A's transaction, so a database error there rolls back A's
  write. Mismatches it can foresee never error: a debit the accounts cannot cover takes what
  exists and records a `short` gap (shadow behind A); a spend of points the shadow still holds
  locked takes them anyway and records a `locked` gap. Rollback is the switch.
- Shortfall handling (decided here): A's amount is never changed or refused by the shadow;
  `funder_shadow_gaps` keeps the entry id, reason and missing points; reconcile fails on the
  resulting sum mismatch and logs the gaps.
- First touch opens one `tripbuddy` account with the wallet balance before the entry, spendable,
  on `OpeningDay` 2000-01-01 (no earn uses it, so a same-day earn's 7-day lock never spreads over
  the old balance). Exact for today's data (every existing point is TripBuddy-funded); no
  separate backfill job.
- The switch is read in the transaction after the wallet lock (review fix): a pool read inside an
  open adjustment transaction needed a second connection, and a write that read "off" before the
  switch turned on could land after another write opened the user's accounts, leaving them short
  for good. Costs one indexed read per write.
- Debits other than spends take the entry's own funder first (owner decision in review, design §6).
- `PostEntry` writes the take-back write-off itself and finds it again on retry, so a take-back
  clamped to nothing (no entry) is still idempotent (review fix).
- Switch off then on: users written while off disagree; the schema owner clears `funder_accounts`
  before turning it on again (`ops/kill-switches.md`). Reconcile checks only while the switch is on.
  Follow-up fix: the runbook alone did not hold, since staff with `bp.kill_switch` could turn it on
  from the dashboard. Migration 00022 adds a trigger on `kill_switches` that refuses off → on for
  `ledger.funder_shadow` while `funder_accounts` has any row (check_violation, constraint
  `kill_switches_funder_shadow_stale`); the killswitch adapter answers it as 409
  `SHADOW_ACCOUNTS_STALE` on both PUT routes. Saving it on while already on, and turning it off,
  are never refused. In the database so the signed route and a manual UPDATE are held to it too.
- Follow-up fix: the old wallet import (`Migrator.Apply`, intent 0025) wrote the wallet without
  the shadow; it now calls `applyShadow` like every other wallet write.
- Follow-up fix: `cmd/reconcile` read the switch from the pool before `ReconcileFunders` opened
  its snapshot. The switch is now read in the snapshot (`Reader.ShadowOn`), and
  `FunderSummary.Skipped` says it was off; `ledger.ShadowOn(Switches)` is gone.
- Known limit, kept: one `spendable_after` per (user, funder, Lao day), the latest lock winning, so
  a second credit on one day re-locks that day's earlier points until the newest lock ends. Spends
  in that window are `locked` gaps (logged, never refused). Step 3, when these accounts become the
  truth, needs per-lock rows or an exact lock amount before it relies on them.
- Not fixable here: `00021` Down disables the audit trigger and deletes every
  `ledger.funder_shadow` change row; a committed migration is never edited. Do not run that Down
  where the switch has been changed.
- Migration number 00021 assumes PR #37 (00019) and PR #39 (00020) merge first; renumber if not.
- Departures from the first plan: a third table (`funder_shadow_gaps`) for the shortfall record;
  `PostEntry` added so spend/take-back/expiry have the shadow path ready and tested before their
  producers exist (today only post earns and staff adjustments write entries); the DB does not
  refuse `:` in `funder_accounts.user_id` (keys are not stored as text, and a CHECK there could fail
  A's write).
- Departures / follow-ups: the old-wallet import (`Migrator.Apply`, PR #37) wrote its entry
  without the shadow, so with the switch on an already-shadowed user ended with funder accounts
  below the wallet (reconcile exit 1). It now calls `applyShadow` with the balance before its
  entry, after the wallet update, like `ApplyAdjustment`; proof `TestWalletImportMovesFunderShadow`,
  `TestWalletImportShadowOffWritesNothing`.
- Not taken: a separate shadow transaction (could commit A without shadow; drift with no record);
  stamping `rule_version` on `point_entries` (step 3); savepoints around the shadow (hides real
  bugs); per-entry lock rows (one `spendable_after` per day keeps the table small).

## Proof
`make check`; `TestAccountKeysRoundTrip`, `TestMoveValidate`, `TestSpendRuleSponsorFirstSplit`,
`TestSpendRuleOrders`, `TestSpendRuleLockedAndInsufficient`, `TestTakeClampsAtZero`,
`TestPickSlice`; PR B: `TestShadowSpendOfLockedPointsIsLoggedNotRefused`,
`TestShadowOffTouchesNoFunderAccount`, `TestFunderShadowOffWritesNothing`, `TestFunderShadowMoves`
(TripBuddy + sponsor earn, sponsor-first spend, retry pays nothing twice, take-back clamp),
`TestFunderShadowOpensAndRecordsShortfall`, `TestFunderShadowOpeningIsNotLockedBySameDayEarn`,
`TestTakeBackRetryWritesOffOnce`, `TestShadowTakeBackTakesItsOwnFunderFirst`,
`TestTakeFirstPrefersTheFunder`, `cmd/reconcile` `TestReconcile` (funder check only while
on), `TestEveryTableHasRuntimeGrants`, `TestKillSwitchKeyGrammarMatchesTheCheck`,
`TestMigrationsDownAndUpAgain`; follow-up: `TestFunderShadowReenableGuard` (killswitch adapter, as
points_app and points_admin), `TestMigratorApplyMovesFunderAccounts`, `TestReconcileFundersSkipsWhileOff`.
