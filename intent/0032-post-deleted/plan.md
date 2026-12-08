# Plan: `post.deleted` take-back (from spec.md 2026-12-08)
Status: built (`feature/post-deleted`). Accepted by: <product owner>, <tech lead>, <date>; the
product owner accepts intent, spec and plan together with the code in this PR.

## Files that change
- `intent/0032-post-deleted/{intent,spec,plan}.md`.
- `db/queries/ledger.sql`: `InsertEntry` + `reverses_entry_id`; new `EarnToTakeBack` → `make sqlc`
  (`internal/ledger/pgrepo/ledgerdb/ledger.sql.go`, generated).
- `internal/earn/earn.go`: `PostTakeBackRuleKey`.
- `internal/ledger/repo.go`: `NewEntry.ReversesEntryID`, `Tx.EarnToTakeBack`, `Earned`.
- `internal/ledger/service.go`: `EventPostDeleted`, `EventResult.WrittenOff`, `eventTypes` entry.
- `internal/ledger/post_deleted.go` (new): payload, validation, apply, out-of-order decision.
- `internal/ledger/pgrepo/repo.go`: `InsertEntry` maps `ReversesEntryID`; `EarnToTakeBack`.
- `contracts/events/post.deleted.v1.schema.json`, `contracts/events/vectors/post.deleted.*.json`,
  `contracts/http/api.openapi.json` (request `oneOf`, outcome enum, `written_off`),
  `contracts/README.md`; `docs/openapi.json` (generated, `make openapi`).
- `docs/events.md` (§4–§6: `post.deleted` live), `docs/must-test.md` (new section).
- Tests: `internal/ledger/post_deleted_test.go` (new), `internal/ledger/memrepo_test.go`
  (`EarnToTakeBack`, locked minus take-backs as `WalletWithLocked`), `contract_test.go`,
  `eligibility_test.go` (enum), `internal/earn/earn_test.go`,
  `internal/ledger/pgrepo/e2e_postdeleted_test.go` (new).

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
- Not taken: comparing the processing time instead of `occurred_at` with `spendable_after` (a
  relay retry would wrongly keep the points); taking back only the remainder after other
  take-backs (needs the write-offs linked to entries; open question for the edit take-back).

## Proof
- `make check` (vet, lint, sqlc-diff, openapi-diff, tidy-check, test with Docker).
- `go test -count=1 -coverprofile=/tmp/c.out ./internal/earn ./internal/ledger &&
  scripts/cover-check.sh /tmp/c.out`.
- Named tests: `TestPostDeletedRule`, `TestPostDeletedTakesNothingTwice`,
  `TestPostDeletedBeforeCreated`, `TestPostDeletedShadowAndLocked`,
  `TestPostDeletedFailureRollsBack`, `TestPostDeletedRejects`, `TestPostDeletedVectors`,
  `TestHTTPPostDeletedTakesBack`, `TestHTTPPostDeletedClampsAndWritesOffOnce`,
  `TestHTTPPostDeletedBeforeCreated`.

## Departures from the design
- Design §6 "Reversal (post deleted)" takes "up to what is unspent" from the slice that paid
  (step 3, slices not built). Here A clamps at the balance and writes off the rest; the shadow
  takes from the entry's funder first (intent 0028 req. 5).
