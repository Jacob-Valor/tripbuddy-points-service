# Plan: Creator Points API (from spec.md 2026-11-26)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `db/migrations/00015_creator_points.sql` (new; 00013 is user_status, 00014 the 1a money tables), `db/roles.sql` (grants), `db/queries/creator_points.sql`
  (new), `sqlc.yaml`; `make sqlc` also adds the three models to every other sqlc package (one schema).
- `internal/creatorpoints/` (rules, ports: `creatorpoints.go`, `overview.go`, `posts.go`, `cashout.go`),
  `internal/creatorpoints/pgrepo/` (adapter + `creatorpointsdb`).
- `internal/api/creator_points.go` (handlers, `CreatorPoints` interface), `router.go` (`Deps.Creator`,
  `/api/v1/creator/points` group behind `requireUser`).
- `internal/platform/apperr` + `httpx/errors.go`: `Unavailable` kind, 503 without `Retry-After`.
- `internal/config/api.go`: `CREATOR_LAK_PER_POINT` [10], `CREATOR_MIN_CASH_OUT_POINTS` [5000],
  `CREATOR_PAYOUT_DAYS_MIN/MAX` [1/3], `CREATOR_VIEW_POINTS_PER_1000` [100], `CREATOR_CLICK_POINTS` [2],
  `CREATOR_MIN_WATCH_SECONDS` [10]; `cmd/api/main.go` wires the service with the kill switch repo.
- `internal/arch_test.go`: adapter list and forbidden edges for the new area.
- `contracts/http/api.openapi.json`, `docs/openapi.json` (`make openapi`), `contracts/README.md`.
- `scripts/seed-creator-points.sh` (new, dev only), `scripts/README.md`, `README.md`, `AGENTS.md`.
- Tests: `internal/creatorpoints/creatorpoints_test.go`, `creatorpoints/pgrepo/e2e_test.go`,
  `internal/config/api_test.go`, `internal/platform/httpx/errors_test.go`.

## Order of work
1. Migration, roles, queries, `make sqlc`.
2. Rules and adapter; kill switch through a narrow `Switches` port (the killswitch repo satisfies it).
3. Routes, config, wiring; contract and `make openapi`.
4. Tests, seed script, docs.

## Risks
- Overspending: every cash-out takes the user's advisory lock, then reads the balance, then writes the
  debit and the request in the same transaction; `TestCashOutConcurrentNeverOverspends` fires 20 at once.
- Replay: the first request is stored with its `remaining_points`, so a repeat returns it unchanged;
  a repeat with other `points` still returns the first request (contract rule 3).
- Pause is checked before the lock, so a paused service also refuses a replay.
- Built from `fix/internal-signing` (there is no local or remote `develop` branch in this clone);
  rebase onto `develop` when it exists.
- Not done, see intent.md: the earn writer, post metadata, watch time, view sources, click targets,
  audience, follower counts, the staff status path and refunds, the outbox row, `CREATOR_NOT_APPROVED`.
- Departed from the spec: none.

## Proof
- `internal/creatorpoints`: `TestPeriods`, `TestChangePctAndRatio`.
- `internal/creatorpoints/pgrepo` (Postgres, API as `points_app`): `TestOverviewAvailablePendingActivity`,
  `TestOverviewRangeTotalsAndDeltas`, `TestCashOutRefusals`, `TestCashOutIdempotentReplay`,
  `TestCashOutConcurrentNeverOverspends`, `TestCashOutPausedBySwitch`, `TestCreatorRoutesNeedAnAccessToken`,
  `TestPostsAndInsights`, `TestRuntimeRoleOnlyAppends`.
- `internal/api`: `TestRoutesMatchContract`; `internal/ledger/pgrepo`: `TestEveryTableHasRuntimeGrants`;
  `internal`: `TestForbiddenEdges`; `internal/config`, `internal/platform/httpx`.
- `go vet ./...`, `make sqlc-diff`, `make openapi-diff`, `go test -race` of the touched packages.
- Run against a local API: seed, overview, cash-out 5,000, replay, overview again (README, "Creator Points").
