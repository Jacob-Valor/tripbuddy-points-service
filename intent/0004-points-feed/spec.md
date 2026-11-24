# Spec: Pull feed (from intent.md 2026-11-24)
Status: accepted. Skills applied: none.

## Requirements
1. `GET /internal/v1/feed?after&limit`, HMAC with `EVENTS_SECRET`; unsigned or wrong secret → 401 `INVALID_SIGNATURE`.
2. Returns entries with id > `after`, ascending, at most `limit` ([100] default, [500] max); bad values → 422 `VALIDATION_ERROR`.
3. Entries newer than [15 s] are hidden, so ids committed out of order are never skipped.
4. Item `type` is the event name (`points.earned`, …); `next_after` = last id or `after`.

## Design
Query `EntriesAfter` in `db/queries/ledger.sql` (read in a REPEATABLE READ snapshot);
`ledger.Service.Feed`; handler `internal/api/feed.go`; contract `docs/events.md` §8.

## Money and security check
No writes. Exposes user ids and amounts to the backend only (internal route, HMAC). Query is not
signed: a captured signature can re-read other pages within the 5-minute window; data is the
backend's own.

## Areas of concern
`created_at` is taken after the wallet lock (no lock wait before commit) and the horizon exceeds the
pool `statement_timeout` (10 s; `TestFeedHorizonExceedsStatementTimeout`). Raised from 2 s after the
final review (I1): a writer waiting on a hot wallet got an old `created_at`. Owner: points lead.

## Open questions carried from intent.md
None.
