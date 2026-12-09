# Plan: `post.deleted` take-back (from spec.md 2026-12-08)
Status: built (`feature/post-deleted`). Accepted by: <product owner>, <tech lead>, <date>; the
product owner accepts intent, spec and plan together with the code in this PR.

## Files that change
- `intent/0032-post-deleted/{intent,spec,plan}.md`.
- `db/queries/ledger.sql`: `InsertEntry` + `reverses_entry_id`; new `EarnToTakeBack` (with the
  entry's `action_day`); `WalletWithLocked` subtracts the write-off of an entry's take-back from
  its locked points → `make sqlc` (`internal/ledger/pgrepo/ledgerdb/ledger.sql.go`, generated).
- `db/queries/report.sql`: `ReportMovement` closing locked subtracts the same write-off →
  `internal/report/pgrepo/reportdb/report.sql.go` (generated).
- `db/roles.sql`: `points_admin` may read `fraud_write_offs` (the staff wallet view runs
  `WalletWithLocked`); read only.
- `internal/earn/earn.go`: `PostTakeBackRuleKey`.
- `internal/ledger/repo.go`: `NewEntry.ReversesEntryID`, `NewEntry.ReversesDay`,
  `Tx.EarnToTakeBack`, `Earned`.
- `internal/ledger/spendrule.go`: `TakeFirst(funder, day, …)` takes the (funder, day) account
  first when day is set; `shadow.go` passes `e.ReversesDay`.
- `internal/ledger/service.go`: `EventPostDeleted`, `EventResult.WrittenOff`, `eventTypes` entry.
- `internal/ledger/post_deleted.go` (new): payload, validation, apply, out-of-order decision.
- `internal/ledger/pgrepo/repo.go`: `InsertEntry` maps `ReversesEntryID`; `EarnToTakeBack`.
- `contracts/events/post.deleted.v1.schema.json`, `contracts/events/vectors/post.deleted.*.json`,
  `contracts/http/api.openapi.json` (request `oneOf`, outcome enum, `written_off`),
  `contracts/README.md`; `docs/openapi.json` (generated, `make openapi`).
- `docs/events.md` (§4–§6: `post.deleted` live), `docs/must-test.md` (new section; the "not yet
  built" clamp clause removed), `README.md` (events route and outcomes).
- Tests: `internal/ledger/post_deleted_test.go` (new), `internal/ledger/memrepo_test.go`
  (`EarnToTakeBack`, locked minus take-backs and their write-off as `WalletWithLocked`),
  `contract_test.go`, `eligibility_test.go` (enum), `accounts_test.go` and
  `funder_cover_test.go` (`TakeFirst` day), `internal/earn/earn_test.go`,
  `internal/ledger/pgrepo/e2e_postdeleted_test.go` (new), `internal/report/pgrepo/repo_test.go`
  (locked after a clamped take-back).

## Order of work
1. Queries and sqlc; port and adapter.
2. `post_deleted.go` and its registration; rule key.
3. Unit tests (table test of the rule, idempotency, out of order, shadow, rollback, rejects).
4. HTTP integration tests on Postgres (take-back, clamp + write-off once with shadow on, out of
   order).
5. Contracts, `make openapi`, docs.

## Risks
- Riskiest: the "already taken back" check. It reads both the reversing entry and the write-off
  by source, under the wallet lock, so a take-back clamped to nothing (no entry) is still found;
  `PostEntry`'s own prior-posting check stays behind it.
- `InsertEntry` now writes `reverses_entry_id` for every producer; every existing caller leaves it
  0 → NULL, as before.
- Out-of-order delete writes a `post_decisions` row with outcome `post_deleted` (column has no
  CHECK); it is not qualified, so it does not count toward the day's brackets (open question).
- The written-off part is found by the take-back key derived from the entry
  (`{source_type}:{source_id}:take_back:{user_id}:1`, Spec B.1), not by a column: a write-off has
  no entry reference (adding one needs a migration). A future take-back with another `seq` (edit)
  must extend that lookup.
- Not taken: comparing the processing time instead of `occurred_at` with `spendable_after` (a
  relay retry would wrongly keep the points); taking back only the remainder after other
  take-backs (needs the write-offs linked to entries; open question for the edit take-back);
  treating any reversed entry as fully unlocked (a partial edit take-back must leave the rest
  locked, `TestLockedPointsAgreeWithTheWalletView` u1).

## Proof
- `make check` (vet, lint, sqlc-diff, openapi-diff, tidy-check, test with Docker).
- `go test -count=1 -coverprofile=/tmp/c.out ./internal/earn ./internal/ledger &&
  scripts/cover-check.sh /tmp/c.out`.
- Named tests: `TestPostDeletedRule`, `TestPostDeletedTakesNothingTwice`,
  `TestPostDeletedBeforeCreated`, `TestPostDeletedShadowAndLocked`,
  `TestPostDeletedShadowTakesItsOwnDay`, `TestPostDeletedUnlocksWrittenOffPart`,
  `TestTakeFirstPrefersTheFunder`, `TestPostDeletedFailureRollsBack`, `TestPostDeletedRejects`,
  `TestPostDeletedVectors`, `TestHTTPPostDeletedTakesBack`,
  `TestHTTPPostDeletedClampsAndWritesOffOnce`, `TestHTTPPostDeletedBeforeCreated`,
  `TestHTTPPostDeletedUnlocksWrittenOffPart`, `TestLockedPointsAgreeWithTheWalletView`.

## Changes after review (independent review of #52)
- The written-off rest of a clamped take-back stayed locked until `spendable_after` (earn 10, staff
  −7, take-back −3 + write-off 7, staff +20 → spendable 13). Wallet view and report now subtract
  the take-back's write-off too (spec req. 10).
- Shadow: a post take-back debits the reversed entry's own (funder, day) account first (spec req.
  9), so a later day's deletion no longer takes an older day's points.
- Docs: README events route and outcomes, `must-test.md` stale clause, feed item only when an
  entry was written.
- `points_admin` gains SELECT on `fraud_write_offs`: the staff wallet view (`cmd/admin`) runs the
  same `WalletWithLocked` (found by `TestStaffApproveFlowEndToEnd`).
- After #55 (month close) merged: its earn trail replays the shadow's debit order, so it uses the
  same day-first take order (`takeOrder(funder, day)`); `CloseTrailEntries` returns the reversed
  entry's `action_day` as `reverses_day`. Proof: the `TestEarnTrail` case "a post-deleted take-back
  takes the day of the entry it reverses first, as the shadow".

## Departures from the design
- Design §6 "Reversal (post deleted)" takes "up to what is unspent" from the slice that paid
  (step 3, slices not built). Here A clamps at the balance and writes off the rest; the shadow
  takes from the entry's funder first (intent 0028 req. 5).
