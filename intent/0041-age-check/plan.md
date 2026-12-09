# Plan: Age check for earning and spending (from spec.md 2026-12-09)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `db/migrations/00034_user_ages.sql` (new), `db/roles.sql`, `db/queries/ledger.sql`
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
`docs/must-test.md` "Account lifecycle (intents 0041-0043)".
