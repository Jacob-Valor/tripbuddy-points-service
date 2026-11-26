# Plan: Inbound payload retention and the history index (from spec.md 2026-11-26)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `db/migrations/00011_inbound_retention_history_index.sql` (new).
- `db/queries/ledger.sql` (`PruneInboundPayloads`), `internal/ledger/pgrepo/ledgerdb` (sqlc).
- `internal/ledger/retention.go` (port and batch loop), `internal/ledger/pgrepo/repo.go`.
- `internal/config/migrate.go` (`LoadRetention`), `internal/platform/pgutil/pgutil.go` (`Retention`).
- `cmd/retention/main.go` (new), `Dockerfile`, `docker/compose.yaml`, `k8s/{uat,prod}/manifests.yaml`.
- Docs: `ops/retention.md`, `README.md`, `AGENTS.md`, `k8s/README.md`, `docs/must-test.md`.

## Order of work
1. Check what reads `inbound_events.payload`: only the insert. Dedupe (`GetInboundEvent`) reads
   `result, payload_sha256`; `post_decisions` and the views never read it. Nothing to fix.
2. Migration, query, `make sqlc`.
3. Ledger loop, adapter, config, command, pool profile.
4. CronJob, compose, image, runbook, env lists.
5. Tests.

## Risks
- Pruning rows another transaction holds: `SKIP LOCKED` skips them; the next day's run gets them.
- The batch update uses `event_id = ANY (ARRAY(subquery))`: with `IN (subquery)` Postgres 17 seq-scanned the whole table per batch (158 ms at 2 M rows); the array form uses the primary key (31 ms).
- The partial index makes the prune update non-HOT (the predicate names `payload`); that cost is
  paid once per row.
- Not taken: deleting old rows (an old duplicate would pay twice); one big UPDATE (long locks).
- No `EXPLAIN` test for `UserEntries`: the repo has no plan-assertion pattern, and the planner's
  choice on a small test table proves little.

## Proof
- `internal/ledger/pgrepo`: `TestPruneInboundPayloadsOnlyOldInBatches`,
  `TestDuplicateAfterPruneReplaysStoredResult`, `TestRetentionMigrationDownRefusesPrunedPayloads`,
  `TestMigrationsDownAndUpAgain`.
- `cmd/retention`: `TestRetention`, `TestUsageErrors`. `internal/config`: `TestLoadRetention`.
  `internal/ledger`: `TestPruneInboundPayloadsLoopsUntilShortBatch`.
- `go build ./...`, `go vet ./...`, `make sqlc-diff`, `make lint`.
