# Plan: creator payout batch, second approver, export and transfer record (from spec.md 2026-12-09)
Status: part a built (PR #109), part b built (PR #111, stacked on a), part c built (PR #113,
stacked on b), part d built (stacked on c). Accepted by: Jacob-Valor (product owner and tech lead), by
merging each PR. Built after 0041, 0042 and 0045 (all on `develop`); 0044 and 0046 are not built.

## Data shapes

### Batch (`creator_payout_batches.status`): a state machine
One table of moves, `payout.batchMoves`, used by the service and repeated by the guard trigger.

| From | To | Who | Path |
|---|---|---|---|
| (new) | `pending` | requester (`bp.payout`) | build |
| `pending` | `approved` | a second person (`bp.payout` + `bp.approve`, step-up) | approve |
| `pending` | `rejected` | a second person | reject |
| `pending` | `withdrawn` | the requester | reject by its requester |
| `pending` | `expired` | `system`, `decided_at = requested_at + 72 h` | lazy, before every build and read |
| `approved` | `closed` | any path that leaves it with no `open` line | build, approve, export, record, supersede |

`rejected`, `withdrawn`, `expired` and `closed` are final. Leaving `pending` for anything but
`approved` cancels every `open` line in the same transaction (cause `batch_not_approved`).

### Line (`creator_payout_lines.status`, `cancel_cause`): a transition table
The guard trigger of migration 00066 holds it from part a; the Go table `payout.lineMoves` arrives with
part b, its first user (record and export). Creator, amounts and batch never change.

| From | To | Cause | Path |
|---|---|---|---|
| `open` | `paid` | | record (plain, or confirmed for a held creator) |
| `open` | `failed` | | failed record |
| `open` | `cancelled` | `batch_not_approved` | reject, withdraw, expiry |
| `open` | `cancelled` | `hold` | build, approve, export or record meets an open hold or a ban |
| `open` | `cancelled` | `bank_changed` | export: identity's bank or last 4 digits differ from the line's |
| `open` | `cancelled` | `superseded` | record of an older line under the supersede rule |
| `failed` | `paid` | | confirmed record |
| `cancelled` (`hold`, `bank_changed`, with `export_id`) | `paid` | | confirmed record |

A `superseded` or `batch_not_approved` line never moves again. One `open` line per creator across
all batches (unique partial index).

### Build decision: an ordered rule table
`payout.rules` is a list of `(reason, applies(facts))`; the first that applies leaves the creator
out with that reason, otherwise the creator gets a line. The facts are read once per creator, under
its `creators` lock in the build (unlocked in the read-only candidates call).

| # | Reason | Applies when |
|---|---|---|
| 1 | `not_payout_ready` | no `creators` row, or `payout_ready` false (the only identity gate, Business #22) |
| 2 | `held` | an open hold, or `user_status.banned`; an `open` line in another batch is cancelled (`hold`) |
| 3 | `open_line` | an `open` line in another batch |
| 4 | `nothing_owed` | Owed(M) after the migrated cash rule ≤ 0 |
| 5 | `deleted_below_minimum` | the deletion is final and Owed(M) < [20,000] |
| 6 | `below_minimum` | `monthly`, Owed(M) < [100,000], not carried 6 months, and not (deletion final and ≥ [20,000]) |
| 7 | `no_bank_account` | identity has no verified payout account, or its number has fewer than 4 digits |

Owed(M) leaves out `post_day` rows on or after M+1 and rows whose `period_month` is after M. After
`creator.Deadline(CREATOR_LAUNCH_DAY)` it also leaves out the `migration` rows of a creator whose
`payout_ready_first_at` is null or on or after the deadline, unless a `to_points` row exists. The
carry-over clock (rule 6) reads the oldest row after the last `payout` row, never a `migration` or
`to_points` row (proposal 5, decided).

### Holds (`creator_payout_holds`)
Kinds `ban_cheating`, `ban_timed`, `ban_unknown` (written by the ban port in the event
transaction), `fraud_review` (one staff member). Lifecycle `open` → `released` or `cancelled`
(`cancelled` names an approved 0045 `fraud_deduction` request). One open ban hold per user; a newer
ban updates its kind, end and review date. An open hold or `user_status.banned` stops new lines,
exports and the plain record; never the confirmed record.

## PRs (stack at most two deep)

| PR | Branch | Base | Content |
|---|---|---|---|
| a | `feature/creator-payout-a` | `develop` | schema, grants, rules, build, approve, reject, expiry, identity client, staff routes, contract |
| b | `feature/creator-payout-b` | a | export file and its total check, record paid / failed / confirmed, supersede, monitor rule |
| c | `feature/creator-payout-c` | b (`develop` once b merges) | holds: ban port and `user.banned` fields, staff holds routes, held list |
| d | `feature/creator-payout-d` | c (`develop` once c merges) | dashboard screens |

### a. Schema, build and approve
- `db/migrations/00066_creator_payout.sql`: the four tables of the spec's Design with their CHECKs,
  indexes and guard triggers, the view `v_payout_batch_mismatch`, and the backfill of a
  `ban_unknown` hold for every banned user with `creator_earnings` rows. Down drops them.
- `db/roles.sql`: the spec's grants (`points_admin` builds and records; `points_app` reads lines,
  writes ban holds, reads the view; `points_report` reads the four tables).
- `db/queries/payout.sql` → sqlc `payoutdb` (`internal/payout/pgrepo/payoutdb`).
- `internal/payout` (pure, imports `creator` and `audit`): kinds, statuses, the two move tables,
  `Settings`, `Owed`, the rule table, `Service` (`Candidates`, `Build`, `Approve`, `Reject`, `List`,
  `Get`, lazy expiry) and its `Tx` / `Repo` / `Accounts` / `Switches` ports.
- `internal/payout/pgrepo`: `Repo` and the transaction; locks with `creator/pgrepo.LockCreator`.
- `internal/payout/handler`: `GET /payouts/candidates`, `POST /payouts`, `GET /payouts`,
  `GET /payouts/{id}`, `POST /payouts/{id}/approve`, `POST /payouts/{id}/reject`.
- `internal/clients/identity`: the signed payout-account lookup (spec req. 16).
- `internal/auth`: `PermPayout` (`bp.payout`) and `SignRequest` (the outgoing HMAC call, the
  verifier's own MAC).
- `internal/platform/config/admin.go`: `CREATOR_LAUNCH_DAY`, `IDENTITY_URL`, `IDENTITY_SECRET`,
  `PAYOUT_MINIMUM_LAK`, `PAYOUT_DELETION_MINIMUM_LAK`, `PAYOUT_CARRY_MONTHS`, `PAYOUT_BUILD_DAY`.
- `cmd/admin` wiring, `internal/server/staff/router.go` (routes, `/me` settings),
  `internal/arch_test.go` (`payout` edges), `contracts/http/admin.openapi.json`, `make openapi`,
  web generated types, `ops/kill-switches.md`, `.env.example`, `docker/compose.yaml`, `k8s`.

### b. Export and record
- Export: `GET /payouts/{id}/export.csv` (step-up); first export fixes the lines; bank check on
  `open` rows; total check from the bytes written; `creator_payout_exports` row on every download.
- Record: `POST /payouts/{id}/lines/{user_id}/paid` (plain and confirmed), `/failed`; the
  supersede rule; `payout` rows in `creator_earnings`.
- Monitor rule `payout_total_mismatch` (P1) on the view; `ops/monitor.md`, `ops/bands.yaml`;
  `ops/payout.md` (finance runbook).

### c. Holds
- `ledger.BanHolds` port (builtin types), factory `func(pgx.Tx) ledger.BanHolds` from `cmd/api`
  wrapping `payout/pgrepo`; called only when `applyUserStatus` applied the event.
- `user.banned` v1 optional fields; `CREATOR_BAN_HOLD_DAYS` in `config.Load`.
- `GET/POST /payouts/holds`, `POST /payouts/holds/{id}/release`; the "waiting for the identity
  check" list.

### d. Dashboard
- `web/src/features/payouts`, route `_staff/payouts`: build, approve, export, record, held list.

## Proposals the spec leaves open, and the default built
Every item is **[proposal]** until its owner answers; the code follows the default. Items 5 and 7
are decided.

1. Permissions: `bp.payout` on every route; approve and reject also `bp.approve` and step-up;
   export step-up; the confirmed record `bp.approve` and step-up (Finance + tech lead).
2. Decision #16: every batch needs a second person (Finance).
3. Export: plain CSV of the spec's columns, net paid (Finance).
4. Tax: `withholding_lak` 0, `net_lak = gross_lak`, `payout` row −gross (Legal + Finance).
5. **Decided by the product owner (2026-12-10).** Carry-over: the Lao month of the oldest row after
   the creator's last `payout` row, leaving out `migration` and `to_points` rows: they never start
   the clock, so a creator owed only migrated cash below the minimum is not paid anyway. Paid
   anyway once that month is M − 5 or older. A row's month is its `earn_day`, else its
   `period_month`, else the Lao date of `created_at`.
6. **Final deletion is intent 0053's**, not a new `user.deleted` event: an `account_deletions` row
   still `pending` whose `requested_at` + `DELETION_GRACE_DAYS` (30) has passed, the rule
   `cmd/deletion` forfeits points by. Spec req. 14 says another intent's definition wins; this one
   exists, so no `user_status.deleted_at` column and no new event (product owner).
7. **Decided by the owner (2026-12-10).** Ban kind on `user.banned` (part c): the backend's ban
   proposal (`contracts/http/backend-ban.proposal.md`) names the fields `kind` (`cheating` |
   `timed`) and `until`; part c accepts those names instead of the spec's `ban_kind` / `ends_at`.
   Following spec req. 15 (the safe side), an unknown `kind` never refuses the event: absent,
   `null` or any value other than the two kinds bans the user and is held as `ban_unknown`, like
   `cheating`; the schema has no closed enum. `until` is required only for `timed`, and then after
   `occurred_at` (422 otherwise). On any other kind `until` is ignored and the kind kept, not
   refused: req. 15 only requires it for `timed`, and refusing the event would leave the user
   unbanned, the unsafe side. Part c first refused unknown kinds and `until` on other kinds (422);
   the owner's decision replaced that.
8. Day 90 of a cheating-ban hold: nothing moves; the held list says "review due" (product owner +
   Legal).
9. Identity lookup: `GET /internal/v1/creators/{user_id}/payout-account`, signed with the internal
   HMAC recipe and `IDENTITY_SECRET`; 404 = no verified account → `no_bank_account`; any other
   failure refuses the build with 503 `IDENTITY_UNAVAILABLE` (never read as "no account").
   `IDENTITY_URL` is the one `points-config` already gives the dashboard (identity lead).
10. Accounts are read before the build transaction for each creator the rules would pay, so no
    network call holds a `creators` lock; a creator who becomes payable between that read and the
    locks is left out as `no_bank_account` and joins the next batch.
11. Alert: refusal at export plus the 5-minute P1 rule (tech lead).
12. No edit after approval: withdraw or reject and build again (Finance).
13. Calendar: monthly from the [21st] of M+1 (Lao); extra any day once M is closed (Finance).
    `PAYOUT_BUILD_DAY` is limited to 1..28, a day every month has.
14. Extra batch eligibility: "the last line for M is failed" reads lines of `approved` or `closed`
    batches for M only, so a withdrawn extra batch does not block a retry.
15. `released_hold_id`: the latest hold released after the creator's last `payout` row.
16. `payout.all` stays unseeded (no row = on), so vendor payments behave as today; it now also
    stops creator build, approve and export (spec req. 17). The ops row names both.
17. Identity's answer is the shared JSON envelope with the spec's fields in `data`
    (`{"data": {bank, account_name, account_number, verified_at}}`), as every other service
    answers (identity lead).
18. A row already recorded paid is written in later downloads with no account name or number and
    the note "already paid: do not transfer again", so nobody can transfer it from the file.
19. An open line whose verified account is gone at identity (404) is cancelled `bank_changed` at
    export, like one at another bank or whose last 4 digits differ.
20. The failed record needs no export: a line never sent can still be marked failed.
21. The plain record of a held or banned creator answers `CREATOR_HELD` and writes nothing; the
    line is cancelled by the next export, or recorded by the confirmed record.
22. Export rows are listed by `exported_at`; the batch read shows them oldest first.
23. The waiting list keeps only creators owed more than 0 for the latest closed month; a creator
    left out as `not_payout_ready` with nothing owed is not waiting for anything.
24. Placing a hold on a user with no creators row and no creator cash answers 404
    `CREATOR_NOT_FOUND` (a typo in the id), and writes nothing.
25. `CREATOR_BAN_HOLD_DAYS` is 1..365; a ban hold's `placed_at` is when points received the event,
    its review date the ban's `occurred_at` + the days.
26. Staff may release a ban hold too (`cancelled` after an approved `fraud_deduction` is the spec's
    confirmation); `user_status.banned` still keeps the creator out until `user.unbanned`. The
    unban's system release names its event in `release_reason` (the guard keeps `event_id` as the
    ban's).

## Departures from the spec
- Batch expiry is the constant 72 h (`payout.BatchTTL`, shown in `/me`), as adjustments, the issue
  log and vendor payments; no `PAYOUT_BATCH_EXPIRY` setting.
- No `user_status.deleted_at` and no `user.deleted` (proposal 6).
- Spec req. 4 rule 6(a) counts "the oldest row since the creator's last `payout` row"; the product
  owner decided on 2026-12-10 (proposal 5) that `migration` and `to_points` rows do not count.
- Spec req. 10's bank check cancels a line when the last 4 digits differ; the export also cancels
  it (`bank_changed`) when identity's bank differs from the line's, since the approver approved a
  bank and its last 4 digits together (review of PR #111).
- The ban port reaches `ledger/pgrepo` through `Repo.WithBanHolds(f)`, as the creator and creator
  cash ports do (`WithCreators`, `WithCreatorCash`), not as an argument of `ledgerpg.New`. An
  unwired repo fails every applied `user.banned` and `user.unbanned` instead of skipping the hold.
- `payout.all` also gates vendor payments (intent 0026 shipped first with this key); spec req. 17
  says vendor payouts get their own key when they ship. They shipped on `payout.all`, and changing
  their key is outside this intent.

## Built in part a
- Migration `00066_creator_payout.sql` holds all four tables, the view and the ban-hold backfill,
  so parts b and c add code only. It needs 00065 (the parallel reconcile fix) merged first, or
  that PR renumbers: goose refuses a lower version after a higher one is applied.
- `internal/payout`: kinds, statuses, `batchMoves`, the rule table (`rules`, `gate`, `decide`),
  `Settings.Owed`, `Service` (`Candidates`, `Build`, `Approve`, `Reject`, `Get`, `List`, lazy
  expiry). `Build` reads identity's accounts in an unlocked preview first (proposal 10), then
  locks the candidates' `creators` rows in `user_id COLLATE "C"` order (the month close's lock
  order, so the two never deadlock), re-reads the facts and decides.
- `internal/payout/pgrepo` (`payoutdb`); one `PayoutFacts` query reads Owed(M), the migration sum,
  `to_points`, the carry-over month, the hold or ban, the open line, the final deletion and the
  released hold for every candidate at once.
- `auth.SignRequest` signs outgoing internal calls with the verifier's own MAC;
  `internal/clients/identity` takes it as a function, so clients still import no `auth`.
- Staff routes, `/me` payout settings, `bp.payout` (contract enum, dashboard profile label in en and
  lo), `TestForbiddenEdges` rows for `payout`.
- Ops and deploy: `ops/kill-switches.md` (`payout.all` row names both), `.env.example`, README env
  table, `docker/compose.yaml` (`IDENTITY_SECRET` required from `docker/.env`, `IDENTITY_URL`
  defaults to an unreachable host: every creator is `no_bank_account` locally), CI's compose env,
  `k8s` (`IDENTITY_SECRET` from `points-secrets`, `CREATOR_LAUNCH_DAY` on `points-admin`).
- Review fixes (PR #109): `docker/.env.example` names `IDENTITY_SECRET` (compose requires it);
  `Account.last4` keeps digits only, so `0100-1234-5` stores `2345` and a number with fewer than 4
  digits is `no_bank_account` instead of failing the build on the `account_last4` CHECK; both
  candidate queries order by `user_id COLLATE "C"`; proposal 5 decided (above).

## Built in part b
- `Service.Export` (`GET /payouts/{id}/export.csv`, `bp.payout` + step-up): reads identity's
  accounts for the open lines before it locks the batch row; under the lock it cancels the open
  lines of held or banned creators (`hold`) and of missing accounts or accounts at another bank or
  with other last 4 digits (`bank_changed`), writes the CSV (`writeCSV`), checks the bytes
  (`checkFile`: per-row amounts, no repeated or unknown row, file gross + lines left out =
  approved total), stores the export row and, on the first matched file, ties its lines to it
  (`export_id`). A mismatch commits the row and answers `EXPORT_TOTAL_MISMATCH`.
- `line_no` is a row's place in the batch's first file (its order among the lines with an
  `export_id`), so a re-download that leaves out a failed or cancelled line keeps every other
  row's number.
- `Service.RecordPaid` (plain, and confirmed with `confirm_reason`: the handler asks `bp.approve`
  and a fresh sign-in) and `RecordFailed`: creators row, then the line's batch and the batch of the
  creator's open line elsewhere in id order; `payout.lineMoves` decides every move; the supersede
  rule; the `payout` row (`payout:<batch>:<user>`, −gross, approval and batch = the batch id).
- Monitor rule `payout_total_mismatch` (P1, one alert per batch and problem) on
  `v_payout_batch_mismatch`; `ops/monitor.md` runbook, `ops/bands.yaml`; `ops/payout.md` (Finance).

## Built in part c
- `ledger.BanHolds` (`Banned`, `Unbanned`; builtin types only) on `ledger.Tx`; `applyUserStatus`
  calls it after `user_status` only when the event applied, never on `stale_version`. `user.banned`
  decodes into `ledger.BanEvent` (`kind`, `until`, proposal 7) and is checked before the
  transaction (`BanEvent.normalized`: an unknown or `null` kind becomes no kind, `until` is kept
  for `timed` only); the schema and the `user.banned` vectors (unknown kind, `null` kind, `until`
  on `cheating`: all accepted) say the same.
- `payout/pgrepo.BanHoldsIn(tx, days)`: locks the `creators` row when it exists, then one
  `INSERT … ON CONFLICT (user_id) WHERE <open ban hold> DO UPDATE` opens the hold for a user with a
  creators row or creator cash, or moves the open ban hold to the newer ban; the unban releases it.
  No line, batch or audit row. `payout.BanHold` maps the kind (no kind → `ban_unknown`) and sets
  `ends_at` or `review_due_at`. cmd/api wires it with `Repo.WithBanHolds`; the grants were part a's.
- `CREATOR_BAN_HOLD_DAYS` [90] in `config.Load` (1..365).
- `Service.Holds` (open holds with `review_due`, and `Waiting`: the build's own facts and rule
  table for the latest closed month, `not_payout_ready` and owed > 0, largest first, with
  `owed_since` from a new `PayoutFacts` column), `PlaceHold` (`fraud_review`, audit
  `payout_hold.placed`), `ReleaseHold` (`released`, or `cancelled` with an approved
  `fraud_deduction` of the same creator; audit `payout_hold.released`). Each locks the `creators`
  row first, then the hold.
- Routes `GET/POST /payouts/holds`, `POST /payouts/holds/{id}/release`: `bp.payout`, no step-up
  (spec Design table); contract, `docs/openapi.json`, web generated types; `docs/events.md`,
  `ops/payout.md` §5, `.env.example`, README.

## Built in part d
- `web/src/features/payouts` (texts in its own `locales/`, `usePayoutsI18n`), lazy routes
  `/payouts` (screen 1: month and kind, candidates with flags, left-out creators by reason, the
  open-dispute warning, Build; then every batch), `/payouts/$batchId` (screen 2: Approve sends the
  total shown, Reject with a reason, the requester sees only Withdraw and "payout batches need a
  second person"; screen 3: Download, past downloads with `matched`, lines removed by a hold or a
  bank change, lines already paid; screen 4: Paid with the bank reference, Failed with a reason,
  "Confirm transfer already made" for an approver, progress counts) and `/payouts/holds` (screen 5:
  open holds by kind, ban end, review due, Place fraud hold, Release `released` or `cancelled` with
  the request id; "Waiting for the identity check" with the total). Nav item "Creator payouts"
  (`bp.payout`, G then Y). Step-up: the points client's own retry, as every screen.
- `payouts.ts` holds the one permission table (`batchActions`, `lineActions`) and the screen
  helpers; the buttons read it, the server still checks every call.
- Review fix found by the screen: `POST /payouts` answers one batch, but the contract said an
  array; the contract, `docs/openapi.json` and the web types now say one `PayoutBatch`.
- Review fix (PR #114 review): the batch page reads "held" from the open holds list, which misses a
  creator still banned after staff released the ban hold (proposal 26). A plain Paid that answers
  `CREATOR_HELD` now holds the line (`heldAfter`): Paid goes away, the dialog says why, and an
  approver gets "Confirm transfer already made" on the line, the existing confirmed record.

## Still to build
- `AGENTS.md` endpoints (`/payouts…`) and env (`CREATOR_BAN_HOLD_DAYS`): a rule-file change, so
  its own PR with `SDLC_TASK=config` (the PR checklist keeps `AGENTS.md` edits out of feature PRs).

## Risks
- `cmd/admin` now needs `CREATOR_LAUNCH_DAY` and `IDENTITY_SECRET`: the lead seals
  `IDENTITY_SECRET` into `points-secrets` before the first UAT deploy (not sealed yet).
- Until identity serves the payout-account route, every payout-ready creator is left out as
  `no_bank_account`: nothing is paid, nothing is faked.
- The build reads every creator with `creator_earnings` rows in one transaction; fine for hundreds
  of creators [inference], each a `LockCreator` round trip.

## Proof
- Part a, unit: `TestDecideRules`, `TestAccountLast4`, `TestOwedMigratedCashRule`,
  `TestBuildOpensOnTheLaoBuildDay` (`internal/payout`); `TestPayoutRoutesNeedPayoutAndApprove`,
  `TestPayoutRoutesPassTheTokenSubject`,
  `TestRoutesMatchContract`, `TestEnumsMatchGo`, `TestMeShowsPermissionsAndPolicy`
  (`internal/server/staff`); `TestLoadAdminDefaults`, `TestLoadAdminRejects`
  (`internal/platform/config`); `TestPayoutAccountAnswers` (`internal/clients/identity`);
  `TestPayoutVocabularyMatchesTheMigration` (`db`); `TestForbiddenEdges`.
- Part a, integration (Postgres): `TestBuildAndApproveOnPostgres`,
  `TestRejectWithdrawAndExpiryOnPostgres`, `TestHeldCreatorLeavesAnOlderBatch`,
  `TestExtraBatchOnPostgres`, `TestSeparatedAccountNumberOnPostgres`,
  `TestMigrationRowsDoNotStartTheCarryClock`, `TestFactsOnPostgres`, `TestPayoutGuardsOnPostgres`
  (also the one-open-line index: a second `open` line is 23505) (`internal/payout/pgrepo`);
  `TestPayoutBatchEndToEnd` (`cmd/admin`, HTTP, signed identity);
  `TestEveryTableHasRuntimeGrants` (`internal/ledger/pgrepo`).
- Part b, unit: `TestWriteCSV`, `TestCheckFile`, `TestLineMoves` (`internal/payout`);
  `TestPayoutTotalMismatch`, `TestBandsMatchRules`, `TestRulesListsEveryRule`,
  `TestEveryRuleHasPlaybook` (`internal/monitor`); the record and export cases of
  `TestPayoutRoutesNeedPayoutAndApprove` (`internal/server/staff`).
- Part b, integration: `TestExportAndRecordOnPostgres` (also another bank with the same last 4
  digits), `TestLineNumbersStayOnPostgres`, `TestMismatchViewOnPostgres`
  (`internal/payout/pgrepo`); `TestPayoutBatchEndToEnd` now downloads the file and records the
  transfer over HTTP (owed goes to 0).
- Each new test was seen failing against a mutated build (rule order, carry month, deadline
  boundary, UTC build day, no hold cancel at approve, no reject cancel, no close, no extra
  candidates, Owed filters, the batch guard, the route permission, the config bound, the signature,
  a 404 read as an error, a missing status in Go). The review-fix tests failed before their fix:
  `last4` taking the last 4 characters, the carry clock counting `migration` and `to_points` rows,
  the one-open-line index dropped from the migration, the bank re-check on the last 4 digits only,
  and `line_no` counted over the rows written this time.
- Part c, unit: `TestBanHoldPortFollowsAppliedEvents`, `TestUserEventRejects` (now with a real
  body and an empty repo after each refusal), `TestUserEventSchemasMatchPayload`,
  `TestUserEventVectors` (`internal/ledger`); `TestBanHold`, `TestWaitingList`, `TestReviewDue`
  (`internal/payout`); `TestLoadRejects`, `TestLoadDefaults`, `TestLoadOverrides` (config); the holds
  rows of `TestPayoutRoutesNeedPayoutAndApprove` and `TestPayoutRoutesPassTheTokenSubject`,
  `TestEnumsMatchGo`, `TestRoutesMatchContract` (`internal/server/staff`);
  `TestPayoutVocabularyMatchesTheMigration` (`db`).
- Part c, integration: `TestHTTPBanHoldsFollowUserEvents` (signed events through cmd/api's
  router as `points_app`: ban opens, older ban changes nothing, newer timed and cheating bans move
  the one hold, unban releases, a late older ban never reopens, a user with no creator cash gets no
  hold) (`internal/ledger/pgrepo`); `TestNewServerHoldsABannedCreator` (`cmd/api`, the real
  wiring); `TestPayoutHoldsEndToEnd` (`cmd/admin`, HTTP as `points_admin`: place without step-up,
  `CREATOR_NOT_FOUND`, held and waiting lists, the held creator left out then paid with
  `released_hold_id`, `DEDUCTION_NOT_APPROVED`, `HOLD_RELEASED`, cancel, audit rows);
  `TestHTTPUnknownBanKindStillBans` (proposal 7 decision: kind `suspended` with `until` is 200,
  bans the user, holds as `ban_unknown` with a review date and no end; kind `null` likewise)
  (`internal/ledger/pgrepo`).
- Part c fail-before: the port called on a stale event, the upsert without `ON CONFLICT`, cmd/api
  without `WithBanHolds`, the schema without the fields, the config bounds, the waiting filter, the
  no-kind mapping, a hold kind missing in Go, the route permissions, and the deduction read without
  its creator each failed the tests above (`until` on another kind, once refused, is now ignored).
  Proposal 7 decision: before it, kind `suspended` answered 422 (`TestHTTPUnknownBanKindStillBans`,
  `TestBanHoldPortFollowsAppliedEvents`, `TestUserEventVectors`), and the old schema refused the
  `null` kind, unknown kind and `until`-on-`cheating` vectors (ajv, draft 2020-12).
- Part d: `bun test` (`payouts.test.ts`: the requester never sees Approve, the action table per
  line, progress, left-out order, flags, file name, release body; `nav.test.ts`: `/payouts` with
  `bp.payout` only; locale key parity); `e2e/payouts.spec.ts` (Playwright against a real cmd/admin
  with the payout routes stood in for: build, approve sends the total shown, download file name,
  plain and confirmed records, holds place and release with the request id, Lao without console
  errors; a plain Paid refused `CREATOR_HELD`, then the confirmed record on the same line).
  Fail-before: Approve shown to the requester, Paid offered before the file; after `CREATOR_HELD`
  the line still offered Paid and no Confirm (the e2e test above, exit 1).
- Commands: `GOFLAGS=-p=3 make check`; `web/` types-diff; `make lint-ci` (k8s);
  `docker compose -f docker/compose.yaml --env-file <docker/.env.example, placeholders filled>
  config`; plan-sync.
