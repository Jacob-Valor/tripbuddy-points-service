# Plan: Consume user.banned / user.unbanned and freeze a banned user's earning (from spec.md 2026-11-26)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `db/migrations/00013_user_status.sql` (new), `db/roles.sql` (`points_app` grants),
  `db/queries/ledger.sql` (`UpsertUserStatus`, `UserBanned`); `make sqlc` regenerates `ledgerdb`
  and adds the `UserStatus` model to every other sqlc package (one schema).
- `internal/ledger/service.go` (type table, `UserEvent`, `applyUserStatus`, `refusal`),
  `internal/ledger/repo.go` (`Tx.UserBanned`, `Tx.ApplyUserStatus`, `UserStatus`),
  `internal/ledger/pgrepo/repo.go`, `internal/earn/earn.go` (`OutcomeUserBanned`).
- Tests: `internal/ledger/userstatus_test.go`, `internal/ledger/contract_test.go`,
  `internal/ledger/memrepo_test.go`, `internal/ledger/pgrepo/e2e_userstatus_test.go`.
- Contracts: `contracts/events/user.banned.v1.schema.json`, `user.unbanned.v1.schema.json`,
  `contracts/events/vectors/user.*.json`, `contracts/http/api.openapi.json`, `contracts/README.md`,
  `docs/openapi.json` (`make openapi`).
- Docs: `docs/events.md` (§4 outcomes, §5, §6 both types live, 1a redeem note), `docs/must-test.md`,
  `README.md`.

## Order of work
1. Migration, grants, queries, `make sqlc`.
2. Ledger port and adapter; `HandleEvent` dispatch table; `applyUserStatus`; ban check in
   `applyPost` after `paused`.
3. Unit tests on the in-memory repo; HTTP integration tests as `points_app`; concurrency test.
4. Schemas, vectors, contract tests, OpenAPI, docs.

## 1a voucher redeem (not built here)
The 1a voucher redeem (spend) must refuse a banned user: inside its write transaction, after
`LockWallet`, read `Tx.UserBanned` and refuse before any entry. Its intent and tests carry this
requirement (a ban → redeem refused; unban with a higher version → redeem allowed).

## Risks
- The ban does not take the wallet lock, so a post (or later a redeem) whose status read runs before
  the ban commits completes; reading the status after the wallet lock keeps that window to one
  transaction. Locking the wallet in the ban would close it but create wallet rows for users who
  never earned; not taken (same trade-off as kill switches).
- `HandleEvent` now validates the type's data before hashing the body and reading the kill switches
  (switches only for `post.created`); every existing rejection keeps its code.
- The upsert runs under READ COMMITTED: a concurrent higher version waits on the row lock and the
  `WHERE` is re-checked against the committed row, so the highest version wins whatever the commit
  order (`TestConcurrentUserEventsKeepHighestVersion`).
- Departed from the spec: none.

## Proof
`go build ./...`, `go vet ./...`, `make lint`, `make sqlc-diff`, `make openapi-diff`, `go test` on
`internal/ledger/...`, `internal/api`, `internal/earn`, `db`, `cmd/api` with Postgres, then
`make check`. Named tests: `docs/must-test.md` "User bans (intent 0017)".
