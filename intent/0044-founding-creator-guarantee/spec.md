# Spec: Founding Creators and the 150,000 LAK guarantee (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6); intents 0002 (kill
switches), 0016 (step-up), 0029 (self-approval), 0041 (eligibility event), 0042 (view pay, month
close, budget holds), 0043 (payout batch), 0045 (two-person creator cash requests).

Values in [brackets] come from the product spec. **[proposal]** marks a value or rule the spec does
not give; the reason is next to it, and intent.md "Open questions" names who decides. Every
spec-repo citation (`tripbuddy-point/...`) is to commit `ae8e7fc`.

Build order of the 0b intents: 0041 → 0042 → 0045 → 0043 → 0044 → 0046. Each takes the next free
migration number at build time and renumbers on rebase; `make check` runs after every rebase. Part 1
below is a small dashboard PR on top of 0041; Part 2 follows 0043 and is built only once decision
#6 is on.

## Requirements

### Part 1: the Founding Creator list (a small PR on top of intent 0041)
1. Founding status comes only from `creator.eligibility_changed` v1 (intent 0041; schema written
   there). This intent uses its fields `founding_from` and `founding_until` (Lao dates, both
   inclusive, both null when the creator is not a Founding Creator or the invite was revoked) and
   `payout_ready`, and 0041's pure function `EligibleOn(s *Snapshot, day) Eligibility` (fields
   `Eligible`, `Basis`, `Reason`, `Version`). "The snapshot in force on day d" is 0041's: the
   highest `version` in `creator_eligibility` with `effective_on` ≤ d. Identity sets
   `founding_from` to the later of `CREATOR_LAUNCH_DAY` (intent 0041) and the invite day, and
   `founding_until` to `founding_from` + [12 months] − 1 day (Business §6.1,
   `BuddyPoint_RewardMechanism_draft_16.md:222`; Spec A:420). Points has no invite table.
2. Dashboard, page **Founding Creators**: the list from intent 0041's
   `GET /api/v1/admin/creators?basis=founding` (`bp.read`), with "n of [10]"
   (`BuddyPoint_HowItWorks_draft_16.md:150`) and a button **Invite** that opens identity's invite
   flow (section "Delivered by other teams"). Pending invites come from identity's API, not from
   points. Part 1 adds no points route and no table.

### Part 2: the guarantee (built only once decision #6 is on)
3. **Guarantee summary.** `GET /api/v1/admin/guarantee/creators` (`bp.read`) lists every creator
   whose highest stored `creator_eligibility` version has `founding_from` set, or who has any
   guarantee line: `user_id`, `founding_from`, `founding_until` (both from that highest version),
   `guarantee_months` (req. 4, `YYYY-MM`), per guarantee month its line outcome (req. 6) or `null`
   before its line exists, and `approved_count`. It also returns the totals over the guarantee's
   whole life: creators with an approved top-up (of [10]) and approved LAK. The Founding Creators
   page shows these columns next to 0041's list.
4. **Guarantee months.** For a creator, the guarantee months are the first [6] Lao calendar months
   M where `founding_from` ≤ the first day of M and the last day of M ≤ `founding_until`, both read
   from the snapshot in force on the last day of M **[proposal]**: full months only. With
   `CREATOR_LAUNCH_DAY` planned for 2026-12-17 **[proposal, intent 0041]**, the half December does
   not count, and a creator invited by the launch gets January to June 2027. A month counts towards
   the [6] whatever its outcome **[proposal]**.
5. **Kill switch.** `creator.guarantee` **[proposal]**, seeded **off**, is added by intent 0042's
   migration for creator cash kinds and switches (`kill_switches_key_check` and
   `killswitch.KeyPattern`, with its `kill_switch_changes` row). This intent does not add it again.
   Turning it on needs `bp.kill_switch` and step-up (intent 0016), as for every switch. Its state is
   read when a month's lines are computed (req. 6) and again at approval (req. 9).
6. **Lines, job `cmd/guarantee`.** For month M the job writes one `guarantee_lines` row per creator
   for whom M is a guarantee month, each in its own transaction under that creator's `creators`
   lock (section "Job `cmd/guarantee`"). The outcome is the first that applies:
   1. `guarantee_off`: `creator.guarantee` is off.
   2. `not_eligible`: the `Basis` from `EligibleOn` is not `founding` on at least one Lao day of M
      (for example an invite revoked during M), or the creator is banned (`user_status`) when the
      line is computed **[proposal]**. `payout_ready` is not checked (owner decision 2026-12-09,
      below).
   3. `too_few_posts`: eligible posts in M (req. 7) < [8] (`BuddyPoint_RewardMechanism_draft_16.md:248`).
   4. `earned_enough`: earned (req. 8) ≥ [150,000] LAK.
   5. `pending`: `topup_lak` = [150,000] − earned (`BuddyPoint_HowItWorks_draft_16.md:68`).

   Every outcome except `pending` is final **[proposal]**: that month is never topped up later, even
   if the switch turns on or a later event changes the window. The spec has no rule for it; final
   outcomes keep a closed month from changing, as 0042's close does.
7. **Eligible post [proposal]:** a distinct `creator_posts.post_id` (intent 0042) of the creator
   whose `posted_at` falls on a Lao day of M, with at least one `creator_post_days` row with outcome
   `counted` whose highest-revision `quantity` in `creator_view_counts` is > 0 when the line is
   computed. A post whose counts were all corrected to 0 does not count. Reason: 0042's backend
   event applies the §6.2 content rules (public, original, place-tagged, Reel ≥ 1 min) before it
   reports a post, so no new backend field is needed.
8. **Earned [proposal]:** F for M from intent 0042's `creator_month_lines` (after the
   [2,000,000] LAK cap, the budget cut and the hold; 0 when the creator has no line), plus every
   `hold_release` row already written for that creator's hold of M (`creator_budget_holds`).
   Migrated cash (0046), `adjustment`, `fraud_deduction` and `payout` rows are not earnings of M.
9. **Approve.** `POST /api/v1/admin/guarantee/{YYYY-MM}/lines/{user_id}/approve` (`bp.approve`,
   step-up). One transaction, in this lock order:
   1. Lock the creator's `creators` row `FOR UPDATE` (lock order shared by every writer of owed
      cash; `points_admin` gets `UPDATE (updated_at) ON creators` from 0041's `db/roles.sql` change).
   2. Take one transaction-level advisory lock for the guarantee **[proposal]**, so two approvals
      never pass the limits of step 6 together.
   3. Lock the line `FOR UPDATE`. 404 `NOT_FOUND` when it does not exist. 409
      `GUARANTEE_LINE_DECIDED` **[proposal]** when its outcome is not `pending`.
   4. 403 `SELF_ADJUSTMENT` (the existing code, intent 0029, `internal/adjust/adjust.go:270`) when
      the caller's `sub` or `app_sub` equals the line's `user_id`.
   5. 409 `GUARANTEE_OFF` **[proposal]** when `creator.guarantee` is off now.
   6. 409 `GUARANTEE_LIMIT` **[proposal]** when approving would give:
      - M more than [10] approved lines, or more than [1,500,000] LAK of approved `topup_lak`
        (Business §6.3, `BuddyPoint_RewardMechanism_draft_16.md:248`; also `:58`);
      - this creator more than [6] approved top-ups ever **[proposal]**;
      - more than [10] distinct creators with an approved top-up ever **[proposal]**.
      With [10] × [150,000] = [1,500,000] the monthly limit cannot bind while the values stay as
      they are. The two lifetime limits do bind: identity limits open invites only, so a revoke and
      a new invite would otherwise bring an 11th creator, or a second window for the same one.
   7. Set the line to `approved` (`decided_by` = `sub`, `decided_at`), insert the
      `creator_earnings` row of req. 11, store its id on the line, and write the audit row
      `guarantee.approved` (before: the line; after: the line and the entry id).
10. **Exclude.** `POST /api/v1/admin/guarantee/{YYYY-MM}/lines/{user_id}/exclude` (`bp.approve`,
    step-up), body `{"reason": "..."}` of at least [5] characters (422 `REASON_REQUIRED` otherwise,
    as adjustments; Spec A:449). Steps 3 and 4 of req. 9; sets `excluded`, `decided_by`,
    `decided_at`, `reason`; audit row `guarantee.excluded`. Nothing is owed. Use: a month gamed with
    eight near-empty posts, or a fraud review.
11. **The money row.** `creator_earnings` kind `guarantee_topup` **[proposal]**: `amount_lak` =
    the line's `topup_lak` (> 0), `period_month` = first day of M, `idempotency_key`
    `guarantee_topup:<user_id>:<YYYY-MM>`, `approval_id` = the same string as the key (the line is
    the approval record), `reason` "Founding Creator guarantee", `created_by` = the approver's `sub`.
    Every other column is null. These rules are CHECKs in intent 0042's migration (section
    "Design"). A pending line nobody reviews stays pending and never expires **[proposal]**; once
    approved, its row is owed like any other and joins the next payout batch (intent 0043).
12. **Review page.** `GET /api/v1/admin/guarantee/{YYYY-MM}` (`bp.read`): the switch state, every
    line of M (`user_id`, `posts`, `earned_lak`, `guarantee_lak`, `topup_lak`, `outcome`,
    `decided_by`, `decided_at`, `reason`, `entry_id`), and the totals (approved count and LAK,
    pending count and LAK) against [10] and [1,500,000]. 404 when the job has not computed M
    **[proposal]**. The dashboard page **Guarantee** shows one month at a time with **Approve** and
    **Exclude** on each pending line; it hides both on the caller's own line.
13. **Hold release against a top-up [proposal].** Intent 0042 holds part of a month's view cash
    when the budget runs out, and intent 0045's two-person request releases it as one
    `hold_release` row. For a creator and month M with a guarantee line, `creatorcash` (which writes
    that row for 0045) applies, in the release's transaction:
    - line `pending`: the release is refused with 409 `GUARANTEE_PENDING` until the line is
      approved or excluded;
    - line `approved` with top-up T: the release pays H − min(H, T), where H is the hold. When that
      is 0, no `hold_release` row is written, and the approved 0045 request (with its `hold_id`) is
      the decision record, with entry NULL;
    - any other outcome, or no line: the whole hold, as 0042 says.

    So for M the creator gets the more of 150,000 LAK and their view cash, never both. Intent 0042
    (req. 18, the hold-release writer) carries this rule, and intent 0045 req. 10 approves such a
    release with entry NULL.

### `payout_ready` gates payout, not the guarantee (Business #22, owner decision 2026-12-09)
Intent 0041 open question 3 is decided: **payout-only gate** (Business #22,
`BuddyPoint_RewardMechanism_draft_16.md:458` at tripbuddy-point ae8e7fc; Spec §5.1,
`BuddyPoint_Spec_draft_16.md:247`, "Identity check before the first payout"). For this intent:
- A Founding Creator's month counts for the guarantee whether or not `payout_ready` is true on any
  day of it. `cmd/guarantee` never reads `payout_ready`, and no outcome depends on it.
- The approved top-up is owed cash. Intent 0043's rule `not_payout_ready` holds it, with the rest
  of the creator's owed cash, until the check passes.
- A Founding Creator verified on 3 January keeps the January guarantee.

The rejected option was the earning gate, under which that creator would have lost January.

## Design

### Why a new kind and not part of `month_close`
- `month_close` is "final minus estimate" for view pay, one row per creator per month
  (`month_close:<user>:<YYYY-MM>`, 00014:246-249). Folding the top-up into it would make the row
  mean two things. Finance reports the guarantee as its own cost line
  (`BuddyPoint_RewardMechanism_draft_16.md:58, 280-284`), and the creator statement and the
  dispute desk (0045) need to see it apart from view pay.
- The top-up is known only after the month close and after a review. As part of `month_close` it
  would hold the close for every creator until the review ends, or need a second close row, which
  its unique key forbids.
- A top-up row has its own key, so approving twice writes one row. Its `approval_id` points at the
  line that a named person approved, which the money rules ask for every non-rule row.
- `adjustment` was rejected too: it needs two people for a manual change (Spec §6:308), while the
  top-up is computed by rule; and it carries no `period_month`, so the month could not be read back.

### What this intent needs from intent 0042's migration
Intent 0042 owns the one migration "creator cash kinds and switches", which redefines the
`creator_earnings` CHECKs once with every new kind of all six intents and adds the creator switch
keys. This intent does not redefine them. The rules it needs there:
- kind `guarantee_topup` in `creator_earnings_kind_check`;
- `creator_earnings_sign_by_kind`: `guarantee_topup` > 0;
- `creator_earnings_month_close`: `(kind IN ('month_close', 'guarantee_topup')) = (period_month IS
  NOT NULL)`, with the key `guarantee_topup:<user>:<YYYY-MM>` for `guarantee_topup`;
- `creator_earnings_approval` and `creator_earnings_reason` include `guarantee_topup`;
- key `creator.guarantee` in `kill_switches_key_check` and `killswitch.KeyPattern`, seeded off.

### This intent's migration (next free number at build time)
- `guarantee_lines`: `user_id` text, `period_month` date (first of month), `posts` integer ≥ 0,
  `earned_lak` bigint ≥ 0, `guarantee_lak` bigint > 0 (the [150,000] in force when computed),
  `topup_lak` bigint NULL, `outcome` text CHECK in (`guarantee_off`, `not_eligible`,
  `too_few_posts`, `earned_enough`, `pending`, `approved`, `excluded`), `entry_id` bigint NULL
  UNIQUE REFERENCES `creator_earnings`, `decided_by`, `decided_at`, `reason`, `created_at`. PK
  (`user_id`, `period_month`). CHECKs: `topup_lak = guarantee_lak - earned_lak` and > 0 exactly
  when the outcome is `pending`, `approved` or `excluded`, else null; `entry_id` set exactly when
  `approved`; `decided_by`/`decided_at` set exactly when `approved` or `excluded`; `reason` ≥ 5
  characters exactly when `excluded`. Trigger: DELETE and TRUNCATE refused; UPDATE only from
  `pending` to `approved` or `excluded`, and only of `outcome`, `entry_id`, `decided_by`,
  `decided_at`, `reason`.

### Grants (`db/roles.sql`, not the migration)
`db/roles.sql` revokes everything from `points_app` and `points_admin` (`:15`, `:76`) and is re-run
after every migrate (`:1`), so these grants are a `db/roles.sql` change:
- `points_app` (the job): SELECT, INSERT on `guarantee_lines` (it already reads the 0041 and 0042
  tables).
- `points_admin`: SELECT, UPDATE (`outcome`, `entry_id`, `decided_by`, `decided_at`, `reason`) on
  `guarantee_lines` (it already has SELECT, INSERT on `creator_earnings`, `db/roles.sql:146`).
- `points_report`: SELECT on `guarantee_lines`.

### Job `cmd/guarantee`
- Env: `DATABASE_URL` (role `points_app`); `GUARANTEE_MONTH=YYYY-MM`, by default the previous Lao
  month; `CREATOR_LAUNCH_DAY` (intent 0041, required).
- It refuses, writes nothing and exits 1 while `creator_month_closes` has no row for M, when M ends
  before `CREATOR_LAUNCH_DAY`, or on bad config. Exit 1 is for every failure and every "not yet",
  as `cmd/close` does today (`cmd/close/main.go:25`).
- One transaction per creator, in `user_id` order. In each one the job:
  1. locks the creator's `creators` row `FOR UPDATE` (`creator/pgrepo.LockCreator`; `points_app`
     has `UPDATE (updated_at) ON creators` from 0041's `db/roles.sql` change). A creator with no
     `creators` row is skipped; only 0041's handler, 0045's approval and 0046's return insert one;
  2. reads F, the `hold_release` rows already written for the creator's hold of M (req. 8), the
     posts (req. 7), the window (req. 4) and the switch;
  3. inserts the line with `ON CONFLICT (user_id, period_month) DO NOTHING`.

  The hold-release writer (0042 req. 18, run by 0045's approval) takes the same lock before it
  reads the line. So either the release sees the line and is netted (req. 13), or the job sees the
  release and counts it in earned. A creator can never get both. A re-run, including one after a
  crash, writes only the missing lines and exits 0. Intent 0042's `cmd/creatorclose` does not run
  it.
- A k8s CronJob runs it on the 15th at [03:00] Lao time **[proposal: one hour after 0042's 02:00
  close]**; when the close has not finished, the job's retry runs it again.

### Code
- Module `internal/creatorcash` (intent 0042's): pure constants `GuaranteeLAK` 150000,
  `GuaranteePosts` 8, `GuaranteeMonths` 6, `GuaranteeMaxCreators` 10, `GuaranteeMonthCapLAK`
  1500000 **[proposal: constants, not env]**, because they change only with a product decision
  that also changes this spec. `GuaranteeMonthsOf(founding_from, founding_until) []Month` (req. 4)
  and `DecideGuarantee(in GuaranteeInput) Line` (req. 6), both with table tests; the netting rule of
  req. 13 as a pure function with table tests.
- `internal/creatorcash/pgrepo` (`creatorcashdb`, `db/queries/creator_cash.sql`): the lines step,
  the month and summary reads, approve and exclude in one transaction each, with the audit row
  through `audit/pgrepo` (as `adjust/pgrepo` does), and the netting in the `hold_release` writer.
  By the writer rule below, it is the only adapter that inserts `guarantee_topup` rows. It takes
  the `creators` lock through `creator/pgrepo.LockCreator` (adapter to adapter is allowed).
- `internal/creatorcash/handler`: the four staff routes, mounted in `internal/server/staff` behind
  `StaffGuard` (`Need`, `StepUp`). Contract: `contracts/http/admin.openapi.json`, then
  `make openapi`.
- `cmd/guarantee`: wiring only. The switch is read through a narrow port, as the ledger reads it.
- Modules and edges, the table shared by intents 0041 to 0046 (service packages;
  `internal/arch_test.go` `TestForbiddenEdges`):

  | Module | May import (new edges in bold) |
  |---|---|
  | `creator` (0041) | nothing |
  | `creatorcash` (0042, 0044) | **creator**, **earn**, **audit** |
  | `adjust` (0045) | ledger, audit, earn (existing), **creatorcash**, **creator** |
  | `payout` (0043) | **creator**, **audit** |
  | `ledger` (0046) | earn (existing), **creator** |

  - Creator events reach their module through ports, not imports. The ledger's event handler gets
    `creator.eligibility_changed` and `creator.views_qualified` through a narrow port called inside
    the event transaction, wired in `cmd/api`. There is no `ledger → creatorcash` edge.
  - The writer rule. Each adapter inserts only the `creator_earnings` kinds its module owns, with
    its own sqlc queries: `creatorcash/pgrepo` inserts `post_day`, `month_close`,
    `guarantee_topup`, `hold_release`, `adjustment` and `fraud_deduction` (0045's approval runs
    `creatorcash` service calls inside `adjust/pgrepo`'s transaction through
    `creatorcash/pgrepo.WithTx`, the pattern of `ledger/pgrepo.WithTx` + `ApplyAdjustment`);
    `payout/pgrepo` inserts `payout`; `ledger/pgrepo` inserts `migration` (exists) and
    `to_points`. This is not a departure, so ARCHITECTURE.md needs no entry.
  - The `creators` row lock lives in `creator/pgrepo` (`EnsureCreator`, `LockCreator`). Other
    adapters call it.
- `web/`: pages **Founding Creators** (Part 1) and **Guarantee** (Part 2).
- No new monitor rule **[proposal]**: the approve checks hold the limits, and the payout batch
  (0043) has its own P1 total check.

### Delivered by other teams
- **Identity (tripbuddy-auth):**
  - An invite request and its approval: one staff member files the invite for an account, a
    different one approves it, and neither may be the creator (`00005_roles_orgs.sql:26-28`).
    00005 has no pending state (`approved_by` is required on insert, line 26), so identity needs a
    request row, as its `grant_requests` do for permissions.
  - At most [10] open `founding_creator` rows, pending requests included **[proposal]**: the spec
    says "max 10 creators", and counting pending requests stops an 11th approval racing a 10th.
  - `valid_from`/`valid_until` turned into `founding_from`/`founding_until` as req. 1 says.
  - Revoke with a reason of at least 5 characters (00005:31-32).
  - A staff API the points dashboard calls on identity's own origin with the staff session of
    intent 0040: list (with pending), file, approve, reject, revoke. Filing needs `bp.adjust` and
    approving `bp.approve` in the staff pass **[proposal]**: the same split as points adjustments,
    with no new permission to grant.
  - A `creator.eligibility_changed` event (intent 0041) on every approve and revoke.
- **tripbuddy-backend:** nothing beyond intent 0042's `creator.views_qualified`.
- **App:** shows a `guarantee_topup` row on the creator statement as "Founding Creator guarantee"
  for its month.

## Money and security check
- Append-only: `creator_earnings` (trigger, 00014:285-291); `guarantee_lines` can only move from
  `pending` to a final outcome, and is never deleted.
- Never below 0: a top-up is > 0 (CHECK); a netted release is ≥ 0 and written only when > 0.
- Unique key: `guarantee_topup:<user>:<YYYY-MM>` and the line PK; a double click or a retried
  request writes one row; a re-run of the job writes only missing lines.
- One transaction: line update, money row, audit row. The job writes each creator's line in its
  own transaction, after 0042's close has committed.
- Lock order: the `creators` row first, then the guarantee advisory lock, then the line (approve);
  the `creators` row, then the line (the job, creators in `user_id` order).
- Integers: LAK as bigint; no rate, no rounding.
- Lao time: months, the founding window and posting days are Lao calendar dates; times stored UTC.
- Who: lines are computed by `cmd/guarantee` only; approve and exclude need `bp.approve`, step-up, a
  person other than the creator, and the switch on; the audit log keeps who and why. The payout
  batch still needs a second approver before any transfer (Spec A:451).

## Areas of concern
- **One reviewer.** A computed top-up is approved by one person with `bp.approve` (Open question
  5), while 0043 asks `bp.payout` + `bp.approve` to release a batch. The batch is the second gate.
  Owner: Finance.
- **A dispute after the top-up.** If a dispute (0045) raises the month's view cash after the top-up
  is approved, the creator holds more than 150,000 LAK for that month. The top-up is not recomputed;
  the dispute correction nets it off by hand, and 0045's dispute detail shows the month's top-up row
  (0045 req. 15 and its Areas of concern, "Founding Creator top-up"). Owner: Finance.
- **Hold release netting spans three intents.** Req. 13 lives in 0042's hold-release writer and
  needs 0045 to accept an approved release with entry NULL. If either drops it, a release after a
  top-up pays both. Owner: tech lead.
- **Owed cash before the identity check.** Under the payout-only gate (owner decision 2026-12-09),
  a top-up can be owed to a creator who never passes the check; 0043 holds it, and nothing here
  pays it out. Owner: Finance.
- **The window moves.** Identity can revoke an invite or change dates. The window is read per month
  from the snapshot in force on its last day, a decided line never changes, and the lifetime limits
  stop a second window. Owner: tech lead.
- **Eight posts can be gamed.** Eight short posts with one view each meet the rule. The reviewer
  excludes such a month with a reason. Owner: BD.
- **The 6 months.** Program months against creator months, and paid months against calendar months,
  change the cost by at most one or two months per creator. Owner: BD + Finance.
- **Identity is not built for this.** Part 1 needs identity's invite flow and API before the launch.
  Without it, nobody can be a Founding Creator and 0b runs with target creators only. Owner:
  identity owner.

## Open questions carried from intent.md
1 guarantee on (BD + Finance, default off); 2 who picks and approves invites (product owner, default
BD + Finance); 3 where the list lives (tech lead + identity, default identity); 4 where staff file
invites (identity + product owner, default the points dashboard calling identity); 5 one reviewer
(Finance, default one); 6 eligible post (BD + product owner, default req. 7); 7 the 6 months (BD +
Finance, default req. 4); 8 earned (Finance, default req. 8); 9 new kind (tech lead, default
`guarantee_topup`); 10 order against cap and budget (Finance, default last and outside budget B);
11 banned or not eligible in the month (product owner, default no top-up, month still counts); 12
unreviewed line (Finance, default pending, no expiry); 13 `payout_ready` gate (decided by the owner
2026-12-09: payout-only); 14 hold release after a top-up (Finance, default req. 13); 15 lifetime limits (BD +
Finance, default 6 per creator and 10 creators ever).
