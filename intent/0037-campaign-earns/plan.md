# Plan: Campaign earns with a per-user daily quota (from spec.md 2026-12-08)
Status: built on `feature/c-campaign-earns` (#64, stacked on #65 `feature/c-end-slices`); see "As
built". Accepted by: <product owner>, <tech lead>, <date>.

## Before the code starts
- On `develop` already: #46 (00022) and #53 (00023, the shadow mirror's moves for statements).
  Still to merge: #54 (00024) → **#57** (intent 0030, 00025: `campaigns`, sponsor slices,
  `campaign_refunds`, `v_account_mismatch`) → #55 (00026, for the migration number).
- tripbuddy-backend agrees the event name and payload (spec req. 1) and opens its producer PR
  (same branch name in both repos, PRs linked). The points side can merge first: an unknown type
  dead-letters until it does, and the rule ships switched off.
- Branch `feature/campaign-earns` from `develop`; one PR (~400 lines of non-generated code; if it
  grows, split: PR a migration + campaign field + summary route, PR b the event handler). `Intent:
  intent/0037-campaign-earns`.

## Files that change
- `db/migrations/00028_campaign_earns.sql` (00027 if intent 0036 has not merged): `points_per_action`,
  `campaign_decisions` + append-only trigger function, `v_account_mismatch` with campaign draws
  (keeping 0036's end-account filter if present), kill switch row `earn.rule.sponsor_activity` off
  + `kill_switch_changes` line; full Down.
- `db/roles.sql`: grants of spec "Design".
- `db/queries/ledger.sql`: `CampaignForShare`, `CampaignDecision`, `CampaignPaidOnDay`,
  `InsertCampaignDecision`, `SponsorSlices`, `DrawSponsorSlice`, `LockSponsorSlices`,
  `TakeSponsorSlice`; `db/queries/issue.sql`: `InsertCampaign` (+ `points_per_action`),
  `CampaignByID`, `CampaignSummary` → `make sqlc`.
- `internal/earn/campaign.go` (new): `CampaignActivity`, `RuleSponsorActivity`, outcomes,
  `CampaignRuleKey`, `CampaignRule`, `DecideCampaign`; `internal/earn/earn.go` outcome list.
- `internal/ledger/campaign.go` (new): `EventCampaignActivity`, `prepareCampaign`, `applyCampaign`,
  `drawSponsor`, `CampaignDecision`; `service.go` (`eventTypes`), `repo.go` (port `Tx`),
  `slices.go` (`drawSponsor` reuses `PickSlice`/`TakeSlices`); `internal/ledger/pgrepo/repo.go`.
- `internal/issue/campaign.go` (`PointsPerAction`, validation, `CampaignSummary`, `Campaign` by id),
  `internal/issue/pgrepo/repo.go`, `internal/issue/handler/staff.go`, `internal/server/staff/router.go`
  (`GET /campaigns/{id}`, `bp.read`, read limit; extend it if intent 0038 added it).
- Contracts: `contracts/events/campaign.activity_completed.v1.schema.json` + `vectors/`,
  `contracts/http/api.openapi.json` (outcomes), `contracts/http/admin.openapi.json` (field, route,
  summary) → `make openapi` (`docs/openapi.json`), `web/src/lib/api/generated/admin.ts`
  (`bun run types`).
- Docs: `docs/events.md` (§4 outcomes, §6 live entry with the rule; the "Planned" line this PR
  adds goes), `ops/kill-switches.md` (three keys live, the seeded-off row, "what the user sees",
  the steps for turning the sponsor rule on: Legal answer, then `ledger.funder_shadow` on with its
  14-night proof started), `ops/reconcile.md` (campaign draws in the account check),
  `docs/must-test.md`.
- Tests (below).

## Order of work
1. Pure earn rule (`DecideCampaign`, rule key, outcomes) and table tests.
2. Migration, grants, queries, `make sqlc`; vocabulary test ties the outcome CHECK to Go.
3. Issue side: `points_per_action` on create, `GET /campaigns/{id}` with the summary, contract.
4. Ledger: port and pgrepo, `drawSponsor`, `applyCampaign`; memrepo for unit tests.
5. Event contract, schema vectors, `docs/events.md`; HTTP integration test.
6. Postgres concurrency tests, runbooks, `make check`.

## Switch gating
- `earn.rule.sponsor_activity` (new row, seeded **off**; the grammar already allows it, so the key
  CHECK is not redefined), `earn.category.play` and `game.sponsor.{sid}` (existing keys): any off →
  `paused`, read before the transaction.
- `ledger.funder_shadow` gates only the mirror into funder accounts and moves (intent 0028). The
  sponsor draw does not depend on it (spec req. 5): it is the hard stop, not shadow data. Operating
  rule, not code: the shadow is on (its 14-night proof started) before `earn.rule.sponsor_activity`
  is turned on (spec "Areas of concern").
- No other new key. Rollback: `earn.rule.sponsor_activity` off (events answer `paused`).

## Risks
- Riskiest: the sponsor draw decides A's amount inside A's transaction. A bug that draws without
  an entry (or the reverse) is a money bug; reconcile's account check (spec req. 9) finds it every
  night, and the CHECK `awarded ⇔ entry` ties the decision to the entry.
- Lock order differs from TripBuddy earns (sponsor slice before funder accounts, spec "Design");
  argued deadlock-free there; covered by the race tests below.
- Tail of a sponsor account: the 16-slice fallback serialises the last earns of a campaign; fine
  (they are the last ones).
- `activity_id` uniqueness is the backend's promise; a reused id across two actions pays once
  (safe direction).
- Departures from the design: kill switch `game.sponsor.{sid}` instead of `campaign:{id}` (design
  §7: one active campaign per sponsor account makes them the same; no key CHECK change); points per
  action is a campaign field the design's table lacks; the sponsor draw is outside the shadow.
- Not taken: a campaign id derived from (sponsor, activity) (a late event of an ended campaign
  could pay from the next one); paying from the funder shadow only (no hard stop while the switch
  is off); a 422 for `sponsor_empty` (the action is a fact; dead-lettering it would page ops for a
  sponsor that simply ran out).

## Tests to add (money rule 2 and 3 proof; AGENTS.md: a new earn rule needs a table test and one
integration test through the HTTP endpoint)
- `internal/earn`: `TestDecideCampaign` (window edges at `starts_at` / `ends_at`, quota clamp,
  Lao-day boundary 23:59:59 vs 00:00 Vientiane, points per action > quota refused at create).
- `internal/ledger`: `TestCampaignEarnPaysFromSponsorSlice`, `TestCampaignQuotaPerLaoDay`,
  `TestCampaignSponsorEmptyIsDecidedNeverPaidLater` (top-up after: same `activity_id` under a new
  event id → `already_processed`), `TestCampaignRetryPaysOnce` (same event id → duplicate; new event
  id → `already_processed`: **rule 3**), `TestCampaignPausedByEachSwitch`,
  `TestCampaignEndedAndOutsideWindow`, `TestCampaignBannedAndNotEligible`,
  `TestCampaignEarnShadowMirrors` (switch on: `user:{u}:sponsor:{sid}`, move from `sponsor:{sid}`,
  no budget draw), `TestCampaignEarnShadowOffStillDrawsSponsor`.
- `internal/ledger/pgrepo` (as `points_app`): `TestCampaignSponsorNeverBelowZeroOnPostgres` (50
  users race a sponsor holding 95 points at 10 per action: exactly 9 awarded, 41 `sponsor_empty`,
  every slice ≥ 0, slices = 5: **rule 2**), `TestCampaignEndRacesEarnOnPostgres` (refund requests =
  exactly the points left; no award after the end), `TestCampaignDecisionsAreAppendOnly`,
  `TestEveryTableHasRuntimeGrants`.
- `internal/ledger/pgrepo` e2e: `TestCampaignEventThroughHTTP` (signed `POST /internal/v1/events`,
  awarded, duplicate, quota reached, wallet and entry checked).
- `internal/issue`: `TestCreateCampaignChecks` (+ points per action), `TestCampaignSummary`;
  `internal/server/staff`: `TestCampaignRoutes` (403 without `bp.read`, summary body),
  `TestRoutesMatchContract`, `TestStaffRoutesDocumentRateLimit`; `internal/ledger`:
  `TestUpstreamCampaignActivityVectors` (schema vectors, next to `TestUpstreamPostCreatedVectors`).
- `cmd/reconcile`: `TestReconcile` (an awarded decision without its slice draw exits 1); `db`:
  `TestCampaignOutcomesMatchTheCheck`, `TestKillSwitchKeyGrammarMatchesTheCheck`,
  `TestMigrationsDownAndUpAgain`.

## Proof
`make check` (paste output); the tests above by name; `make openapi-diff`; `cd web && bun run
types-diff`; against the compose stack: a purchase approved, a campaign created, the switch turned
on, `scripts/sign.sh POST /internal/v1/events <body>` twice (awarded, then duplicate), quota reached
on the third, `go run ./cmd/reconcile` exit 0.

## As built (departures from the plan above)
- Branch `feature/c-campaign-earns` stacked on `feature/c-end-slices` (#65: `develop` + intent
  0036), not on `develop`; migration **00028** (00027 is intent 0036's).
- Campaign end vs earn (spec req. 8, "Design" lock order): the earn does **not** read the campaign
  `FOR SHARE`. A locking read needs UPDATE on `campaigns`, which `points_app` must not have. Instead
  the earn takes slice 0 of the sponsor account `FOR KEY SHARE` (`GateSponsorSlices`; `points_app`
  already UPDATEs `account_slices`) and then reads the campaign plainly. Ending locks the campaign
  row `FOR NO KEY UPDATE` (#57's `LockCampaign` changed from `FOR UPDATE`) and then every slice
  `FOR UPDATE` (`LockSlices`), so it waits for earns in flight and an earn after it sees `ended`:
  the refund is exactly the unused points. `FOR UPDATE` on the campaign deadlocked: the end waits
  on slice 0 (the earn's gate) while the earn's `campaign_decisions` insert takes `FOR KEY SHARE`
  on the campaign row (its foreign key); ending changes no key column, so `NO KEY UPDATE` is
  enough and does not block that check (`TestCampaignEndWaitsForAnEarnInFlight` in
  `internal/issue/pgrepo` drives that interleaving deterministically; `TestCampaignEndRacesEarnOnPostgres`
  races 40 earns against an end). The earn's all-slice fallback locks `FOR NO KEY UPDATE`, so it
  does not wait on other earns' gates. Earn against earn: the single-slice draw (`DrawSlice`, a
  conditional UPDATE) runs in a savepoint that is rolled back when its re-check fails. Under READ
  COMMITTED a failed re-check keeps the row locked, and two earns each left holding a different
  home slice deadlocked (40P01) once both fell back to locking 0→15
  (`TestCampaignFallbackDrawNeverDeadlocks` drives that interleaving deterministically). The
  TripBuddy budget draw uses the same `DrawSlice`, so it gets the savepoint too. Lock order:
  wallet → sponsor slice 0 (key share) → sponsor slice(s) → the user's funder accounts → end slice
  (intent 0036). Grants: `points_app` SELECT on `campaigns` only.
- Port names: `Tx` gains a `CampaignTx` (`GateSponsor`, `Campaign`, `CampaignDecided`,
  `CampaignPaidOnDay`, `InsertCampaignDecision`, `LockSponsorSlices`, `TakeSponsorSlices`); the
  single-slice draw reuses `FunderTx.BudgetSlices`/`DrawSlice` (their queries take any account), so
  there is no `SponsorSlices`/`DrawSponsorSlice`. `Repo` gains `Campaign` (a pool read: the 422
  checks and the `game.sponsor.{sid}` key need the campaign before the transaction).
- `drawSponsor` lives in `internal/ledger/campaign.go` (not `slices.go`); it reuses `PickSlice` and
  `TakeSlices`.
- Issue side: `CampaignByID` + `CampaignSummary` are `GetCampaign`, `CampaignSummary` and
  `AccountBalance` (`db/queries/issue.sql`), read in one read-only REPEATABLE READ transaction;
  `Service.CampaignView` answers `GET /api/v1/admin/campaigns/{id}` (`CampaignView` schema:
  the campaign plus `summary`). Intent 0038 had not added the route on this base.
- Vector test is `TestCampaignActivityVectors` (this service owns the schema as the consumer, like
  `post.deleted`; nothing is pinned from upstream yet).
- `TestCampaignOutcomesMatchTheCheck` also checks that the seeded key fits the key grammar; the
  key CHECK and `TestKillSwitchKeyGrammarMatchesTheCheck` are unchanged.
- Not run here: the compose-stack proof (purchase, campaign, switch on, `scripts/sign.sh` twice,
  quota, `cmd/reconcile`); `TestCampaignEventThroughHTTP` and the Postgres tests cover the same
  path through the signed endpoint against Postgres.
- 00028's `v_account_mismatch` Up keeps 0036's end-account exclusion on `held` and adds the
  awarded decisions; its Down restores 00027's view (with the exclusion), not 00025's. Merge order:
  0036, then 0037.
- Operating default (spec "Areas of concern", review of #62; no code): `ledger.funder_shadow` is
  on, and its 14-night proof has started, before `earn.rule.sponsor_activity` is turned on.
  `ops/kill-switches.md` "Turning on sponsor campaign earns" checks it next to the Legal answer.
  The code does not enforce it: the rule's key is read like any earn switch, and the sponsor draw
  stays independent of the shadow.
- Dashboard: `earn.rule.sponsor_activity` joins `ledger.funder_shadow` in the switches that are
  off by default (`web/src/features/kill-switches/incident.ts`). Seeded off, it otherwise counted
  as an incident: every screen showed "1 switched off" in the sidebar and the overview tile, and
  the dashboard e2e (`web/e2e/smoke.spec.ts`) could not find the "Kill switches" nav link, whose
  accessible name had become "Kill switches, 1 switched off". Turned off again after it was on, it
  is not counted either (the same trade-off as the shadow).
