# Spec: Migrated creator cash: paid or back to points (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6); intents 0025, 0028, 0037,
0041, 0042, 0043, 0045; spec source `docs/spec-source.md` (draft 16, tripbuddy-point `ae8e7fc`;
every spec-repo line below is at that commit). Values in [brackets] are settings; values marked
**[proposal]** are not in the spec and wait for the owner named in intent.md.

Build order for step 0b: 0041 → 0042 → 0045 → 0043 → 0044 → 0046. Each code PR takes the next free
migration number at build time, renumbers on rebase, and runs `make check` after every rebase.

## Requirements
1. **Build gate [proposal].** The code PR starts only when the production import has written at
   least one `creator_earnings` row with `kind = 'migration'`
   (`wallet_migrations.creator_lak_carried > 0`, migration 00019). With none, nothing below is
   built, and the intent closes with the policy answers and the spec text changes (Areas of
   concern).
2. **Deadline.** The 0b launch day is intent 0041's setting `CREATOR_LAUNCH_DAY` (Lao date, no
   default; the later of the day 0b is switched on in production and the day identity's
   `creator_payout` KYC and Creator Terms consent go live; planned 2026-12-17 **[proposal]**).
   0043 and 0044 read the same setting; there is no other definition. The deadline function lives
   only in module `creator` (0041), computed from `CREATOR_LAUNCH_DAY`; 0043 and 0046 call it.
   The rule it applies is this intent's: `CREATOR_LAUNCH_DAY` + [6] calendar months (Spec A,
   `BuddyPoint_Spec_draft_16.md:421`), at 00:00 Asia/Vientiane **[proposal]**. When the target
   month is shorter, it is that month's last day **[proposal]**. Example: launch day 2026-12-17
   gives a deadline of 2027-06-17 00:00 Lao time, which is 2027-06-16T17:00:00Z; 2027-06-16 is
   the last day to qualify.
3. **Qualified in time.** A user qualified in time when 0041's `creators.payout_ready_first_at` is
   set and is before the deadline. `payout_ready` is 18+, KYC `creator_payout` and Creator Terms
   accepted (`BuddyPoint_Spec_draft_16.md:247`). No `creators` row, or `version` 0, means never
   qualified.
4. **Paid half (no new code here).** The migrated cash of a user who qualified in time is part of
   the amount they are owed and is paid by 0043's payout once it reaches the [100,000 LAK] minimum
   (or by 0043's carry-over rule) (`BuddyPoint_Spec_draft_16.md:247-248`). Requirements on other
   intents:
   - **0041:** `payout_ready_first_at` is the earliest `occurred_at` of any snapshot with
     `payout_ready` true. It is never cleared or moved later; a late snapshot may move it earlier
     (0041 req. 6). The `creator.eligibility_changed` handler locks the `creators` row
     `FOR UPDATE`. This run relies on 0041's `db/roles.sql` grants to `points_app` on `creators`
     (0041 spec, Grants): SELECT, `INSERT (user_id, updated_at)` (for `EnsureCreator`) and
     `UPDATE (version, payout_ready, payout_ready_first_at, updated_at)`, whose `updated_at`
     column lets it take the `FOR UPDATE` lock.
   - **0043:** the payout builder locks the `creators` row `FOR UPDATE` (in `user_id` order)
     before it reads the amount owed. From the deadline on, it leaves out the `migration` row
     amount of a creator who did not qualify in time (req. 3) and has no `to_points` row. That
     cash belongs to points now.
   - **0045:** a creator cash approval locks the same `creators` row before it writes, so a
     correction cannot slip between this run's balance read and its insert. If 0045 keeps a
     trigger that limits which kinds `points_app` may write, `to_points` is on its list.
5. **Return run.** A command, dry run by default, writes nothing before the deadline + [7 days]
   **[proposal]**. The 7 days are the event window of `docs/events.md` §4 (`:105`: `occurred_at`
   more than [7 days] old is refused). So every eligibility event that occurred before the deadline
   has arrived or been refused before any return is written. A user is **due** when all of these
   hold:
   - they have a `migration` row and no `to_points` row;
   - they did not qualify in time (req. 3);
   - they are not banned (`user_status.banned`, intent 0017; Spec §3.2: creator earnings are held
     while banned, `BuddyPoint_Spec_draft_16.md:194-198`);
   - they are not deleted (`user_status.deleted_at` NULL, intent 0043 req. 14) **[proposal]**: the
     cash stays for 0043's deletion rule (Spec §3.2 `:195`). `points_app` reads the new column
     through its existing table grant on `user_status` (`db/roles.sql:35`). Until 0043 lands there
     is no `deleted_at` column, and this check is left out;
   - they have no open 0043 hold (`creator_payout_holds` row with `released_at` NULL, intent 0043
     req. 13): the cash is held, for example for fraud review, and points spendable at once would
     defeat the hold. `points_app` has SELECT on that table (0043 spec, Grants, in
     `db/roles.sql`);
   - they have no open payout line (0043's batch, pending or approved, transfer not recorded; read
     from `creator_payout_lines`);
   - the amount of req. 6 is above 0.

   `earn_eligibility.can_earn = false` does not stop a return **[proposal]**: the user gets back
   value they already own, and the import entry ignored eligibility too. Each skip is counted by
   reason. A skipped user is due on a later run once the reason is gone. A re-run finds every
   returned user already done.
6. **Amount.** `returned_lak = min(migration row amount, sum of all the user's creator_earnings
   rows)`, read under the locks of req. 9. A `fraud_deduction` or an earlier change can only lower
   it. Non-migration cash, if any, stays cash. `points = ceil(returned_lak / 10)` =
   `(returned_lak + 9) / 10` in integers (10 LAK a point,
   `BuddyPoint_RewardMechanism_draft_16.md:245`; rounding up **[proposal]**, intent.md question 4).
   `rounding_lak = points × 10 − returned_lak`, 0 to 9. A `points` value above 2,147,483,647
   (`point_entries.amount` is an integer) fails the run. It cannot happen for an amount the import
   accepted.
7. **Cash row**, in `creator_earnings`:
   - kind `to_points` (added by intent 0042's migration, Design), `amount_lak = −returned_lak`,
     `idempotency_key = 'to_points:' || user_id` (one per user, like `migration:<user_id>`);
   - `approval_id` NULL **[proposal]** (system rule, intent.md question 5);
   - `reason` "Migrated creator cash not claimed in time, returned as points";
   - `created_by = 'system'`, `created_at` = run time.

   The cash balance from the migration goes to exactly 0. Rounding never leaves 1 to 9 LAK behind.
8. **Point entry**, in `point_entries`:
   - `type earn`, `category admin`, `amount = points`, `funded_by tripbuddy`, `spendable_after`
     NULL (not locked, like the import entry);
   - `source_type migrated_cash` **[proposal]**, `source_id` = user id;
   - `rule_key migrated_cash:<user_id>:earn:<user_id>:1` (B.1 format,
     `BuddyPoint_Spec_draft_16.md:485`);
   - `action_day` = Lao day of the run;
   - `reason` code `migrated_cash_points` **[proposal]**; History shows "Old creator cash returned
     as points" (backend and app text).

   It does not count toward the [150]/day limit: category `admin` is not a counting category
   (`internal/earn/settings.go:35`), the same as the import
   (`BuddyPoint_RewardMechanism_draft_16.md:93`).
   It is activity, so `last_activity_at` = run time and the [12]-month expiry starts again
   (`BuddyPoint_Spec_draft_16.md:504`). With `ledger.funder_shadow` on, the shadow credits
   `user:{id}:tripbuddy` from `budget:system` as for the import entry (`creditSource`,
   `internal/ledger/shadow.go:337`). No category budget is drawn (`drawBudget`, `:146`).
9. **One transaction per user, lock order:**
   1. `creator/pgrepo.EnsureCreator` (inserts only `(user_id, updated_at)`; `version` and
      `payout_ready` take their column defaults; `ON CONFLICT DO NOTHING`), then
      `creator/pgrepo.LockCreator` (`FOR UPDATE`). A user with no row is the usual case here (an
      old creator-points holder who never applied), so the run inserts the row rather than skip
      the user: skipping would forfeit the cash, and returning without the lock could race a 0045
      approval. The inserters of a missing row are 0041's handler, 0045's approval and this run;
      0043's builder skips a creator with no row. All lockers take this row first;
   2. the wallet row `FOR UPDATE`;
   3. re-read req. 5 and req. 6 under these locks;
   4. write the cash row, the entry, the wallet update, the shadow and the record (req. 10).

   A `to_points` key or `rule_key` that already exists means "already returned". The run skips the
   user and writes nothing (AGENTS: a unique violation is not an error).
10. **Record** `migrated_cash_returns`, one row per user, append-only, mirroring `wallet_migrations`
    (00019). It holds the user, `migration_lak`, `returned_lak`, `points`, `launch_day`,
    `deadline`, `creator_earning_id`, `entry_id` and `returned_at`. CHECKs and a guard trigger make
    a wrong record impossible to commit (Design).
11. **Dry run output** (JSON log lines, as `/import-wallets`):
    - totals: users due, `returned_lak`, `points`, `rounding_lak`, the deadline used;
    - skips by reason: qualified in time, banned, deleted, held (open 0043 hold), open payout
      line, nothing owed, already returned;
    - one line per due user (internal `user_id`, migration LAK, balance, returned LAK, points), so
      finance can check the list and the app lane can send reminders.

    With `RETURN_APPLY=true` the run writes, then checks every record against its rows (req. 10
    relations) and exits 1 on any difference. Nothing is applied before finance has signed off the
    dry-run totals (runbook).
12. **Monitor.** `v_earn_entries` leaves out `source_type = 'migrated_cash'` as it does
    `migration` (00019:70-74), so the return never pages `points_spike` or `points_day_high`
    **[proposal]**, intent.md question 7. The entry is type `earn`, so `v_admin_entries` (type
    `admin`, 00018:40) and `unapproved_admin_change` do not see it.
13. **B.0 check unaffected.** `WalletMigrationStates` sums only `source_type = 'migration'` entries
    and `kind = 'migration'` rows (`db/queries/ledger.sql:169-178`), so a re-run of
    `/import-wallets` still passes after a return. This is why the entry gets its own `source_type`
    and not `migration`.
14. **Report.** The monthly report's creator cash owed (D.9c, the sum of `creator_earnings` rows)
    drops by `returned_lak`. The points show under earned `admin` for the Lao month of the run,
    like the import (`ops/wallet-migration.md`, "What finance gets").
    Deleted users are skipped (req. 5, intent 0043 req. 14), so their migrated cash stays in the
    cash owed until 0043's deletion rule settles it.
15. **Payout-only gate** (Business #22, owner 2026-12-09,
    `BuddyPoint_RewardMechanism_draft_16.md:458`, tripbuddy-point `ae8e7fc`; 0041 open question
    3). Earning ignores `payout_ready` (Spec §5.1 `:247`), so a creator not payout-ready by the
    deadline may hold view cash (`post_day`, `month_close`) besides the migrated cash; 0043's
    `not_payout_ready` holds it. Req. 6 returns only min(migrated LAK, balance); the view cash
    stays cash and waits for 0043.

## Design
- **Migration of this intent** (next free number at build time; build order above). It never
  edits 00014 and does **not** redefine the `creator_earnings` CHECKs.
  - Kind `to_points` comes from intent 0042's one migration "creator cash kinds and switches",
    which redefines the CHECKs once with every new 0b kind. The rules 0046 needs from it:
    `to_points` in the kind list; `amount_lak < 0`; not in the approval list (`approval_id` NULL);
    in the reason list (reason ≥ 5 characters); `created_by = 'system'`; key
    `to_points:<user_id>`. 0042 req. 22 (`creator_earnings_to_points`) holds the key and
    `created_by = 'system'`; this intent's guard trigger below repeats the key check for the
    record. The `post_day`, `month_close` and `payout` CHECKs already force the other columns
    NULL.
  - `migrated_cash_returns`:
    - columns `user_id text PRIMARY KEY`, `migration_lak bigint > 0`,
      `returned_lak bigint > 0 CHECK (returned_lak <= migration_lak)`,
      `points integer CHECK (points = (returned_lak + 9) / 10)`, `launch_day date`,
      `deadline timestamptz`, `creator_earning_id bigint UNIQUE REFERENCES creator_earnings`,
      `entry_id bigint UNIQUE REFERENCES point_entries`,
      `returned_at timestamptz CHECK (returned_at >= deadline)`;
    - a guard trigger, as `wallet_migrations_guard` (00019:29-47). The cash row must be the
      user's `to_points` row with `amount_lak = −returned_lak` and key `to_points:<user_id>`. The
      entry must be the user's `migrated_cash` earn with `rule_key` as in req. 8,
      `amount = points`, category `admin`, `spendable_after` NULL. The user's `migration` row must
      equal `migration_lak`;
    - `money_append_only` triggers (UPDATE, DELETE, TRUNCATE).
  - `v_earn_entries`: `WHERE type = 'earn' AND source_type NOT IN ('migration', 'migrated_cash')`.
  - Down: drops the table and restores the 00019 view.
- **Grants** (`db/roles.sql` changes; no migration holds a GRANT, and `db/roles.sql` is re-run
  after every migrate): `points_app` gets SELECT, INSERT on `migrated_cash_returns`, and
  `points_report` gets SELECT on it (finance). `points_app` already has INSERT on
  `creator_earnings` (`db/roles.sql:139`), on the ledger, and SELECT, INSERT, UPDATE on
  `user_status` (`db/roles.sql:35`, which covers 0043's new `deleted_at` column). It relies on
  0041's `db/roles.sql` grants on `creators` (req. 4) and on 0043's `db/roles.sql` SELECT grants
  to `points_app` on `creator_payout_holds` (open holds) and `creator_payout_lines` (open payout
  lines, req. 5) (0043 spec, Grants).
- **Code** (tech lead decides, intent.md question 9; proposed): the ledger module, next to
  `Migrator` (`internal/ledger/migration.go`). It has a pure `PlanReturn(migrationLAK, balanceLAK)
  (returnedLAK, points)` with table tests, and `Returner.Run(ctx, opts{LaunchDay, Apply})`. It
  calls `creator`'s deadline function, and its adapter calls `creator/pgrepo.EnsureCreator` and
  `LockCreator` (adapter → adapter is allowed). `ledger/pgrepo` gets its own sqlc queries
  (`db/queries/ledger.sql`): due users, balance, insert `to_points`, insert record, record check.
- **Module edges** (0b table, the same in every 0b spec; `internal/arch_test.go`
  `TestForbiddenEdges`):

  | Module | May import (new edges in bold) |
  |---|---|
  | `creator` (0041) | nothing |
  | `creatorcash` (0042, 0044) | **creator**, **earn**, **audit** |
  | `adjust` (0045) | ledger, audit, earn (existing), **creatorcash**, **creator** |
  | `payout` (0043) | **creator**, **audit** |
  | `ledger` (0046) | earn (existing), **creator** |

  0046 adds `ledger → creator`, for the deadline function and the `creators` lock. The writer rule:
  each adapter inserts only the `creator_earnings` kinds its module owns, with its own sqlc
  queries. `ledger/pgrepo` owns `migration` (exists) and `to_points`. This follows the rule and is
  not a departure, so ARCHITECTURE.md needs no entry.
- **Command:** `cmd/return-migrated-cash` **[proposal]**, role `points_app` (`DATABASE_URL`), env
  `CREATOR_LAUNCH_DAY` and `RETURN_APPLY` (as `cmd/expire`: dry run unless true). It takes no
  arguments and runs as a one-off, like `/import-wallets`. There is no `-apply` flag. Ops re-runs
  it for users skipped as banned, deleted, held or with an open payout line. It is not scheduled.
- **Runbook** `ops/migrated-cash.md`:
  - finance confirms `CREATOR_LAUNCH_DAY` and Decision #13;
  - the dry run on the deadline + 7 days;
  - finance signs off the totals and the list (pasted in the release ticket);
  - `RETURN_APPLY=true`;
  - verify: exit 0, `/reconcile` exits 0, the monitor stays quiet;
  - re-runs for skipped users.
- **No endpoint, no event, no kill switch [proposal].** The command only runs by hand. The
  dry run plus finance's sign-off is the gate. `payout.all` (`ops/kill-switches.md:19`) is not
  involved: nothing is paid out.
- **Contracts:** none. History reads the entry's `reason` code; the backend and app add the text.

## Money and security check
- **Append-only:** `point_entries`, `creator_earnings` and `migrated_cash_returns` are append-only
  (triggers, 00001, 00014:285-291, new). The return adds a negative cash row. It changes no
  `migration` row.
- **Never below 0:** the wallet only grows. The creator's cash balance never goes below 0:
  `returned_lak` ≤ the balance read under the `creators` lock that 0043's payout and 0045's
  approval also take first, and the payout leaves this cash out (req. 4).
- **Unique keys:** `rule_key` and `idempotency_key` are unique, and the record's PK is `user_id`. A
  re-run or a crashed run returns once.
- **One transaction:** the creators lock, the wallet lock, the cash row, the entry, the wallet
  update, the shadow and the record share one transaction. Both ledgers are in the points
  database.
- **Integers:** `bigint` LAK, `integer` points; no floats.
- **Lao day:** the deadline is 00:00 Asia/Vientiane, and `action_day` is the Lao day. Times are
  stored UTC.
- **Who:** only ops, running the command with the runtime role, after finance's sign-off. No staff
  or app endpoint. Each row carries `created_by = 'system'` and the record holds the deadline it
  used. A wrong `CREATOR_LAUNCH_DAY` shows on every record, and finance checks the date first.

## Areas of concern
- **Spec B.3 vs Spec §5.1 and Business §6.3.** The conflict is inside the Spec: §5.1 says migrated
  cash of creators who never qualify "goes back to points" (`BuddyPoint_Spec_draft_16.md:247`),
  B.3 says no endpoint converts one into the other (`:510`); Business agrees with §5.1
  (`BuddyPoint_RewardMechanism_draft_16.md:245`). This is the only place cash becomes points. The
  proposed answer and the B.3 text are in intent.md question 1 (pending owner decision). Owner:
  product owner, with Finance and Legal.
- **"Every manual change to a creator_earnings row" needs two approvers**
  (`BuddyPoint_Spec_draft_16.md:308`, A `:451`). The return is read as a system row, like
  `post_day` and `month_close`, which need none (00014:257). If the owner reads it as a manual
  change, each return becomes a two-person creator cash request of intent 0045 (`adjustment` with
  `approval_id`), and `to_points` is not used. That flow is proposed in 0045, not built. Owner:
  product owner and Finance.
- **E-money** (Decision #10, `draft_16/Decisions.md:59`; Business §11.1). Value moves from cash
  owed into closed-loop points, never the other way. Whether that changes the e-money answer
  for points is Legal's call. Owner: Legal.
- **Spec text to change with the decision.** B.3 (the exception). Spec §6 P1 spike rule "excluding
  source_type `migration`" (`:297`) adds `migrated_cash`. Business §3 "Not counted" (`:93`) adds
  the return. Appendix A `:421` names the deadline definition. Owner: product owner (spec repo).
- **The clock may start before creators can qualify.** Identity has built only KYC `level_1` and
  `level_2`, not `creator_payout` (`tripbuddy-auth/internal/auth/kyc.go:51-212`). This is why
  0041's `CREATOR_LAUNCH_DAY` is the later of the 0b switch-on and identity's check going live.
  Owner: product owner, identity lead.
- **Ban type.** `user.banned` carries no reason today (`docs/events.md` §6); 0043 proposes
  `ban_kind`. Either way, a cheating ban and a timed ban both skip the return until unban.
  Cancelling cash after a confirmed cheating ban is the ban-hold work (0043), not this return.
  Once that cash is cancelled, req. 6 gives 0 and the user is never returned. Owner: product
  owner.
- **Deletion.** Points has no deletion signal until 0043's `user.deleted` lands. Before that, a
  user deleted before the run still gets points, which the deletion rule then loses after [30]
  days (`BuddyPoint_Spec_draft_16.md:195`). After it, deleted users are skipped (req. 5). Owner:
  intent 0043 (deletion payout).

## Open questions carried from intent.md
1. Spec B.3 exception, one way, system only (product owner, Finance, Legal).
2. "Qualifies" = `payout_ready` once before the deadline (product owner).
3. Deadline = 0041's `CREATOR_LAUNCH_DAY` + 6 calendar months at 00:00 Lao time, clamped to the
   month end (product owner).
4. Round up to a whole point (Finance).
5. Automatic per row, finance signs off the run (product owner, Finance).
6. Skip banned and deleted users; return to users who may not earn (product owner).
7. Leave the return out of the spike rules (product owner).
8. Decision #13 confirmed before the run with `RETURN_APPLY=true` in production (Finance).
9. Ledger module, its own queries (tech lead).
10. Reminders [30] and [7] days before, app lane (product owner).

Decided (owner, 2026-12-09, Business #22): `payout_ready` gates payout only, not earning (req. 15).
