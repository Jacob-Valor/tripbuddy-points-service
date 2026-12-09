# Spec: Founding Creators and the 150,000 LAK guarantee (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6); intents 0002 (kill
switches), 0016 (step-up), 0029 (self-approval), 0041 (eligibility event), 0042 (view pay and month
close), 0043 (payout batch).

Values in [brackets] come from the product spec. **[proposal]** marks a value or rule the spec does
not give; the reason is next to it, and intent.md "Open questions" names who decides.

## Requirements

### Part 1: the Founding Creator list (ships with intent 0041)
1. Founding status comes only from `creator.eligibility_changed` v1 (intent 0041; schema written
   there). This intent uses its fields `founding_from` and `founding_until` (Lao dates, both
   inclusive, both null when the creator is not a Founding Creator or the invite was revoked) and
   `payout_ready`, and 0041's helper `creator.EligibleOn(snapshot, laoDay) (eligible bool, basis
   string)`. Identity sets `founding_from` = the later of the 0b launch day and the invite day, and
   `founding_until` = `founding_from` + [12 months] − 1 day (Business §6.1,
   `BuddyPoint_RewardMechanism_draft_16.md:222`; Spec A:420). Points has no invite table.
2. `GET /api/v1/admin/founding-creators` (`bp.read`) lists every creator whose current row in 0041's
   `creators` table has `founding_from` set, newest first: `user_id`, `founding_from`,
   `founding_until`, `payout_ready`, `guarantee_months` (req. 4, as `YYYY-MM` strings), and per
   guarantee month its line outcome (req. 6) or `null` before its close. It also returns
   `count` and `max` = [10] (`BuddyPoint_HowItWorks_draft_16.md:150`).
3. Dashboard, page **Founding Creators**: the list of req. 2 with "n of 10", and a button **Invite**
   that opens identity's invite flow (section "Delivered by other teams"). Pending invites come from
   identity's API, not from points.

### Part 2: the guarantee (built only once decision #6 is on)
4. **Guarantee months.** For a creator, the guarantee months are the first [6] Lao calendar months
   M where `founding_from` ≤ the first day of M and the last day of M ≤ `founding_until`
   **[proposal]**: full months only, so a half December at the 17 Dec launch does not count and a
   creator invited by the launch gets January to June 2027. A month counts towards the [6] whatever
   its outcome. The window is read from the snapshot in force on the last day of M.
5. **Kill switch.** New key `creator.guarantee` **[proposal]**, seeded **off** by the migration with
   its `kill_switch_changes` row (a key with no row is on, intent 0002, so the seed is needed).
   Turning it on needs `bp.kill_switch` and step-up (intent 0016), as for every switch. Its state is
   read when a month's lines are computed (req. 6) and again at approval (req. 9).
6. **Lines.** Once the creator month close of intent 0042 for month M has finished for every
   creator (the same run, on the 15th of M+1, Spec §5.1 `BuddyPoint_Spec_draft_16.md:246`), points
   writes one `guarantee_lines` row per creator for whom M is a guarantee month. The outcome is the
   first that applies:
   1. `guarantee_off`: `creator.guarantee` is off.
   2. `not_eligible`: `creator.EligibleOn` is false on at least one Lao day of M, or the creator is
      banned (`user_status`) when the line is computed **[proposal]**.
   3. `too_few_posts`: eligible posts in M (req. 7) < [8] (`BuddyPoint_RewardMechanism_draft_16.md:248`).
   4. `earned_enough`: earned (req. 8) ≥ [150,000] LAK.
   5. `pending`: `topup_lak` = [150,000] − earned (`BuddyPoint_HowItWorks_draft_16.md:68`).

   Every outcome except `pending` is final: that month is never topped up later, even if the switch
   turns on or a later event changes the window. Lines are keyed (`user_id`, `period_month`); a
   second run writes nothing.
7. **Eligible post [proposal]:** a distinct `creator_posts.post_id` (intent 0042) of the creator
   whose `posted_at` falls on a Lao day of M and that has at least one `creator_post_days` row with
   outcome `counted` at the time the line is computed. Reason: 0042's backend event applies the
   §6.2 content rules (public, original, place-tagged, Reel ≥ 1 min) before it reports a post, so a
   counted post met them; no new backend field is needed.
8. **Earned [proposal]:** the creator's final view cash for M, intent 0042's `F_c`: the sum of
   their `post_day` rows with `earn_day` in M plus their `month_close` row with `period_month` = M
   (0 when there is none). It is therefore after the [2,000,000] LAK cap, after the budget cut and
   without any amount held in `creator_budget_holds` (0042's order: cap, then budget, then hold).
   Migrated cash (0046), `adjustment`, `fraud_deduction` and `payout` rows are not earnings of M.
9. **Approve.** `POST /api/v1/admin/guarantee/{YYYY-MM}/lines/{user_id}/approve` (`bp.approve`,
   step-up). One transaction:
   1. Lock every line of M `FOR UPDATE` (serializes approvals of one month).
   2. 404 `NOT_FOUND` when the line does not exist. 409 `GUARANTEE_LINE_DECIDED` **[proposal]**
      when its outcome is not `pending`.
   3. 403 `SELF_APPROVAL` **[proposal]** when the caller's `sub` or `app_sub` (intent 0029) equals
      the line's `user_id`.
   4. 409 `GUARANTEE_OFF` **[proposal]** when `creator.guarantee` is off now.
   5. 409 `GUARANTEE_LIMIT` **[proposal]** when M would have more than [10] approved lines or their
      `topup_lak` would sum to more than [1,500,000] LAK (Spec A:427). With [10] × [150,000] =
      [1,500,000] neither limit can bind while the values stay as they are; the check guards a
      change of value or an identity bug that sends an 11th Founding Creator.
   6. Set the line to `approved` (`decided_by` = `sub`, `decided_at`), insert the
      `creator_earnings` row of req. 11, store its id on the line, and write the audit row
      `guarantee.approved` (before: the line; after: the line and the entry id).
10. **Exclude.** `POST /api/v1/admin/guarantee/{YYYY-MM}/lines/{user_id}/exclude` (`bp.approve`,
    step-up), body `{"reason": "..."}` of at least [5] characters (422 `REASON_REQUIRED` otherwise,
    as adjustments). Same checks 2 and 3 as req. 9; sets `excluded`, `decided_by`, `decided_at`,
    `reason`; audit row `guarantee.excluded`. Nothing is owed. Use: a month gamed with eight
    near-empty posts, or a fraud review.
11. **The money row.** `creator_earnings` kind `guarantee_topup` **[proposal]**: `amount_lak` =
    the line's `topup_lak` (> 0), `period_month` = first day of M, `idempotency_key`
    `guarantee_topup:<user_id>:<YYYY-MM>`, `approval_id` = the same string as the key (the line is
    the approval record), `reason` "Founding Creator guarantee", `created_by` = the approver's `sub`.
    Every other column is null. A pending line nobody reviews stays pending and never expires
    **[proposal]**; once approved, its row is owed like any other and joins the next payout batch
    (intent 0043).
12. **Review page.** `GET /api/v1/admin/guarantee/{YYYY-MM}` (`bp.read`): the switch state, every
    line of M (`user_id`, `posts`, `earned_lak`, `guarantee_lak`, `topup_lak`, `outcome`,
    `decided_by`, `decided_at`, `reason`, `entry_id`), and the totals (approved count and LAK,
    pending count and LAK) against [10] and [1,500,000]. 404 when M has not been computed. The
    dashboard page **Guarantee** shows one month at a time with **Approve** and **Exclude** on each
    pending line; it hides both on the caller's own line.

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

### Migration (next free number when the code PR opens)
- `creator_earnings`, redefined CHECKs (drop and add, never an edit of 00014): the kind list adds
  `guarantee_topup`; `creator_earnings_sign_by_kind` adds `kind = 'guarantee_topup' AND amount_lak
  > 0`; `creator_earnings_month_close` becomes `(kind IN ('month_close', 'guarantee_topup')) =
  (period_month IS NOT NULL)` with the key format per kind
  (`guarantee_topup:<user>:<YYYY-MM>`); `creator_earnings_approval` adds `guarantee_topup`;
  `creator_earnings_reason` adds `guarantee_topup`. Intents 0045 and 0046 may redefine the same
  CHECKs for their own kinds: whichever migration merges second keeps every kind.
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
- `kill_switches.key` CHECK and `killswitch.KeyPattern` gain `creator\.guarantee` (0042 adds
  `creator.earn` the same way); seed row off with its change row (req. 5).
- Grants: the role of 0042's close job: SELECT, INSERT on `guarantee_lines`. `points_admin`: SELECT,
  UPDATE (`outcome`, `entry_id`, `decided_by`, `decided_at`, `reason`) on `guarantee_lines` (it
  already has SELECT, INSERT on `creator_earnings`, `db/roles.sql:146`). `points_report`: SELECT on
  `guarantee_lines`.

### Code
- Pure rules in the creator module of intents 0041 and 0042 (`internal/creator`): constants
  `GuaranteeLAK` 150000, `GuaranteePosts` 8, `GuaranteeMonths` 6, `GuaranteeMaxCreators` 10,
  `GuaranteeMonthCapLAK` 1500000 **[proposal: constants, not env]**, because they change only with
  a product decision that also changes this spec. `GuaranteeMonths(founding_from, founding_until)
  []Month` (req. 4) and `DecideGuarantee(in GuaranteeInput) Line` (req. 6), both with table tests.
- `internal/creator/pgrepo`: the lines step after 0042's month close, the month read, approve and
  exclude in one transaction each, with the audit row through `audit/pgrepo` (as `adjust/pgrepo`
  does).
- `internal/creator/handler`: the four staff routes, mounted in `internal/server/staff` behind
  `StaffGuard` (`Need`, `StepUp`). Contract: `contracts/http/admin.openapi.json`, then
  `make openapi`.
- `web/`: pages **Founding Creators** and **Guarantee**.
- No new monitor rule **[proposal]**: the approve checks hold the limits, and the payout batch
  (0043) has its own P1 total check.

### Delivered by other teams
- **Identity (tripbuddy-auth):**
  - An invite request and its approval: one staff member files the invite for an account, a
    different one approves it, and neither may be the creator (`00005_roles_orgs.sql:26-28`).
    00005 has no pending state (`approved_by` is required on insert, line 26), so identity needs a
    request row, as its `grant_requests` do for permissions.
  - At most [10] open `founding_creator` rows, pending requests included.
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
- Never below 0: a top-up is > 0 (CHECK); nothing here debits.
- Unique key: `guarantee_topup:<user>:<YYYY-MM>` and the line PK; a double click or a retried
  request writes one row; a second lines run writes nothing.
- One transaction: line update, money row, audit row. The lines step writes each line in its own
  transaction after 0042's close has committed.
- Integers: LAK as bigint; no rate, no rounding.
- Lao time: months, the founding window and posting days are Lao calendar dates; times stored UTC.
- Who: lines are computed by the close job only; approve and exclude need `bp.approve`, step-up, a
  person other than the creator, and the switch on; the audit log keeps who and why. The payout
  batch still needs a second approver before any transfer (Spec A:451).

## Areas of concern
- **One reviewer.** A computed top-up is approved by one person (Open question 5). The payout batch
  is the second check. Owner: Finance.
- **A dispute after the top-up.** If a dispute (0045) raises the month's view cash after the top-up
  is approved, the creator holds more than 150,000 LAK for that month. The top-up is not recomputed;
  the dispute adjustment nets it off by hand. Owner: Finance, with 0045.
- **The window moves.** Identity can revoke an invite or change dates. The window is read per month
  from the snapshot in force on its last day, and a decided line never changes. Owner: tech lead.
- **Eight posts can be gamed.** Eight short counted posts meet the rule. The reviewer excludes such a
  month with a reason. Owner: BD.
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
unreviewed line (Finance, default pending, no expiry).
