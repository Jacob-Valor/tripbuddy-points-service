# Plan: Adjustments (from spec.md 2026-11-24)
Status: done. Accepted by: zhang, 2026-11-24.

## Files that change
`db/migrations/00007_adjustments.sql`, `00008_audit_log.sql`, `db/roles.sql`, `db/queries/{adjust,audit}.sql`, `sqlc.yaml`,
`internal/ledger/{adjust.go,adjust_test.go}`, `internal/ledger/pgrepo/repo.go` (WithTx),
`internal/adjust/{adjust.go,adjust_test.go}`, `internal/adjust/pgrepo/{repo.go,repo_test.go}` (+ `adjustdb`),
`internal/audit/{audit.go,audit_test.go}`, `internal/audit/pgrepo/repo.go` (+ `auditdb`), `internal/arch_test.go`,
`evals/cases/0011-*`, `0012-*`, `docs/must-test.md`, `AGENTS.md`.

## Order of work
1. Ledger `ApplyAdjustment` (memrepo tests). 2. Migrations, roles. 3. `adjust` service (in-memory tests).
4. Adapters + integration tests as `points_admin`. 5. Arch rules, evals, docs.

## Risks
Departed from the plan: the ledger entry is posted by `ledger.Service.ApplyAdjustment(ctx, tx, a)` with
`tx` a three-method `ledger.AdjustmentTx`; `adjust/pgrepo` composes it with its own rows in one pgx
transaction (`ledger/pgrepo.WithTx`), not in `cmd/`.
Fixed after the first commit (re-reading Spec §6): the threshold is "above" [1,000] and also
applies to the 24 h sum per user and the Lao-day sum per requester (`adjust.Tx.Totals`, advisory
locks); approved entries carry `approval_id` (needed by the P1 monitor rule). Requester ids are
per-run in the concurrency test because daily sums persist in the shared test database.

## Proof
`go test ./internal/ledger/ ./internal/adjust/... ./internal/audit/...`, `make check`.
