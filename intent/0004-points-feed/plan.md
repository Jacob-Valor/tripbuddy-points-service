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

## Departures (2026-11-29, fix/feed-ordering-and-coverage)
- The horizon filtered rows (`created_at < before` in SQL), so a page could serve a later id with
  an older `created_at` and move the cursor past a younger lower id for good (`created_at` is taken
  before the insert, ids at the insert, and two replicas have two clocks). Now `EntriesAfter` reads
  by id only and `Feed` cuts the page at the first row inside the horizon
  (`TestFeedStopsAtFirstFreshRow`). The horizon is read before the snapshot, so a slow read cannot
  let in rows younger than the ones still committing (`TestFeedHorizonIsTakenBeforeTheRead`).
- Each API/admin session also gets `transaction_timeout` (10 s), so the whole write transaction,
  not just one statement, ends inside `FeedHorizon` (`TestAPIProfileBoundsTransaction`).

## Proof
`go test -short ./internal/ledger/ ./internal/api/` (TestFeed*), `go test ./internal/ledger/pgrepo/ -run TestFeed`,
`make check`.
