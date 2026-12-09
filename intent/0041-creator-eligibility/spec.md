# Spec: Who earns creator cash, and from when (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6: this change writes no
money, the rules are checked below); intents 0017 and 0018 (per-user version guard, the
`user.earning_changed` pattern); `docs/events.md` §3–§6. Sources and short names as in intent.md
(`docs/spec-source.md`, draft 16 at `tripbuddy-point` `origin/main` `ae8e7fc`, with decision #22).
A value in [brackets] is a setting from the product spec; a value marked **[proposal]** is not in
the spec and says why it was chosen; each one is also an open question in intent.md.

Contract with the other 0b intents: 0042 (pay from views) calls the rule of req. 7 with the Lao day
of `posted_at`; 0043 (payout) reads `creators.payout_ready`; 0044 (Founding Creator guarantee)
reads `founding_from` and `founding_until`; 0046 (migrated creator cash) reads
`creators.payout_ready_first_at`. 0042, 0043, 0044, 0045 and 0046 lock the same `creators` row
first (req. 6). 0043, 0044 and 0046 use the one launch day setting `CREATOR_LAUNCH_DAY` (req. 19).

Build order of the 0b intents: 0041 → 0042 → 0045 → 0043 → 0044 → 0046. Each takes the next free
migration number at build time, renumbers on rebase and runs `make check` after every rebase.

Module ownership: `internal/creator` (this intent) is eligibility only and writes no money;
`internal/creatorcash` (0042) pays from views, closes months, holds and runs the guarantee (0044);
`internal/payout` (0043) owns batches, export and payout rows; `adjust` (0045) owns disputes and
creator cash requests; ledger (0046) the one-off return.

## Requirements

### Event `creator.eligibility_changed`
1. A new event, `creator.eligibility_changed` v1. Its contract stays **planned** until the code
   PR, listed under "Planned" in `docs/events.md` §6. The sender is identity **[proposal:
   intent open question 1]**, through its outbox and signed HTTP relay (Identity ID22,
   `TripBuddy_IdentityService_draft_3.md:644`), to `POST /internal/v1/events`, signed with
   `EVENTS_SECRET` and enveloped like `user.earning_changed` (`docs/events.md` §3, §6). Identity
   writes one outbox row in the same transaction as every change that can change the snapshot
   (req. 17), with `accounts.status_version` bumped. This is identity's design, not its build: the
   built identity has no `earning_changed` producer and publishes its outbox to the Redis stream
   `idn:events` (`tripbuddy-auth` `origin/feature/identity-service`,
   `internal/events/envelope.go:1,12`), so the HTTP relay to points is new identity work.
   ```json
   {
     "event_id": "5d2f7a10-3c4b-4e8f-9a61-2b7c9d0e4f18",
     "type": "creator.eligibility_changed",
     "occurred_at": "2026-12-31T17:20:00Z",
     "data": {
       "user_id": "u_42",
       "version": 15,
       "payout_ready": true,
       "founding_from": null,
       "founding_until": null,
       "target": {
         "month": "2026-12",
         "met": true,
         "followers": 240,
         "followers_target": 100,
         "views_30d": 3150,
         "views_target": 1500
       }
     }
   }
   ```
   The data is the user's **whole** creator state at `version`, not a change. Fields:

   | Field | Rule |
   |---|---|
   | `user_id` | required, 1–128 bytes; the same value as the JWT `sub` |
   | `version` | required, integer ≥ 1 (int64): identity's `accounts.status_version`, the counter identity's design uses for `user.earning_changed` (`identity-schema/00007_earn_eligibility.sql:71-76`; not built), so it only goes up per user (T37) |
   | `payout_ready` | required, boolean. True only when all three hold: 18+; identity KYC level `creator_payout` verified by a reviewer and not wiped (ID checked, name matches the payout bank account, 18+; Spec §5.1 `:247`, `00006_launch_fixes.sql:30-31,51`); consent `creator_terms` accepted and not withdrawn. These are the "basics" of Business §6.1 (`:227`) and §6.3 (`:245`) |
   | `founding_from`, `founding_until` | both null, or both `YYYY-MM-DD` Lao dates with `founding_until` ≥ `founding_from`; the Founding Creator window, both days included. `founding_from` = the later of `CREATOR_LAUNCH_DAY` (req. 19) and the Lao day of the invite (Business `:222`), so it is never before `CREATOR_LAUNCH_DAY`. `founding_until` = `founding_from` + [12 months] − 1 day **[proposal: the spec says only "for [12 months]" (Business `:222`; Spec A `:420`); counting both days makes the window exactly 12 months]**. Null when the user is not a Founding Creator or the invite was revoked |
   | `target` | null (never checked), or the latest month-close result: `month` (`YYYY-MM`, the month that closed), `met` (boolean), `followers` and `views_30d` (integers ≥ 0), `followers_target` (integer ≥ [100]) and `views_target` (integer ≥ [1,500]) (Business `:223`; Spec A `:422`). `met` must equal `followers ≥ followers_target AND views_30d ≥ views_target` |
   | `occurred_at` | RFC 3339 with offset; the time of the change in identity. Same [5 min] / [7 days] window as `post.created`, otherwise 422. Its Lao day is the day this snapshot starts to apply (req. 7) |

2. 422 `VALIDATION_ERROR`, nothing stored: any field missing or of the wrong type, a bad date, only
   one of the two founding dates, `founding_until` before `founding_from`, `founding_from` before
   `CREATOR_LAUNCH_DAY` (identity and points disagree on the launch day), a target below its floor
   or with a negative count, `met` that disagrees with its own numbers. Points re-checks the
   producer's arithmetic at the boundary; the relay dead-letters the event and the producer fixes
   it (`docs/events.md` §2).
3. Idempotency, two layers (`docs/events.md` §5):
   1. `event_id` + body hash in `inbound_events`, as every event: the same id and body replays the
      stored result with `duplicate: true`; the same id with another body is a 422.
   2. Version, per user. `(user_id, version)` already stored → 200 `stale_version`, nothing
      changes. A new version is always stored as history (req. 5). It is `applied` when it is
      higher than the version on the user's `creators` row (req. 6), which then takes its
      `payout_ready`. A new version lower than the row's (a late delivery) is stored in history and
      answered `stale_version`: the current state does not go back. Delivery order never changes
      the end state.
4. The answer is 200 with EventResult (§4): `outcome` `applied` or `stale_version`, `amount` 0, no
   `rule_key`, `entry_id` or `action_day`. No point entry, no wallet change, no `creator_earnings`
   row, nothing in the pull feed (§8).

### What points stores
5. **History** `creator_eligibility`: one row per stored snapshot (every field of req. 1),
   `effective_on` = the Lao day (Asia/Vientiane) of `occurred_at`, `event_id`, `received_at`.
   Append-only (UPDATE, DELETE and TRUNCATE refused by trigger). Kept for good **[proposal: finance
   and disputes (intent 0045) must see why a post did or did not earn; `cmd/retention` deletes
   only inbound payloads, `ops/retention.md`]**.
6. **Creator row** `creators`, one per user: `version` (the highest applied), `payout_ready` (from
   that version), `payout_ready_first_at`, `updated_at`.
   - `payout_ready_first_at` = the earliest `occurred_at` of any stored snapshot with
     `payout_ready = true`. It is set, or moved **earlier** by a late snapshot with an earlier
     `occurred_at`, and **never cleared or moved later**, even when `payout_ready` turns false
     **[proposal: "passing once is enough" is 0046's open question 2 and intent open question 11;
     0046 needs the first time the basics passed, Business `:245`]**.
   - The event handler locks this row `FOR UPDATE` (inserting it first when absent) in the event
     transaction, after the `inbound_events` row.
   - **Lock order: the `creators` row first, except 0042's month advisory lock, which comes
     before it, and, in the event transaction, the `inbound_events` row (and `user_status` for
     0043's ban port).** Everyone who writes or reads owed creator cash locks this row
     (`FOR UPDATE`) before anything else. The lockers: 0042 (its cash writes, including the hold
     release), 0043 (the payout builder, in `user_id` order, and its `user.banned`/`user.unbanned`
     port in `cmd/api`, which takes the lock after `inbound_events` and `user_status`, only when the row
     exists), 0044 (`cmd/guarantee` and the top-up approval, in `user_id` order), 0045 (the
     approval of a creator cash request) and 0046 (the return). No path takes `creators` and then
     `user_status`, and the post earn path never locks `creators`, so there is no cycle.
   - **Who inserts a missing row:** three writers, through `EnsureCreator`: this intent's event
     handler, 0045's approval, and 0046's return (an old creator-points holder usually has no row,
     and their cash must not be forfeited). `EnsureCreator` inserts only `(user_id, updated_at)`
     (`version` 0 and `payout_ready` false are the column defaults; `ON CONFLICT DO NOTHING`), then
     the caller locks the row. The 0043 builder skips a creator with no row.
   - No row, or `version` 0, means "never a creator": not eligible, not payout-ready.

### The rule
7. Pure function in a new module `internal/creator`: `EligibleOn(s *Snapshot, day) Eligibility`
   with `Eligible`, `Basis` (`founding`, `target` or `none`), `Reason` (`not_creator` or empty)
   and the snapshot's `Version`. The adapter passes the **snapshot in force on day d**: the highest
   `version` among the user's rows with `effective_on` ≤ d (none → nil → not eligible,
   `not_creator`).
   - `Basis` = `founding` when `founding_from` ≤ d ≤ `founding_until`; else `target` when `target`
     is not null and `met`; else `none`.
   - `Eligible` = `Basis` ≠ `none`. **`payout_ready` does not gate earning: Business #22** (owner
     2026-12-09, `BuddyPoint_RewardMechanism_draft_16.md:458`; Business §6.1 `:227`, Spec §3.3
     `:206` and §5.1 `:247` now say the same: "creators earn from day 1 and owed cash is held
     until the check passes"). `payout_ready` is read only by 0043 (rule `not_payout_ready` holds
     the cash until it passes) and 0046 (`payout_ready_first_at`). It was a question because,
     before #22, §6.1 `:227` listed verified identity under "Who can earn" and §3.3 `:206` said
     "Creator earnings: 18+" (`tripbuddy-point` `ae8e7fc^`, the text #22 replaced).
   - A Founding Creator needs no target (Business `:222`): `target` is ignored inside the window.
8. Use by intent 0042: the post's creator eligibility is `EligibleOn` for the Lao day of its
   `posted_at`, decided once per post; a post allowed on that day earns to its day 60 whatever
   later snapshots say (Business `:227`: "content already earning continues to its day 60"). The
   same holds when a Founding window ends **[proposal: open question 10]**. 0042
   stores the result on `creator_posts` (`eligible`, `eligibility_basis`, `eligibility_version`)
   with the post's first count and reuses it for later days, so a dispute can show which snapshot
   applied.
9. Month-close timing. A target result applies to new content from the day after the month's last
   day (Business `:223`: "passing → eligible from the next day, failing → new content stops
   earning from the next day"). So the backend runs the check after the last Lao day of the month
   ends and identity sends the snapshot on the 1st Lao day of the next month: its `effective_on`
   is the 1st. A snapshot sent later applies from its own Lao day; content posted between the 1st
   and that day is judged on the previous result ("Areas of concern").
10. Bans do not change eligibility. A banned creator's cash is held by payout (Spec §3.2
    `:194-198`; intent 0043); 0042 refuses a banned creator's days with `user_banned`.

### Staff read view
11. `GET /api/v1/admin/creators` (`bp.read`): creators with a `creators` row of `version` ≥ 1,
    newest `updated_at` first. Query: `basis` (`founding`, `target`, `none`: today's basis),
    `payout_ready` (`true`, `false`), `limit` (the same rule and maximum as
    `GET /api/v1/admin/adjustments`). Bad values → 422 `VALIDATION_ERROR`. Each item:
    `user_id`, `version`, `today` (`date`, `eligible`, `basis`, `reason`; for today's Lao date),
    `payout_ready`, `payout_ready_first_at`, `founding_from`, `founding_until`, `target` (as in the
    event, or null), `updated_at`. The fields other than `payout_ready` come from the highest
    stored version.
12. `GET /api/v1/admin/creators/{user_id}` (`bp.read`): the same item plus `history`: every stored
    snapshot, highest version first, with `effective_on`, `occurred_at`, `received_at` and
    `event_id`. No row → 404 `NOT_FOUND`. Intents 0042–0046 add their own sections to this page.
13. Points dashboard (`web/`, `features/creators`, en + lo, nav entry under the existing groups):
    a creators list with the filters of req. 11 and a creator page with today's status, the
    Founding window, the last target check as "followers 240 / 100, views 3,150 / 1,500" with
    met or not, `payout_ready` and its first date, and the history table. Read-only: there is no
    staff write in this intent (invites are made in identity with a second approver,
    `00005_roles_orgs.sql:25-31`).

### Contract and settings
14. `contracts/events/creator.eligibility_changed.v1.schema.json` with vectors (valid founding,
    valid target, `met` disagreeing with its numbers, one founding date only) checked against the
    real validation; `contracts/http/api.openapi.json` (request schema, `EventResult` unchanged:
    `applied`, `stale_version` already exist); `contracts/http/admin.openapi.json` (req. 11–12) →
    `make openapi`; `docs/events.md` §6 entry from "Planned" to live; `docs/must-test.md` rows.
15. No kill switch **[proposal: the event moves no money; 0042's `creator.earn` switch stops
    paying]**. The only new setting is `CREATOR_LAUNCH_DAY` (req. 19); the target floors and
    percentages are applied by the backend (req. 18), and points checks only the floors (req. 2).
16. No monitor rule in this intent **[proposal]**. A later rule may alert when no target results
    arrive by the 2nd of a month (see "Late month-close check" below; owner: backend lead).

### What other teams deliver (requirements on them, not built here)
17. **Identity** (identity lead):
    - the `creator_payout` KYC level and the `creator_terms` consent, built (designed in
      `00006_launch_fixes.sql:24-31,80-82`; the built service has only `level_1` and `level_2`,
      `tripbuddy-auth/internal/auth/kyc.go:67-70`);
    - a `creator_eligibility` view per account, like `earn_eligibility`
      (`00007_earn_eligibility.sql:14-26`): `payout_ready`, the Founding window from
      `account_roles` role `founding_creator` (`valid_from`, `valid_until`, `revoked_at`;
      `00005_roles_orgs.sql:13-33`), and the latest target result (below);
    - triggers on `account_roles`, `kyc_requests` (level `creator_payout`), `consents`
      (`creator_terms`) and the target results that bump `accounts.status_version` and write one
      outbox row `creator.eligibility_changed` with the whole snapshot, as
      `publish_earning_changed` does (`00007:52-82`). Only for accounts that have or had a creator
      role, a `creator_payout` KYC request or a target result;
    - the same for time-based changes: a KYC wipe (`delete_after`) turns `payout_ready` false. The
      end of a Founding window needs no event (the dates are in the snapshot);
    - a route the backend calls to record a month-close target result per creator and month,
      idempotent on (`user_id`, `month`) (open question 2; identity's `granted_by = 'points'` for
      `target_met`, `00005:19`, becomes the backend).
18. **Backend** (backend lead) **[proposal: open question 2; it owns every input]**:
    - **Targets**, on the first day of each quarter, from the previous calendar month (Business
      `:223`): `followers_target` = max([100], ⌈[1%] × monthly users⌉), monthly users = Spec D.1
      (`:574`; a lower bound until counted opens exist, `:553`); `views_target` = max([1,500],
      ⌈[0.5%] × all qualified Reel views in that month⌉). Fixed for the quarter. Rounded up
      **[proposal: open question 7]**. Until the first recalculation (1 Jan 2027) the targets are
      the floors **[proposal: open question 8]**.
    - **Each creator's numbers**, at each month close, run after the last Lao day ends, for every
      creator with `creator_status = APPROVED` (`app/db/models/user.py:72`, `origin/develop`)
      **[proposal: open question 9]**, Founding Creators included (so a result exists when the
      window ends):
      `followers` = followers (`social_follows`) whose phone is verified at the check
      **[proposal: open question 6]**; `views_30d` = qualified Reel views of the creator's posts
      in the 30 Lao days ending on the month's last day, with the same qualification as
      `creator.views_qualified` (intent 0042) **[proposal: open questions 5 and 7]**. The targets
      used are those of the quarter that holds the closed month.
    - **Data shape** sent to identity per creator and month: `user_id`, `month` (`YYYY-MM`), `met`,
      `followers`, `followers_target`, `views_30d`, `views_target`, all integers, `met` as in
      req. 1. The first check is the 31 Dec 2026 close, on the qualified views counted since launch
      (fewer than 30 days).

### Launch day setting
19. `CREATOR_LAUNCH_DAY`: the one "Phase 0b launch" day of Business §6.1 (`:222`, Founding window)
    and §6.3 (`:245`, migrated cash deadline). A Lao date `YYYY-MM-DD`, **no default**: the later
    of (a) the day 0b is switched on in production and (b) the day identity's `creator_payout` KYC
    and Creator Terms consent go live (before (b) nobody can be `payout_ready`). Planned value
    2026-12-17 **[proposal: Business `:60`, the first launch day; intent open question 4]**.
    - Read by `internal/platform/config` for every binary that handles creator data (`cmd/api` for
      req. 2, `cmd/admin` and the jobs of 0042–0046); a binary that needs it refuses to start when
      it is unset or not a valid date **[proposal]**.
    - `internal/creator` also derives the 6-month deadline of Business `:245` / Spec A `:421`:
      `creator.Deadline(launchDay, loc *time.Location) time.Time` = `CREATOR_LAUNCH_DAY` + 6
      calendar months, at 00:00 in `loc`, clamped to the last day of the month when that day does
      not exist **[proposal: 0046's rule]**. The caller passes the Lao zone (`earn.Lao`,
      `internal/earn/earn.go:9`), so `creator` imports nothing. 0043, 0044 and 0046 use this
      setting and this deadline; no other definition of the launch day exists.
    - Identity computes `founding_from` with the same value; points refuses an event whose
      `founding_from` is earlier (req. 2).

## Design
- **Migration** (the next free number at build time, renumbered on rebase; 00028 is the highest
  on `develop`; build order 0041 first, see top):
  ```sql
  CREATE TABLE creators (
      user_id               text        PRIMARY KEY CHECK (user_id <> ''),
      version               bigint      NOT NULL DEFAULT 0 CHECK (version >= 0),
      payout_ready          boolean     NOT NULL DEFAULT false,
      payout_ready_first_at timestamptz NULL,
      updated_at            timestamptz NOT NULL,
      CHECK (version > 0 OR (NOT payout_ready AND payout_ready_first_at IS NULL)),
      CHECK (NOT payout_ready OR payout_ready_first_at IS NOT NULL)
  );
  CREATE TABLE creator_eligibility (
      user_id          text        NOT NULL REFERENCES creators (user_id),
      version          bigint      NOT NULL CHECK (version > 0),
      effective_on     date        NOT NULL,
      occurred_at      timestamptz NOT NULL,
      payout_ready     boolean     NOT NULL,
      founding_from    date        NULL,
      founding_until   date        NULL,
      target_month     date        NULL CHECK (extract(day FROM target_month) = 1),
      target_met       boolean     NULL,
      followers        integer     NULL CHECK (followers >= 0),
      followers_target integer     NULL CHECK (followers_target >= 100),
      views_30d        bigint      NULL CHECK (views_30d >= 0),
      views_target     bigint      NULL CHECK (views_target >= 1500),
      event_id         text        NOT NULL UNIQUE,
      received_at      timestamptz NOT NULL,
      PRIMARY KEY (user_id, version),
      CHECK ((founding_from IS NULL) = (founding_until IS NULL)),
      CHECK (founding_until >= founding_from),
      CHECK (num_nulls(target_month, target_met, followers, followers_target, views_30d, views_target) IN (0, 6)),
      CHECK (target_met = (followers >= followers_target AND views_30d >= views_target))
  );
  CREATE INDEX creator_eligibility_in_force ON creator_eligibility (user_id, effective_on, version DESC);
  ```
  Append-only triggers on `creator_eligibility` with `money_append_only()` (00014:268-274). The
  floor CHECKs repeat [100] and [1,500]; a change of floor is a new migration (decision #4, open).
- **Grants** are `db/roles.sql` changes, not migration statements: `db/roles.sql` revokes
  everything from `points_app` and `points_admin` (`:15`, `:76`) and is re-run after every migrate
  (`:1`). The changes:
  - `points_app`: SELECT, INSERT on `creator_eligibility`; on `creators` SELECT,
    `INSERT (user_id, updated_at)` (only `EnsureCreator` inserts: this intent's handler and 0046's
    return) and `UPDATE (version, payout_ready, payout_ready_first_at, updated_at)` (the handler's
    `ApplyCreator`; the `updated_at` column also lets every `points_app` locker take
    `SELECT … FOR UPDATE`: 0041, 0042, 0043's ban port, 0044's `cmd/guarantee`, 0046).
  - `points_admin`: SELECT on both (staff routes); `UPDATE (updated_at) ON creators` so its
    lockers can take `FOR UPDATE` (0043's builder and record, 0044's approval, 0045);
    `INSERT (user_id, updated_at) ON creators` **[proposal: lets 0045's approval insert a missing
    row before locking it]**.
  - What the database enforces: no `points_admin` caller can make a creator payout-ready (its
    INSERT leaves `version` 0 and `payout_ready` false, and it has no UPDATE on those columns).
    Within `points_app` it is a code rule: only `ApplyCreator` writes `payout_ready`, because
    0042's jobs, `cmd/guarantee` and 0046's return run as the same role.
  - 0043, 0044, 0045 and 0046 cite these grants and add none on `creators`.
- **Queries** (`db/queries/creator.sql`, sqlc package `creatordb`): `EnsureCreator` (inserts only
  `(user_id, updated_at)`, `ON CONFLICT DO NOTHING`), `LockCreator` (`FOR UPDATE`),
  `InsertSnapshot` (`ON CONFLICT (user_id, version) DO NOTHING`, `:execrows`), `ApplyCreator`
  (version, `payout_ready`,
  `payout_ready_first_at = LEAST(…)` when the snapshot is ready), `SnapshotInForce(user_id, day)`,
  `LatestSnapshot`, `ListCreators`, `CreatorHistory`.
- **Code** (module first, ARCHITECTURE.md): new module `internal/creator`: `Snapshot`,
  `Validate` (req. 2), `EligibleOn` (req. 7), `Deadline` (req. 19), table tests for them;
  `pgrepo` (`creatordb`); `handler` for req. 11–12. It writes no money and imports no other
  module: the Lao zone is passed in. The ledger port computes `effective_on` (the Lao day of
  `occurred_at`) and passes `CREATOR_LAUNCH_DAY` to `Validate`; callers pass the Lao day to
  `EligibleOn`; the staff handler gets the zone from `cmd/admin` for "today".
- **Module edges** (service packages; `internal/arch_test.go` `TestForbiddenEdges`):

  | Module | May import (new edges in bold) |
  |---|---|
  | `creator` (0041) | nothing |
  | `creatorcash` (0042, 0044) | **creator**, **earn**, **audit** |
  | `adjust` (0045) | ledger, audit, earn (existing), **creatorcash**, **creator** |
  | `payout` (0043) | **creator**, **audit** |
  | `ledger` (0046) | earn (existing), **creator** |

  - **Creator events reach their module through ports, not imports.** The ledger's event handler
    (`internal/ledger` `eventTypes`, `service.go:110`) gets `creator.eligibility_changed` and
    `creator.views_qualified` through a narrow port called inside the event transaction, wired
    in `cmd/api`. 0043's ban port is reached the same way: `cmd/api` passes a factory
    `func(pgx.Tx) ledger.BanHolds` that `ledger/pgrepo`'s transaction repo calls with its event
    transaction (package `internal/ledger` never sees a `pgx.Tx`, `TestDomainStaysPure`). There is
    no `ledger → creatorcash` or `ledger → payout` edge.
  - **The writer rule.** Each adapter inserts only the `creator_earnings` kinds its module owns,
    with its own sqlc queries: `creatorcash/pgrepo` writes `post_day`, `month_close`,
    `guarantee_topup`, `hold_release`, `adjustment` and `fraud_deduction` (0045's approval runs
    `creatorcash` service calls inside `adjust/pgrepo`'s transaction through
    `creatorcash/pgrepo.WithTx`, the pattern of `ledger/pgrepo.WithTx` + `ApplyAdjustment`);
    `payout/pgrepo` writes `payout`; `ledger/pgrepo` writes `migration` (exists) and `to_points`.
    `creator/pgrepo` writes no `creator_earnings` row. This is not a departure, so no
    ARCHITECTURE.md entry is needed.
  - **The `creators` row lock** lives in `creator/pgrepo` (`EnsureCreator`, `LockCreator`). Other
    adapters call it; adapter → adapter is allowed. `EnsureCreator` callers: this intent's
    handler, 0045's approval and 0046's return (req. 6); 0043 only locks and skips a missing row.
  - **The deadline function** (req. 19) lives only in `creator`; 0043 and 0046 call it.
  - Only `cmd/*` wires the adapters.
- **Order inside the event transaction**: `inbound_events` row → `EnsureCreator` →
  `LockCreator` → `InsertSnapshot` (0 rows → `stale_version`) → `ApplyCreator` when the version is
  higher, else only `payout_ready_first_at` may move earlier → `complete`.

## Money and security check
- 1 Append-only: `creator_eligibility` by trigger; `creators` is a cache of the history (version,
  flag, first time), rebuildable from it. No `point_entries` or `creator_earnings` row is written.
- 2 Never below 0: no amount moves.
- 3 Unique keys: `event_id` (inbound and history), PK (`user_id`, `version`); a retry or a replay
  changes nothing.
- 4 One transaction: inbound event, creator row lock, history row, creator row update.
- 5 Integers: counts and targets are integers; no LAK here.
- 6 Lao day: `effective_on` and the Founding dates are Lao dates; times are stored UTC.
- Who can trigger it: only the holder of `EVENTS_SECRET`, with a single-use nonce
  (`RequireSigned`, intent 0015). Staff read with `bp.read`; no staff write. No personal data: a
  user id, one flag, two dates and six numbers. Every event is in `inbound_events`, every snapshot
  in the history with its `event_id`.

## Areas of concern
- **Cash accrues before the identity check** (Business #22, `:458`; req. 7). Creators who never
  pass the check still have cash owed in `creator_earnings`; 0043 holds it (`not_payout_ready`)
  and 0046 decides what happens to migrated cash. Owner: product owner + Legal (KYC, Business
  §11.1 `:467`).
- **Two systems must build first.** Nothing earns until identity has the `creator_payout` level,
  the Creator Terms consent, the producer and a signed HTTP relay to points (it publishes only to
  Redis `idn:events` today), and the backend has the month-close check. Owner: identity lead,
  backend lead.
- **Identity's own design disagrees on where creator data lives.** Its schema puts creator roles
  in identity with `granted_by = 'points'` for targets (`00005:3-4,19`), while its non-goals keep
  "creator data" in the backend (`TripBuddy_IdentityService_draft_3.md:135`). The owner's
  2026-12-09 decision (points learns eligibility, it does not compute it) leaves the producer open
  (open questions 1, 2). Owner: tech lead + identity lead.
- **A late snapshot after a post was decided.** 0042 decides a post once, from the snapshot in
  force for its `posted_at` day as stored at that moment. A snapshot for the same day that
  arrives later (relay lag, dead-letter) does not change that decision. 0042 decides only when the
  day after posting is finished, so the window is small. A wrong result is fixed through a
  dispute (0045). Owner: tech lead.
- **Late month-close check.** If the backend's check or identity's event slips past the 1st,
  content posted on the 1st judged on the previous result (req. 9): a creator who just failed may
  earn a day or two more, one who just passed may lose a day or two. Owner: backend lead.
- **Targets on a lower bound.** Monthly users from Spec D.1 count users who did something, not
  app opens (`:553`), so the follower target is lower than intended until counted opens exist.
  Owner: BD.
- **Photo-only creators** cannot meet a views target that counts Reel views only (open question
  5). Owner: BD.
- **T41** (owner 2026-11-27): a creator can never also be a vendor or sponsor member; identity's
  trigger enforces it (`00007:28-48`). Points does not cross-check `earn_eligibility` for cash.
  Owner: identity lead.
- **Legal** (Business §11.1 `:466-468`): e-money status of creator cash, creator KYC and tax block
  0b. Nothing here pays. Owner: Legal + Finance.

## Open questions carried from intent.md
1. Sender of the event: identity (default) or backend. Tech lead + identity lead + backend lead.
2. Who computes the targets and where the result is stored: backend computes, identity stores
   (default). Tech lead + backend lead.
3. Identity check gates earning or only payout: **decided, Business #22** (owner 2026-12-09,
   `:458`): payout only. Business §6.1 `:227`, Spec §3.3 `:206` and §5.1 `:247` now say the same.
4. The value of `CREATOR_LAUNCH_DAY` (planned 2026-12-17). Product owner.
5. Views target counts Reel views only (default) or photo clicks too. BD (decision #4).
6. Followers counted at the check, phone verified then (default). BD.
7. Rounding up; 30 Lao days ending on the month's last day; previous calendar month for the 0.5%
   (defaults). BD.
8. First check at the 31 Dec 2026 close with the floor targets (default). BD.
9. Only backend `creator_status = APPROVED` creators are checked; an invite implies approval
   (default). Product owner + backend lead.
10. A post allowed on its publication day earns to day 60 after a Founding window ends
    (default). Product owner.
11. `payout_ready_first_at` never cleared or moved later: passing once is enough (default; 0046
    open question 2). Product owner.
