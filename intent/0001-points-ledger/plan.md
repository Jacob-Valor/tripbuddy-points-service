# Plan: Buddy Point ledger and first earn path (from spec.md 2026-11-23)
Status: built; merged to develop in #6 (2026-11-28). Written by the author after the code (zhang,
2026-11-23) to describe it. Accepted by: pending product owner and tech lead (money change).

> Process exception: written after the code, to describe it (see `docs/lessons.md`).

## Files that change
Updated after 0003 (paths only).
- `db/migrations/00001_ledger.sql` — tables, append-only trigger, indexes.
- `db/migrations/00002_post_decisions.sql` — per-day post count in its own table.
- `db/migrations/00003_entry_sign_payload_hash.sql` — amount sign CHECK, event payload hash.
- `db/roles.sql` — `points_app` runtime role (ops script, run after `make migrate`).
- `db/queries/ledger.sql` → `internal/ledger/pgrepo/ledgerdb/` (sqlc, generated).
- `db/embed.go` — migrations embedded for `cmd/migrate`.
- `internal/earn/` — `Settings`, `Default`, `LaoDay`, `DecidePost` (pure rules).
- `internal/ledger/` — `Service.HandleEvent`, `Service.Wallet`, `Repo`/`Tx` ports, business errors.
- `internal/ledger/pgrepo/` — pgx + sqlc implementation of the ports; pool limits and retryable
  errors (`lock_timeout`, `statement_timeout`) in `internal/platform/pgutil/` since 0003.
- `internal/platform/authn/` — JWT and event HMAC verification.
- `internal/platform/httpx/` — envelope, request id, error mapping.
- `internal/api/` — `router.go`, `events.go`, `wallet.go`: chi router and handlers for the three routes.
- `internal/config/` — `api.go` (API env), `migrate.go` (migration URL).
- `cmd/api`, `cmd/migrate` — composition only.
- `internal/arch_test.go` — keeps `internal/earn` and `internal/ledger` free of HTTP/SQL imports
  (since 0003: the forbidden-edge table).
- `Makefile`, `.golangci.yml`, CI, `docs/events.md`.

## Order of work
1. Migration + queries + sqlc.
2. `internal/earn` with table tests.
3. `internal/ledger` service and `pgrepo`, integration tests on testcontainers Postgres.
4. Auth helpers and envelope, unit tests.
5. Router/handlers, HTTP integration tests (signed event → wallet).
6. `cmd/*`, Makefile, CI, docs.

## Risks
- Riskiest step: 3 — concurrency of same-user posts. Mitigated by locking the wallet row before
  counting the day; tested with 20 concurrent posts and concurrent deliveries of one event_id.
  Lock waits are bounded (`lock_timeout` 5 s, `statement_timeout` 10 s) and surface as a retryable
  503 `SERVICE_BUSY`.
- Two event ids for one post: `rule_key` uniqueness plus the `post_decisions` "already decided" check.
- Late delivery: lock window and `last_activity_at` run from write time; `action_day` from
  `occurred_at` (Spec B.1/B.2).
- Options not taken: an advisory lock per user (wallet row lock is enough and visible); storing
  settings in a table (not needed until an admin edits them); a Go-side outbox poller (Python owns
  the outbox, Go stays push-only).

## Proof
`make check` green, plus the tests listed in `docs/must-test.md`.
