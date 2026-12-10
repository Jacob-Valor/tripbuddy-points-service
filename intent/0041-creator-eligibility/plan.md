# Plan: creator eligibility, step 0b creator cash (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

## Files that change
- `db/migrations/00029_creator_eligibility.sql`: `creators`, `creator_eligibility` exactly as the
  spec's Design (CHECKs, index `creator_eligibility_in_force`), append-only triggers with
  `money_append_only()` (00014). Down drops both tables.
- `db/roles.sql`: the spec's grants. `points_app`: SELECT, INSERT on `creator_eligibility`; on
  `creators` SELECT, `INSERT (user_id, updated_at)`, `UPDATE (version, payout_ready,
  payout_ready_first_at, updated_at)`. `points_admin`: SELECT on both, `INSERT (user_id,
  updated_at)` and `UPDATE (updated_at)` on `creators`.
- `db/queries/creator.sql` → sqlc package `creatordb` (`internal/creator/pgrepo/creatordb`):
  `EnsureCreator`, `LockCreator`, `InsertSnapshot` (`:execrows`, `ON CONFLICT (user_id, version) DO
  NOTHING`), `ApplyCreator` (`LEAST` keeps `payout_ready_first_at` earliest), `EarlierPayoutReady`,
  `GetCreator`, `SnapshotInForce`, `LatestSnapshot`, `CreatorHistory`, `ListCreators`.
- `internal/creator` (pure, imports no module): `Snapshot`, `Target`, `Validate` (req. 1-2, returns
  `*Invalid`), `EligibleOn` (req. 7), `Deadline` (req. 19), `Bases`, and `Staff` (list filter
  check, limit rule, `Today()` = Lao date of now in the zone the caller passes; `List` and `Get`
  take that day) with its `Repo` port.
- `internal/creator/pgrepo`: `Tx` with `EnsureCreator` / `LockCreator` (for 0042-0046, `WithTx`),
  `Events` (`EventsIn(tx, launchDay, loc)`) implementing the ledger port, `Repo` for the staff reads.
- `internal/creator/handler`: `GET /api/v1/admin/creators` and `/{user_id}` (req. 11-12).
- `internal/ledger`: event type `creator.eligibility_changed` in `eventTypes`; port
  `CreatorEvents` (`ApplyEligibility`) reached through `Tx.Creators()`. `ledger/pgrepo`:
  `Repo.WithCreators(func(pgx.Tx) ledger.CreatorEvents)`; without it a creator event fails (500),
  so only `cmd/api` must wire it.
- `cmd/api`: wires `creatorpg.EventsIn(tx, cfg.CreatorLaunchDay, earn.Lao)`. `cmd/admin`: wires
  `creator.NewStaff(creatorpg.New(pool), earn.Lao, nil)` into `staff.Deps.Creators`.
- `internal/platform/config`: `CREATOR_LAUNCH_DAY` (`LaunchDay()`, YYYY-MM-DD, required, no
  default) read by `Load` (cmd/api); `cmd/api` refuses to start without a valid date.
- `internal/server/staff/router.go`: the two `bp.read` routes. `internal/arch_test.go`: `creator`
  in the domains, `creator/pgrepo` in the adapters, and the forbidden edges (creator → any module;
  every other module, platform, auth, clients, dashboard and `server/public` → creator).
- Contracts: `contracts/events/creator.eligibility_changed.v1.schema.json` and six vectors (valid
  target, valid founding, met disagrees, one founding date, founding before launch, missing
  target); `contracts/http/api.openapi.json` (request `oneOf`); `contracts/http/admin.openapi.json`
  (paths, `Creator`, `CreatorDetail`, `CreatorSnapshot`, `CreatorTarget`, `CreatorBasis`);
  `make openapi` → `docs/openapi.json`.
- Docs: `docs/events.md` (§4, §5, §6 live entry), `docs/must-test.md` (section "Creator
  eligibility"), `contracts/README.md`, `ARCHITECTURE.md` (module row), `.env.example`,
  `docker/compose.yaml` (dev value 2026-12-17 for the api service).
- `k8s/{uat,prod}/manifests.yaml`: `CREATOR_LAUNCH_DAY` = 2026-12-17 in the `points-api`
  container env (only `cmd/api` reads it, as `PORT` and `DB_MAX_CONNS`), marked open question 4,
  [proposal] pending the product owner (follow-up to #78).
- Dashboard (`web/`): `features/creators` (api, pure helpers and tests, own en + lo texts loaded
  with the lazy routes), routes `/creators` (filters `basis`, `payout_ready` in the URL) and
  `/creators/$userId`, nav entry "Creators" in the Points group (G then E), generated
  `lib/api/generated/admin.ts` and `routeTree.gen.ts`; `e2e/creators.spec.ts`.

## Order of work
1. Migration, grants, queries, `make sqlc`.
2. `internal/creator` (rules + tests), `pgrepo`, `handler`.
3. Ledger port, `cmd/api` / `cmd/admin` wiring, config, arch edges.
4. Contracts, `make openapi`, docs.
5. Integration tests (event route in `internal/ledger/pgrepo`, staff routes in
   `internal/creator/pgrepo`), dashboard, Playwright.

## What the code does where the spec left room
- **Event transaction order** is the spec's: `inbound_events` → `EnsureCreator` → `LockCreator`
  → `InsertSnapshot` (0 rows → `stale_version`) → `ApplyCreator` when the version is higher, else
  `EarlierPayoutReady` only when the snapshot is payout-ready. `updated_at` is the receipt time.
- **Validation runs inside the event transaction** (in the port, after the `inbound_events` row),
  not before it as `prepare*` does for other types: the ledger may not import `creator` (no
  `ledger → creator` edge until 0046). An invalid payload returns 422 and rolls the transaction
  back, so nothing is stored (proven by `TestHTTPCreatorEligibilityRejects`). The time window
  (`occurred_at`) is still checked by `HandleEvent` before any write.
- **Unknown fields** inside `data` and `data.target` are ignored (forward compatible, as the
  other event schemas); required fields must be present, `null` only where the spec allows.
- **`followers` and `followers_target`** above 2^31−1 are 422 (the columns are `integer`).
- **Staff list `today`** uses the snapshot in force today (highest version with `effective_on` ≤
  today), the other fields the highest version (req. 11). The `basis` filter is SQL with the same
  rule as `EligibleOn`; `TestStaffCreatorsList` checks every filtered item against the Go rule.
  `reason` is `"not_creator"` or `""`. The list has no cursor (as adjustments): newest `updated_at`
  first, `user_id` as tiebreak. The handler reads "today" once per request and passes it to
  `Staff.List` / `Staff.Get` and to the view, so a request across Lao midnight filters, picks the
  snapshot in force and shows `today` on one day (follow-up to #78).
- **Detail history items** also carry `payout_ready`, the founding dates and `target` of each
  snapshot (req. 12 names the minimum).

## Departures from the spec
- **`cmd/admin` does not read `CREATOR_LAUNCH_DAY` yet**: none of its 0041 routes uses the launch
  day. Req. 19 lists it among the readers; the intent that first needs it there (0043, 0044 or
  0046) adds `LaunchDay()` to `LoadAdmin` with the same rule.
- **AGENTS.md** (env and module lists) is not updated: the repo's hook allows editing it only in a
  configuration task (`SDLC_TASK=config`); `ARCHITECTURE.md`, `.env.example` and `docs/` carry it.

## Risks
- `CREATOR_LAUNCH_DAY` is required by `cmd/api`: the UAT and production manifests set the planned
  2026-12-17 (open question 4, still a proposal); if the product owner picks another day, change
  both manifests before promotion. Compose and CI's stack get the dev value from
  `docker/compose.yaml`.
- Nothing produces the event yet (identity, req. 17) and nothing computes targets (backend, req.
  18); until then the table stays empty and the staff page lists no one.
- The column CHECKs repeat the floors [100] / [1,500]: a floor change is a new migration.

## Proof
- Unit: `TestValidateAccepts`, `TestValidateRejects`, `TestEligibleOn`, `TestDeadline`,
  `TestEligibilityVectors`, `TestStaffListFilterAndToday` (`internal/creator`); `TestCreatorEventGoesThroughPort`,
  `TestCreatorEventPortFailureRollsBack`, `TestCreatorEventWindowCheckedBeforePort` (`internal/ledger`, fake port); `TestLoadRejects`
  (`internal/platform/config`); `TestRoutesMatchContract`, `TestEnumsMatchGo`,
  `TestListLimitMatchesContract` (`internal/server/staff`); `TestForbiddenEdges` (`internal`).
- Integration (Postgres): `TestHTTPCreatorEligibility`, `TestHTTPCreatorEligibilityRejects`,
  `TestConcurrentCreatorEventsKeepHighestVersion`, `TestCreatorEligibilityAppendOnly`,
  `TestCreatorRowGrants`, `TestEveryTableHasRuntimeGrants` (`internal/ledger/pgrepo`);
  `TestStaffCreatorsList`, `TestStaffCreatorDetail`, `TestNoSnapshotInForce`, `TestLockCreator`,
  `TestPayoutReadyFirstAtNeverMovesLater` (a later payout-ready v9 keeps the first time; fails
  with `COALESCE(new, old)` in `ApplyCreator`), `TestRepeatedVersionKeepsPayoutReadyFirstAt` (a
  repeated version with an earlier `occurred_at` moves nothing; fails without the `n == 0`
  return), `TestStaffTodayReadOnceAcrossLaoMidnight` (fails when "today" is read twice)
  (`internal/creator/pgrepo`).
- Dashboard: `creators.test.ts`, `locales.test.ts`, `nav.test.ts` (bun test); Playwright
  `e2e/creators.spec.ts` (real list in en and lo, mocked list, filter and creator page).
- Commands: `nix develop -c make check`; in `web/`: `bun run typecheck`, `bun run lint`,
  `bun test`, `bun run types-diff`, `bun run build`, `bun run budget`, `bun run e2e` (stack up).
