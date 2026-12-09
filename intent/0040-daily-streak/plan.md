# Plan: Daily streak, Day 7 bonus and free freeze (from spec.md 2026-12-09)
Status: built (`feature/streak`). Accepted by: <product owner>, <tech lead>, <date>; the product
owner accepts intent, spec and plan together with the code in this PR.

## Files that change
- `intent/0040-daily-streak/{intent,spec,plan}.md`.
- `db/migrations/00033_streak_days.sql` (new); `db/roles.sql` (`points_app` SELECT, INSERT on
  `streak_days`).
- `db/queries/ledger.sql`: `StreakState`, `InsertStreakDay`, `StreakReminderCandidates` → `make
  sqlc` (generated `ledgerdb` and every package's `models.go`).
- `internal/earn/streak.go` (new), `internal/earn/settings.go` (`Settings.Streak`, defaults 5 / 20
  / 7 / 3 s / 2).
- `internal/ledger/streak.go` (new), `internal/ledger/service.go` (`eventTypes`, `EventResult`
  `streak_day`, `freezes_used`, `day7`), `internal/ledger/repo.go` (`StreakTx`, two `Repo` reads).
- `internal/ledger/pgrepo/streak.go` (new).
- `internal/ledger/handler/streak.go` (new), `internal/ledger/handler/wallet.go` and
  `internal/server/public/router.go` (`Ledger` interface, two routes).
- `contracts/events/app.opened.v1.schema.json` + `vectors/app.opened.*.json` (5),
  `contracts/http/api.openapi.json`, `docs/openapi.json` (`make openapi`), `contracts/README.md`.
- `docs/events.md` (§4, §5, §6 `app.opened`, §8b reminders), `docs/must-test.md`,
  `ops/kill-switches.md` (`earn.rule.streak`, `earn.category.daily` live), `README.md`,
  `ARCHITECTURE.md`.
- Tests: `internal/earn/streak_test.go`, `internal/ledger/streak_test.go`,
  `internal/ledger/memstreak_test.go` + `memrepo_test.go` (rollback of `streak_days`),
  `internal/ledger/eligibility_test.go` (enum), `internal/server/public/api_test.go` (fake),
  `internal/ledger/pgrepo/e2e_streak_test.go`, `db/vocabulary_test.go`.

## Order of work
1. Migration, grants, queries, sqlc.
2. Pure rule and its table tests.
3. Ledger apply, ports, adapter; unit tests on the in-memory repo.
4. Routes, HTTP integration tests on Postgres.
5. Contracts, `make openapi`, docs.

## Risks
- Riskiest: the streak state is read under the wallet lock (`EnsureWallet` + `FOR UPDATE`, as
  posts) and written as rows in the same transaction, so two opens of one user are serialised; the
  unique (user, lao_day) and (user, version) keys are the database's backstop.
- `LockWallet` creates a wallet row on any counted open, also when nothing is paid (as posts).
- The reminder query scans the last [8] days of `streak_days` per page (index on `lao_day`); fine
  at launch volumes, revisit at 100k daily users.
- Late deliveries: an open for a day before the last decided day is `stale_day` (cannot rewrite
  history); a delivery late by a day can break a run it would have kept — the backend relay should
  not lag by a day.
- Not taken: a mutable per-user state row (append-only rows give history and the wheel's Day 7
  marks); paying the Day 7 bonus on a saved 7th day; using processing time as the day (a relay retry
  would move the day).

## Proof
- `make check` (vet, lint, sqlc-diff, openapi-diff, tidy-check, test with Docker).
- `EARN_COVER_MIN=98 LEDGER_COVER_MIN=95 scripts/cover-check.sh` (earn 100 %, ledger 95.6 %).
- Named tests: `TestStreakAdvance`, `TestStreakStatus`, `TestStreakPoints`, `TestCountedOpen`,
  `TestStreakKeysAndWeeks` (`internal/earn`); `TestStreakFirstOpenPaysFiveOncePerLaoDay`,
  `TestStreakWeekWithDay7`, `TestStreakFreezes`, `TestStreakRefusals`,
  `TestStreakNotCountedAndStaleDay`, `TestStreakDailyCap`, `TestStreakDuplicateEventReplays`,
  `TestStreakFailureRollsBack`, `TestStreakRejects`, `TestStreakView`, `TestStreakReminders`,
  `TestAppOpenedVectors`, `TestAppOpenedSchemaMatchesPayload` (`internal/ledger`);
  `TestHTTPStreakWeekFreezeAndReminder`, `TestHTTPStreakRefusesAndRejects`,
  `TestStreakDaysAreAppendOnly` (`internal/ledger/pgrepo`); `TestStreakVocabularyMatchesTheMigration`
  (`db`); `TestRoutesMatchContract` (`internal/server/public`).
