# Plan: pay creators cash from qualified views, step 0b (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR. Stacked on intent 0041 (PR #78).

## Files that change
- `db/migrations/00030_creator_cash_kinds_and_switches.sql`: the one "creator cash kinds and
  switches" migration of req. 22: `creator_earnings_kind_check`, `_sign_by_kind`, `_approval`,
  `_reason`, `_month_close` dropped and re-added with `hold_release`, `guarantee_topup` and
  `to_points`; new `creator_earnings_guarantee_topup` and `creator_earnings_to_points`;
  `kill_switches_key_check` with `creator\.earn` and `creator\.guarantee`, both seeded off with
  their `kill_switch_changes` line. Down restores 00014/00021's CHECKs.
- `db/migrations/00031_creator_pay_from_views.sql`: `creator_posts`, `creator_post_days`,
  `creator_view_counts` (req. 10), `creator_month_closes`, `creator_month_lines` (req. 16),
  `creator_budget_holds` (req. 18), each append-only with `money_append_only()` (00014).
- `db/roles.sql`: `points_app` SELECT, INSERT on the six tables; `points_admin` SELECT on them;
  `points_report` SELECT on closes, lines and holds.
- `db/queries/creator_cash.sql` → sqlc `creatorcashdb` (`internal/creatorcash/pgrepo/creatorcashdb`).
- `internal/creatorcash` (pure; imports `earn` and `platform/apperr`): `Validate` (req. 1-3),
  `Views.Apply` (the rule order of req. 4, through the `ViewsTx` port), `Decide`, `InWindow`,
  `Amount`, `Rate` (exact ten-thousandths of a LAK), `NewRates` (the one config check of req. 11),
  `Compute` (req. 14-15), `CloseAt`, `Closer` (req. 13, through `CloseTx`), `Months` (read views
  of req. 19-20).
- `internal/creatorcash/pgrepo`: `Tx`/`WithTx` (month advisory lock, `creator/pgrepo.LockCreator`,
  the views and close writes; inserts only `post_day` and `month_close`), `Events`/`EventsIn` (the
  ledger port), `Store` (close transaction), `Repo` (reads).
- `internal/creatorcash/handler`: app `GET /api/v1/creator-cash/months/{month}`; staff closes,
  close, creator and holds routes.
- `internal/creator/pgrepo`: `Tx.InForce` (the snapshot in force on a day, for `EligibleOn`).
- `internal/ledger`: event type `creator.views_qualified`, `CreatorEarnSwitch` read before the
  transaction, port `CreatorCashEvents` reached through `Tx.CreatorCash()`, `EventResult.AmountLAK`
  (`amount_lak`, only for this type). `ledger/pgrepo`: `Repo.WithCreatorCash`.
- `internal/killswitch`: `KeyPattern` with the two keys.
- `internal/platform/config`: `CreatorRates` (in `Config` and `Admin`), `CreatorClose` /
  `LoadCreatorClose`; `pgutil.CreatorClose` profile.
- `cmd/creatorclose` (new), `cmd/api` (rates check, port and app route wiring), `cmd/admin`
  (rates, staff routes); `internal/server/public` and `internal/server/staff` routers.
- `internal/arch_test.go`: `creatorcash` in the domains, its adapter in the adapters, the edges of
  the spec's module table (creatorcash ↛ ledger, killswitch, monitor, adjust, report, issue,
  server; every other module, platform, auth, clients and dashboard ↛ creatorcash).
- Contracts: `contracts/events/creator.views_qualified.v1.schema.json` and five vectors (valid,
  revision 2, quantity 0, missing `posted_at`, bad metric); `api.openapi.json` (route, EventResult
  outcomes and `amount_lak`, `CreatorCashMonth`, `CreatorCashDay`); `admin.openapi.json` (four
  routes, `CreatorCashClose`, `CreatorCashCloseDetail`, `CreatorCashLine`, `CreatorCashCreator`,
  `CreatorCashHold`, `HoldState`); `make openapi`.
- Docs and ops: `docs/events.md` (§4 outcomes, §6 live entry), `docs/must-test.md` (section
  "Creator pay from views"), `contracts/README.md`, `ARCHITECTURE.md`, `.env.example`,
  `ops/kill-switches.md` (two rows), `ops/creator-close.md` (new), `ops/report.md` (the wrong
  "lives in tripbuddy-backend" line).
- Dashboard (`web/`): `features/creator-cash` (api, pure helpers and tests, en + lo texts); a
  "Creator cash" section on `/creators` (closed months, one month's run row and lines, open holds;
  shown only with `bp.report`) and on `/creators/$userId` (one month's days, estimate, final,
  holds); generated `lib/api/generated/admin.ts`; `e2e/creator-cash.spec.ts`.
  `features/kill-switches/incident.ts`: `creator.earn` and `creator.guarantee` start off by design,
  so they do not raise the "switches off" count (the smoke test's sidebar link name).

## Order of work
1. Migrations, grants, queries, `make sqlc`.
2. `internal/creatorcash` rules and tests; `pgrepo`; `handler`.
3. Ledger port, config, `cmd/api`, `cmd/admin`, `cmd/creatorclose`, arch edges, kill switch keys.
4. Contracts, `make openapi`, docs, runbook.
5. Integration tests; dashboard and Playwright.

## What the code does where the spec left room
- **Validation runs inside the event transaction** (in the port, after `inbound_events`), as for
  `creator.eligibility_changed`: the ledger imports no creator cash code. A 422 rolls the whole
  transaction back, so nothing is stored (`TestHTTPCreatorViewsQualified`).
- **Order inside the port**: validate → shared month lock → `LockCreator` → post facts check (422)
  → stored revision (`already_processed` or 422) → `month_closed` → decided day (`revised` /
  `stale_revision`) → first count: eligibility once per post, revision, decision, `post_day`.
  The ban is read only when the switch is on (it cannot change a `paused` answer).
- **Month advisory lock key**: `pg_advisory_xact_lock[_shared](420042, YYYYMM)`.
- **A post's first count without a `creators` row** takes no row lock (0042 never inserts one, req.
  17); two concurrent first counts of the same post then race on the `creator_posts` primary key,
  and the loser gets a 5xx that the relay retries into `already_processed` / `revised`.
- **Rates are held as integers** of 1/10,000 LAK (`Rate`), parsed exactly from decimal text
  (`big.Rat`); the floors must also fit `numeric(12,4)` (they are stored on the run row).
- **A `post_day` row is written when its amount is > 0**: the 00014 sign CHECK refuses 0, which
  can only happen at a rate below 1 LAK per unit with a tiny count; the decision is still stored
  and the close pays the day (its full amount is recomputed from the highest revision).
- **The run row is written last** in the close transaction; lines and holds reference it with
  `DEFERRABLE INITIALLY DEFERRED` foreign keys. Holds also reference their line.
- **Close refusal before 02:00 Lao on the 15th** is checked twice: in `cmd/creatorclose` before it
  connects (so a refused run never touches the database) and in `Closer.Close`.
- **App and staff month view**: `closed` says whether the run row exists; `estimate_capped_lak`
  uses the run row's cap once closed, else `CREATOR_MONTHLY_CAP_LAK`. Days carry the latest
  `revision` too. `full_lak`, `final_lak`, `held_lak`, `over_cap_lak` are null until the close and
  for a creator without a counted day.
- **Staff close lines** also carry `month_close_lak` (F − estimate) and the entry id.

## Departures from the spec
- **Two migrations, not one**: 00030 is the spec's single "creator cash kinds and switches"
  migration (req. 22); the six tables are 00031. The Design lists them as separate migrations.
- **Holds have one state, `open`**: `adjustment_requests.hold_id` arrives with intent 0045, so
  `?state=open` is the only value accepted and every hold reads `open`. The dashboard's holds list
  has **no Release/Cancel buttons** yet: 0045's `POST /api/v1/admin/adjustments` does not accept
  target `creator_cash`, and a button that cannot work is not shipped. 0045 adds the buttons and
  the `decided` state.
- **`cmd/admin` reads the rate settings too** (`CreatorRates`, same check): the staff creator view
  caps the estimate with `CREATOR_MONTHLY_CAP_LAK` before the month closes.
- **Runbook name**: `ops/creator-close.md` (the spec's name).
- **No separate "Creator cash" screen or nav entry**: req. 20's screen is a section of the
  Creators page. A new route and nav label put ~200 bytes gzip into the first screen, and
  `develop` was 20 bytes under the [150 KB] first-screen budget (AdminDashboard §4.5). As a section
  of an existing lazy page, everything loads with that page. Measured with `bun run build` +
  `bun run budget`: `develop` 149.98 KB, first version 150.18 KB (fails), this one 149.99 KB.
- **AGENTS.md** (env, commands and module lists) is not updated: the repo hook allows it only in a
  configuration task (`SDLC_TASK=config`); `ARCHITECTURE.md`, `.env.example`, `docs/` and the
  runbook carry it (as 0041).
- **CronJob and image build**: the `Dockerfile` builds `cmd/creatorclose` into the api image
  (`/creatorclose`), as 0031 and 0035 did for theirs. `k8s/uat` has CronJob `points-creator-close`
  (`0 2 15 * *` Asia/Vientiane, `points_app`) with `suspend: true` until Finance sets budget X;
  `CREATOR_MONTHLY_BUDGET_LAK` comes from `points-secrets` with no default (the pod cannot start
  without it). UAT only, like `points-close`; the lead adds it to prod after a UAT close.

## Risks
- `creator.earn` is seeded off: nothing earns until a person turns it on after Legal (#10, #11).
- The budget X has no default: the close refuses until Finance sets `CREATOR_MONTHLY_BUDGET_LAK`.
- Rates (#5) are defaults from Business:241-242; a changed setting applies only to days decided
  after the deploy (each day keeps its rate).
- One transaction per close: fine at hundreds of creators [inference]; the profile has the
  reconcile statement timeout.
- Nothing produces the event yet (backend PR, req. 23).

## Proof
- Unit: `TestValidateAccepts`, `TestValidateRejects`, `TestViewsVectors`, `TestNewRatesDefaults`,
  `TestNewRatesRejects`, `TestAmountRoundsDown`, `TestWindow`, `TestDecideOrder`,
  `TestApplyRuleOrder`, `TestApplyOutcomes`, `TestApplyRejects`, `TestComputeClose`,
  `TestCloseAt`, `TestCloserRefusesAndIsIdempotent` (`internal/creatorcash`);
  `TestLoadCreatorClose` (`internal/platform/config`); `TestEventOutcomeEnumMatchesConstants`
  (`internal/ledger`); `TestEnumsMatchGo`, `TestRoutesMatchContract`,
  `TestCreatorCashReportRoutesNeedReport` (`internal/server/staff`); `TestRoutesMatchContract`
  (`internal/server/public`); `TestCreatorCashVocabularyMatchesTheMigrations`,
  `TestKillSwitchKeyGrammarMatchesTheCheck` (`db`); `TestForbiddenEdges` (`internal`).
- Integration (Postgres): `TestHTTPCreatorViewsQualified` (`internal/ledger/pgrepo`);
  `TestViewsOnPostgres`, `TestEligibilityDecidedOncePerPost`, `TestMonthClosedOnPostgres`,
  `TestCloseOnPostgres` (with the staff reads), `TestCreatorCashTablesAppendOnly`
  (`internal/creatorcash/pgrepo`); `TestCreatorCloseRunsOnceAsPointsApp`,
  `TestCreatorCloseRefuses` (`cmd/creatorclose`); `TestNewServerRefusesBadCreatorRates`
  (`cmd/api`); `TestEveryTableHasRuntimeGrants` (`internal/ledger/pgrepo`).
- Dashboard: `creatorCash.test.ts`, `locales.test.ts`, `nav.test.ts` (bun test); Playwright
  `e2e/creator-cash.spec.ts` (real section in en and lo, hidden without `bp.report`, mocked close,
  lines, holds and creator days).
- Commands: `nix develop -c make check`; in `web/`: `bun run typecheck`, `bun run lint`,
  `bun test`, `bun run types-diff`, `bun run build`, `bun run budget`, `bun run e2e` (compose stack
  under its own project name, `report` run once for the CSV test).
