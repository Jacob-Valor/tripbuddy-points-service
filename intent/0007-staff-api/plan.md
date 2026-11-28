# Plan: Staff API (from spec.md 2026-11-24)
Status: done. Accepted by: zhang, 2026-11-24.

## Files that change
`internal/adminapi/{router.go,handlers.go,router_test.go}`, `internal/platform/httpx/{middleware.go,middleware_test.go}`
(request log, panic recovery, 404/405 moved out of `internal/api`), `internal/api/router.go`,
`internal/ledger/{feed.go,repo.go,feed_test.go,memrepo_test.go}` (`UserEntries`), `db/queries/ledger.sql`,
`internal/ledger/pgrepo/{repo.go,feed_test.go}`, `internal/config/{admin.go,admin_test.go}`,
`cmd/admin/{main.go,main_test.go}`, `internal/arch_test.go`, `Dockerfile`, `docker/compose.yaml`,
`docker/.env.example`, `Makefile`, `scripts/smoke.sh`, `AGENTS.md`, `README.md`, `docs/must-test.md`.

## Order of work
1. `UserEntries`. 2. Shared middleware to httpx. 3. adminapi tests, then router. 4. Config. 5. `cmd/admin`
with an end-to-end test (Postgres as points_admin, real EdDSA tokens). 6. Compose, smoke.

## Risks
Departed from the plan: approve takes no reason (the request's reason is audited); `/me` added for the
dashboard; alerts are read-only here (ack stays in Telegram).

## Proof
`go test ./internal/adminapi/ ./cmd/admin/ ./internal/config/`, `make check`, `make smoke` (staff flow).
