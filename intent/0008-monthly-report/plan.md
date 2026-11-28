# Plan: Monthly report (from spec.md 2026-11-24)
Status: done. Accepted by: zhang, 2026-11-24.

## Files that change
`db/migrations/00009_report_runs.sql`, `db/roles.sql`, `db/queries/report.sql`, `sqlc.yaml`,
`internal/report/{report.go,report_test.go}`, `internal/report/pgstore/{store.go,store_test.go}` (+ `reportdb`),
`internal/config/{report.go,report_test.go}`, `cmd/report/{main.go,main_test.go}`,
`internal/adminapi/{router.go,reports.go,reports_test.go,router_test.go}`, `cmd/admin/{main.go,main_test.go}`,
`internal/arch_test.go`, `internal/ledger/pgrepo/e2e_test.go`, `Dockerfile`, `docker/compose.yaml`,
`docker/.env.example`, `scripts/smoke.sh`, `ops/report.md`, `AGENTS.md`, `docs/must-test.md`.

## Order of work
1. `report.Build` tests and code. 2. Queries (D.9 on `point_entries`), migration, role, store with
integration tests as `points_report`. 3. Job. 4. Staff routes. 5. Compose, smoke, runbook.

## Risks
Departed from the plan: CSV lines follow Spec D.9 (not a per-user list); unfinished months refused
(added: a stored run is final); Tripbuddy share default 100% (Phase 1a).

## Proof
`go test ./internal/report/... ./cmd/report/ ./internal/adminapi/`, `make check`, `make smoke` (job + download + sha).
