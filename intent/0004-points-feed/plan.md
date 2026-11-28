# Plan: Pull feed (from spec.md 2026-11-24)
Status: done. Accepted by: zhang, 2026-11-24.

## Files that change
`db/queries/ledger.sql` (+ generated `ledgerdb`), `internal/ledger/{repo.go,feed.go,feed_test.go,memrepo_test.go}`,
`internal/ledger/pgrepo/{repo.go,feed_test.go}`, `internal/api/{router.go,feed.go,feed_test.go,api_test.go}`,
`scripts/{feed.sh,smoke.sh}`, `docs/events.md` §8, `evals/cases/0010-feed-is-read-only.json`, `AGENTS.md`.

## Order of work
1. Service tests (cursor, limit, horizon) on the in-memory repo. 2. Query + adapter + integration
test. 3. Handler tests, then handler. 4. Docs, smoke, eval.

## Risks
Horizon relies on `created_at` being set just before commit (it is: `s.now()` inside the
transaction). Not taken: logical decoding / `pg_snapshot_xmin` cursors (too much for one reader).

## Proof
`go test -short ./internal/ledger/ ./internal/api/` (TestFeed*), `go test ./internal/ledger/pgrepo/ -run TestFeed`,
`make check`.
