# Plan: Age check for earning and spending (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

## Files that change
- `db/migrations/00057_user_ages.sql` (new), `db/roles.sql`, `db/queries/ledger.sql`
  (`UpsertUserAge`, `UserAge`); `make sqlc`.
- `internal/earn/lifecycle.go` (outcomes, `Age`, `DecideAge`, `AgePoints`, `AgeAdult`),
  `internal/earn/settings.go` (`RefuseUnknownAge`), `internal/earn/campaign.go` (outcomes).
- `internal/ledger/lifecycle.go` (`AgeEvent`, `prepareUserAge`, `LifecycleTx`, `EarnCheck`,
  `EarnRefusal`, `SpendRefusal`, `AgeRefusal`), `internal/ledger/service.go` (event table, the old
  `refusal` replaced by `EarnRefusal` with `MinAge: earn.AgePoints`), `internal/ledger/campaign.go`
  (`MinAge: earn.AgeAdult`), `internal/ledger/repo.go`, `internal/ledger/pgrepo/lifecycle.go`.
- `internal/platform/config/api.go` (`EARN_AGE_UNKNOWN`), `cmd/api/main.go`.
- Contracts: `contracts/events/user.age_changed.v1.schema.json` + 6 vectors,
  `contracts/http/api.openapi.json`, `docs/openapi.json`, `contracts/README.md`.
- Deploy: `docker/compose.yaml` and `k8s/uat` (`allow`), `k8s/prod` (`refuse`).
- Docs: `docs/events.md` (§4 outcomes, §6 event, campaign order), `docs/must-test.md`, `README.md`.
- Tests: `internal/earn/lifecycle_test.go`, `internal/ledger/lifecycle_test.go`,
  `internal/ledger/memlifecycle_test.go`, `internal/ledger/pgrepo/e2e_lifecycle_test.go`,
  `internal/platform/config/deletion_test.go`, contract and vocabulary tests.

## Order of work
1. Migration, grants, queries, sqlc.
2. Pure rule in `earn`; ledger event + `EarnRefusal` used by posts and campaign earns.
3. Unit tests (memrepo), HTTP integration as `points_app`, contracts, docs.

## Voucher spend (another branch)
Inside its write transaction, after `LockWallet`, call
`s.SpendRefusal(ctx, tx, userID, reward.MinAge, earn.LaoDay(now))`; a non-empty answer is the
refusal code (`user_banned`, `not_eligible`, `deletion_pending`, `under_age`, `age_unknown`).

## Risks
- The event does not take the wallet lock: a post racing an age change may use the old value
  (same trade-off as bans).
- `refuse` in production before the backfill stops all earning: deploy manifests say so.
- Departed from the spec: none.

## Proof
`make check`; `EARN_COVER_MIN=98 LEDGER_COVER_MIN=95 scripts/cover-check.sh`. Named tests:
`docs/must-test.md` "Account lifecycle (intents 0052-0054)".

## What the code does differently (integration with reviews and the streak, 2026-12-09)
Rebased onto review earning (intent 0050) and the daily streak (intent 0051), which landed below
this branch:
- `review.created` and the staff approval of a flagged review (`payFlagged`) call `EarnRefusal`
  (they called the old `refusal`, which this branch removed): reviews now get `deletion_pending`,
  `under_age`, `age_unknown` and `test_group` like posts. The approval checks the review's written
  Lao day.
- `app.opened` asks the same state (it checked only ban and eligibility, so an `age_unknown`
  user still got +5). A refused user's day is stored `refused` (no streak day, no points), also
  while paused; the switch still answers first. It calls `stateRefusal` (EarnRefusal after the
  switch step) with `Paused`, so a paused open assigns nobody to the test group (an existing
  member is still withheld), like a paused post (`TestStreakPausedAssignsNoTestGroup`).
- `EARN_AGE_UNKNOWN` defaults to `allow` (config, compose, UAT and production manifests) until the
  backend has sent `user.age_changed` for every user: the producer is not built, and `refuse`
  would refuse every earn of every user without a row. Switch-over: `ops/age-check.md`
  ([proposal] in spec.md).
- Migration `00059_lifecycle_review_streak_outcomes.sql` widens `reviews_outcome_check`,
  `streak_days_outcome_check` and `streak_days_kind` for the four outcomes; without it such a
  review or open failed the CHECK (HTTP 500).
- `db/roles.sql`: `points_admin` may read `user_ages`, `account_deletions` and insert
  `test_group_members`, because the flagged-review approval (cmd/admin) now runs `EarnRefusal`
  (`TestStaffReviewQueueEndToEnd` answered 500 without them).
- `ledger/pgrepo`: one `optDate` (the streak's nullable-date reader); the age upsert uses `date()`.
- Tests: `TestReviewLifecycleRefusals`, `TestDecideFlaggedReviewLifecycleRefusals`,
  `TestStreakLifecycleRefusals` (table), `TestHTTPReviewAgeUnknown`, `TestHTTPStreakAgeUnknown`
  (Postgres, signed HTTP, `EARN_AGE_UNKNOWN=refuse`), vocabulary tests read 00059.
