# Spec: Migrated creator cash: paid or back to points (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6); intents 0025, 0028, 0037,
0041, 0043; spec source `docs/spec-source.md` (draft 16). Values in [brackets] are settings; values
marked **[proposal]** are not in the spec and wait for the owner named in intent.md.

## Requirements
1. **Build gate [proposal].** The code PR starts only when the production import has written at
   least one `creator_earnings` row with `kind = 'migration'`
   (`wallet_migrations.creator_lak_carried > 0`, migration 00019). With none, nothing below is
   built, and the intent closes with the policy answers and the spec text changes (Areas of
   concern).
2. **Deadline.** `CREATOR_LAUNCH_DAY` **[proposal]** (env of the return command, `YYYY-MM-DD`, no
   default) is the Phase 0b launch day as defined in intent.md question 3. The deadline is
   `CREATOR_LAUNCH_DAY` + [6] calendar months (Spec A, `BuddyPoint_Spec_draft_16.md:421`), at
   00:00 Asia/Vientiane. When the target month is shorter, it is that month's last day
   **[proposal]**. Example: launch day 2026-12-17 gives a deadline of 2027-06-17 00:00 Lao time,
   which is 2027-06-16T17:00:00Z.
3. **Qualified in time.** A user qualified in time when 0041's `creators.payout_ready_first_at` is
   set and is before the deadline. `payout_ready` is 18+, KYC `creator_payout` and Creator Terms
   accepted (`BuddyPoint_Spec_draft_16.md:247`). No `creators` row means never qualified.
4. **Paid half (no new code here).** The migrated cash of a user who qualified in time is part of
   the amount they are owed and is paid by 0043's payout once it reaches the [100,000 LAK] minimum
   (or by 0043's carry-over rule) (`BuddyPoint_Spec_draft_16.md:247-248`). Requirements on other
   intents:
   - **0041:** `payout_ready_first_at` is the `occurred_at` of the first event that makes
     `payout_ready` true. It is never cleared or moved. The `creator.eligibility_changed` handler
     locks the `creators` row `FOR UPDATE`.
   - **0043:** the payout builder locks the `creators` row `FOR UPDATE` before it reads the amount
     owed. From the deadline on, it leaves out the `migration` row amount of a creator who did not
     qualify in time (req. 3) and has no `to_points` row. That cash belongs to points now.
5. **Return run.** A command, dry run by default, writes nothing before the deadline + [7 days]
   **[proposal]**. The 7 days are the event window of `docs/events.md` §3 (`occurred_at` at most 7
   days back). So every eligibility event that occurred before the deadline has arrived or been
   refused before any return is written. A user is **due** when all of these hold:
   - they have a `migration` row and no `to_points` row;
   - they did not qualify in time (req. 3);
   - they are not banned (`user_status.banned`, intent 0017; Spec §3.2: creator earnings are held
     while banned, `BuddyPoint_Spec_draft_16.md:191-197`);
   - they have no open payout line (0043's batch, pending or approved, transfer not recorded);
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
   - new kind `to_points`, `amount_lak = −returned_lak`, `idempotency_key = 'to_points:' || user_id`
     (one per user, like `migration:<user_id>`);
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
   1. the `creators` row `FOR UPDATE` when it exists (0041 and 0043 lock it first too);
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
    - skips by reason: qualified in time, banned, open payout line, nothing owed, already returned;
    - one line per due user (internal `user_id`, migration LAK, balance, returned LAK, points), so
      finance can check the list and the app lane can send reminders.

    `-apply` writes, then checks every record against its rows (req. 10 relations) and exits 1 on
    any difference. Nothing is applied before finance has signed off the dry-run totals (runbook).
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

## Design
- **Migration** (next free number when the code is written; 00029 on today's `develop`, and 0b
  intents 0041 to 0045 add their own). It never edits 00014.
  - `creator_earnings`: drop and re-add the kind CHECK (`creator_earnings_kind_check`) with
    `to_points`. Re-add `creator_earnings_sign_by_kind` with `kind = 'to_points' AND amount_lak <
    0`. Re-add `creator_earnings_reason` with `to_points` in its list. Add
    `creator_earnings_to_points CHECK (kind <> 'to_points' OR idempotency_key = 'to_points:' ||
    user_id)`. `creator_earnings_approval` stays as it is: `to_points` is not in its list, so
    `approval_id` must be NULL. The `post_day`, `month_close` and `payout` CHECKs already force
    the other columns NULL. The 00021 precedent (`kill_switches_key_check`) re-adds a CHECK the
    same way. Intent 0044 adds kind `guarantee_topup` by redefining the same CHECKs: whichever
    migration merges second keeps every kind.
  - `migrated_cash_returns`:
    - columns `user_id text PRIMARY KEY`, `migration_lak bigint > 0`,
      `returned_lak bigint > 0 CHECK (returned_lak <= migration_lak)`,
      `points integer CHECK (points = (returned_lak + 9) / 10)`, `launch_day date`,
      `deadline timestamptz`, `creator_earning_id bigint UNIQUE REFERENCES creator_earnings`,
      `entry_id bigint UNIQUE REFERENCES point_entries`,
      `returned_at timestamptz CHECK (returned_at >= deadline)`;
    - a guard trigger, as `wallet_migrations_guard` (00019:29-47). The cash row must be the
      user's `to_points` row with `amount_lak = −returned_lak`. The entry must be the user's
      `migrated_cash` earn with `rule_key` as in req. 8, `amount = points`, category `admin`,
      `spendable_after` NULL. The user's `migration` row must equal `migration_lak`;
    - `money_append_only` triggers (UPDATE, DELETE, TRUNCATE).
  - `v_earn_entries`: `WHERE type = 'earn' AND source_type NOT IN ('migration', 'migrated_cash')`.
  - Down: drops the table and the view change. It fails while a `to_points` row exists: the old
    kind CHECK refuses it, and money rows are never deleted.
- **Grants** (`db/roles.sql`): `points_app` gets SELECT, INSERT on `migrated_cash_returns`, and
  SELECT on `creators` if 0041 has not granted it. It already has INSERT on `creator_earnings`
  (`:139`) and on the ledger. `points_report` gets SELECT on `migrated_cash_returns` (finance).
- **Code** (tech lead decides, intent.md question 9; proposed): the ledger module, next to
  `Migrator` (`internal/ledger/migration.go`). It has a pure `PlanReturn(migrationLAK, balanceLAK)
  (returnedLAK, points)` with table tests, and `Returner.Run(ctx, opts{LaunchDay, Apply})`. The
  ledger repo gets its own sqlc queries (`db/queries/ledger.sql`): due users, lock `creators`,
  balance, insert `to_points`, insert record, record check. Same pattern as the ledger reading
  `campaigns` in intent 0037. No new module edge (`internal/arch_test.go`).
- **Command:** `cmd/return-migrated-cash` **[proposal]**, role `points_app` (`DATABASE_URL`), env
  `CREATOR_LAUNCH_DAY` and `RETURN_APPLY` (as `cmd/expire`: dry run unless true). It takes no
  arguments and runs as a one-off, like `/import-wallets`. Ops re-runs it for users skipped as
  banned or with an open payout line. It is not scheduled.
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
  `returned_lak` ≤ the balance read under the `creators` lock that 0043's payout also takes, and
  the payout leaves this cash out (req. 4).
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
- **Spec B.3 vs Business §6.3** (`BuddyPoint_Spec_draft_16.md:510`,
  `BuddyPoint_RewardMechanism_draft_16.md:245`). This is the only place cash becomes points. The
  proposed answer and the B.3 text are in intent.md question 1. Owner: product owner, with Finance
  and Legal.
- **"Every manual change to a creator_earnings row" needs two approvers**
  (`BuddyPoint_Spec_draft_16.md:308`, A `:451`). The return is read as a system row, like
  `post_day` and `month_close`, which need none (00014:257). If the owner reads it as a manual
  change, each return becomes a two-person creator-cash adjustment: `adjustment` with
  `approval_id`, and no `to_points` kind. That path is not built anywhere yet. Owner: product owner
  and Finance.
- **E-money** (Decision #10, `draft_16/Decisions.md:59`; Business §11.1). Value moves from cash
  owed into closed-loop points, never the other way. Whether that changes the e-money answer
  for points is Legal's call. Owner: Legal.
- **Spec text to change with the decision.** B.3 (the exception). Spec §6 P1 spike rule "excluding
  source_type `migration`" (`:297`) adds `migrated_cash`. Business §3 "Not counted" (`:93`) adds
  the return. Appendix A `:421` names the deadline definition. Owner: product owner (spec repo).
- **The clock may start before creators can qualify.** Identity has built only KYC `level_1` and
  `level_2`, not `creator_payout` (`tripbuddy-auth/internal/auth/kyc.go:51-212`). This is why the
  launch day is the later of the 0b switch-on and identity's check going live (intent.md question
  3). Owner: product owner, identity lead.
- **Ban type unknown.** `user.banned` carries no reason (`docs/events.md` §6), so a cheating ban and
  a timed ban both skip the return until unban. Cancelling cash after a confirmed cheating ban is
  the ban-hold work (0043), not this return. Once that cash is cancelled, req. 6 gives 0 and the
  user is never returned. Owner: product owner.
- **Deletion.** Points has no deletion signal. A user deleted before the run still gets points,
  which the deletion rule then loses after [30] days (`BuddyPoint_Spec_draft_16.md:193`). Owner:
  intent 0043 (deletion payout).

## Open questions carried from intent.md
1. Spec B.3 exception, one way, system only (product owner, Finance, Legal).
2. "Qualifies" = `payout_ready` once before the deadline (product owner).
3. Launch day = the later of the 0b switch-on and the day identity's `creator_payout` check and
   Creator Terms go live; deadline + 6 months at 00:00 Lao time (product owner).
4. Round up to a whole point (Finance).
5. Automatic per row, finance signs off the run (product owner, Finance).
6. Skip banned users; return to users who may not earn (product owner).
7. Leave the return out of the spike rules (product owner).
8. Decision #13 confirmed before `-apply` in production (Finance).
9. Ledger module, its own queries (tech lead).
10. Reminders [30] and [7] days before, app lane (product owner).
