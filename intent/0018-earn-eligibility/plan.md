# Plan: Only users and creators earn Buddy Points (from spec.md 2026-11-27)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `db/migrations/00016_earn_eligibility.sql` (new), `db/roles.sql` (`points_app` grants),
  `db/queries/ledger.sql` (`UpsertEarnEligibility`, `UserCanEarn`); `sqlc generate` regenerates
  `ledgerdb` and adds the `EarnEligibility` model to every other sqlc package (one schema).
- `internal/ledger/service.go` (type table, `EarningEvent`, `EarnReasons`, `applyEarnEligibility`,
  `refusal`), `internal/ledger/repo.go` (`Tx.UserCanEarn`, `Tx.ApplyEarnEligibility`,
  `EarnEligibility`), `internal/ledger/pgrepo/repo.go`, `internal/earn/earn.go`
  (`OutcomeNotEligible`).
- Tests: `internal/ledger/eligibility_test.go`, `internal/ledger/contract_test.go`,
  `internal/ledger/memrepo_test.go`, `internal/ledger/pgrepo/e2e_eligibility_test.go`,
  `db/vocabulary_test.go`.
- Contracts: `contracts/events/user.earning_changed.v1.schema.json`,
  `contracts/events/vectors/user.earning_changed.*.json`, `contracts/http/api.openapi.json`
  (request schema, `EventResult.outcome` enum), `contracts/README.md`, `docs/openapi.json`
  (`make openapi`).
- Docs: `docs/events.md` (§4, §5, §6, 1a spend note), `docs/must-test.md`, `README.md`.

## Order of work
1. Migration, grants, queries, `sqlc generate`.
2. Ledger port and adapter; event table entry; eligibility check in `refusal` after the ban.
3. Unit tests on the in-memory repo; HTTP integration tests as `points_app`; concurrency test.
4. Schema, vectors, contract tests, OpenAPI, docs.

## 1a voucher spend (not built here)
The 1a voucher spend must refuse a user who may not earn, as it must refuse a banned user: inside
its write transaction, after `LockWallet`, read `Tx.UserBanned` and `Tx.UserCanEarn` and refuse
before any entry. Its intent and tests carry this requirement (`can_earn=false` → spend refused;
a newer `can_earn=true` → spend allowed).

## Risks
- The event does not take the wallet lock; a post whose read runs before the change commits still
  earns (same trade-off as bans and kill switches).
- The `EventResult.outcome` enum is new in the OpenAPI contract; `TestEventOutcomeEnumMatchesConstants`
  keeps it in step with the Go constants.
- Departed from the spec: none.

## Proof
`go vet ./...`, `sqlc diff`, `go mod tidy -diff`, `make openapi-diff`,
`CI=1 go test -race -count=1 ./...`. Named tests: `docs/must-test.md` "Earn eligibility
(intent 0018)".
