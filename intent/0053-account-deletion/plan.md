# Plan: Account deletion with a 30-day grace (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

## Files that change
- `db/migrations/00058_deletion_test_group.sql` (with intent 0054), `db/roles.sql`,
  `db/queries/ledger.sql`; `make sqlc`.
- `internal/earn/lifecycle.go` (`OutcomeDeletionPending`), `internal/earn/campaign.go`.
- `internal/ledger/lifecycle.go` (`AccountDeletion`, `prepareAccountDeletion`, refusal in
  `EarnRefusal` / `SpendRefusal`), `internal/ledger/deletion.go` (new), `internal/ledger/service.go`
  (event table), `internal/ledger/pgrepo/lifecycle.go`.
- `cmd/deletion/main.go` (new), `internal/platform/config/migrate.go` (`LoadDeletion`),
  `internal/platform/pgutil/pgutil.go` (`Deletion`).
- Deploy: `Dockerfile`, `docker/compose.yaml` (`deletion` tool), `k8s/uat/manifests.yaml`
  (CronJob, dry run), `k8s/README.md`, `.github/workflows/ci.yml` (step name).
- Contracts: `user.deletion_requested.v1` / `user.deletion_cancelled.v1` schemas + vectors,
  `contracts/http/api.openapi.json`, `docs/openapi.json`, `contracts/README.md`.
- Docs: `ops/deletion.md` (new), `docs/events.md`, `docs/must-test.md`, `README.md`, `ARCHITECTURE.md`.
- Tests: `internal/ledger/deletion_test.go`, `internal/ledger/lifecycle_test.go`,
  `internal/ledger/pgrepo/e2e_lifecycle_test.go`, `cmd/deletion/main_test.go`,
  `internal/platform/config/deletion_test.go`, `internal/platform/pgutil/pgutil_test.go`.

## Order of work
1. Migration, queries, sqlc. 2. Events and the refusal. 3. `Deleter` + `cmd/deletion` modelled on
`cmd/expire`. 4. Tests (memrepo, Postgres job test with the shadow on, HTTP). 5. Deploy and docs.

## Voucher branch hook
After the grace, cancel open vouchers of users with `account_deletions.pending` and
`requested_at < ledger.DeletionCutoff(now, 30 days)`: add a query in the voucher module (or run it
inside `Deleter.forfeitOne`'s transaction once vouchers exist) so the refund and the forfeit do not
race.

## Risks
- A cancel racing the job: the job re-reads the request under the wallet lock; a cancel that
  commits after the forfeit is too late (adjustment).
- The pull feed shows the forfeit as `points.expired` (`source_type` `deletion`); a distinct
  `points.forfeited` is a contract change deferred to the backend lead ([proposal] in spec.md).
- Departed from the spec: none.

## Proof
`make check`; `go test ./cmd/deletion/` (`TestDeletion`: dry run, apply, re-run, funder accounts,
both reconciles clean). Named tests: `docs/must-test.md` "Account lifecycle (intents 0052-0054)".

## What the code does differently (integration with reviews and the streak, 2026-12-09)
`EarnRefusal` now also refuses reviews (event and flagged approval) and streak opens; migration
00059 widens the review and streak outcome CHECKs. Details: `intent/0052-age-check/plan.md`.
