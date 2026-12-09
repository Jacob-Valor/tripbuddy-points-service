# Intent: Founding Creators and the 150,000 LAK guarantee (step 0b)
Author: points service (Paper Plane), from the owner's decisions of 2026-12-09 on step 0b
"Creators: cash, not points". Origin: idea (draft 16 Feature Inventory "Founding Creators +
guarantee | Staff dashboard | to build", `tripbuddy-point/status/BuddyPoint_Feature_Inventory.md:100`).
Record: none. Status: draft.

## Problem
Business §6 promises two things to a small group of invited creators. Nothing in this service or
the dashboard delivers either.

1. **Founding Creators.** "Founding Creator (invited in Phase 0b): from the later of Phase 0b
   launch or their invite date, for [12 months], no target" (Business §6.1,
   `BuddyPoint_RewardMechanism_draft_16.md:222`; Spec Appendix A, `BuddyPoint_Spec_draft_16.md:420`).
   They are "max 10, invited" (`BuddyPoint_HowItWorks_draft_16.md:150`). Nobody has decided who
   picks them, who checks the pick, or where the list lives. Identity's schema proposal holds the
   role (`account_roles`, `role = 'founding_creator'`, `source = 'invite'`, a second person in
   `approved_by`, `valid_until` required; `architecture/identity-schema/00005_roles_orgs.sql:13-35`).
   That proposal is not built (tripbuddy-auth has no `account_roles`), and no screen exists for it.
2. **The guarantee.** "If interviews show the median Founding Creator would earn under
   [150,000 LAK] a month, top them up to 150,000 LAK in months with at least [8] eligible posts.
   Max [10] creators, [6] months, max [1.5 M LAK] a month" (Business §6.3,
   `BuddyPoint_RewardMechanism_draft_16.md:248`; Spec A, `BuddyPoint_Spec_draft_16.md:427` gives
   150,000 / 8 / 10 / 6 months). The formula is `top-up = max(0, 150,000 − earned)`
   (`BuddyPoint_HowItWorks_draft_16.md:68`). It is a launch go / no-go item for 0b ("Creator
   interviews done; guarantee decided", `BuddyPoint_RewardMechanism_draft_16.md:416`), and decision
   #6 is open, owned by BD and Finance (`tripbuddy-point/draft_16/Decisions.md:55`).
3. **No place to record a top-up.** `creator_earnings` allows only `post_day`, `migration`,
   `month_close`, `payout`, `fraud_deduction` and `adjustment`
   (`db/migrations/00014_spend_and_creator_cash.sql:215`). A top-up written as one of these would
   either hide in `month_close` (one row per creator per month, "final minus estimate", 00014:246-249)
   or need a second approver as a manual `adjustment` (00014:257).

Size: at most 10 creators × 150,000 LAK = 1,500,000 LAK a month. Finance budgets it as its own
line, outside the view-pay budget ("plus up to [1.5 M LAK] a month for the Founding Creator
guarantee", `BuddyPoint_RewardMechanism_draft_16.md:58`; table 7.3, lines 280-284). The total is at
most 10 × 6 × 150,000 = 9,000,000 LAK only because points also limits the guarantee over its whole
life (outcome 3) **[proposal]**: identity limits open invites, so a revoke and a new invite would
otherwise bring an 11th creator.

## Proposed outcome
1. **One list of Founding Creators, in identity.** BD picks a creator and files the invite; a
   different staff member (Finance) approves it. Identity allows at most 10 open Founding Creator
   rows, and pending invites count towards the 10 **[proposal]**. Identity keeps the invite in
   `account_roles` as its schema proposal says, and sends the result to points in the
   `creator.eligibility_changed` event of intent 0041 (`founding_from`, `founding_until`). Points
   keeps no second list. The points dashboard shows the list read-only from intent 0041's
   `GET /api/v1/admin/creators?basis=founding`, with each creator's guarantee months next to it.
2. **The guarantee is off until decision #6 says on.** The kill switch `creator.guarantee`
   **[proposal]** is seeded off. Intent 0042's migration adds it, together with every new creator
   cash kind and switch. Turning it on needs `bp.kill_switch` and a fresh code (step-up), and the
   change is audited. If the interviews show the median Founding Creator earns 150,000 LAK or more,
   it stays off and nothing else here runs.
3. **When it is on, each month is checked by rule and paid after one review.**
   - A new job, `cmd/guarantee`, runs on the 15th of the next month after intent 0042's month
     close has fixed the creator's final view cash. It works out one line per Founding Creator:
     eligible posts, view cash earned, and the top-up. It refuses to run before the close, and a
     re-run writes only the missing lines.
   - Finance reviews the month on the dashboard by the 20th **[proposal]**, the dispute deadline
     (Spec §5.1, `BuddyPoint_Spec_draft_16.md:246`). It approves each line, or excludes it with a
     reason.
   - An approved line becomes one `creator_earnings` row of the new kind `guarantee_topup`
     **[proposal]**, owed like any other row and paid in the next payout batch (intent 0043) by the
     25th.
   - Points enforces the limits over the guarantee's whole life **[proposal]**: at most 6 top-up
     months per creator, and at most 10 distinct creators who ever received a top-up.
   - If Finance later releases a budget hold (intent 0042) for a month that was topped up, the
     release is reduced by that month's top-up **[proposal]**, so the creator ends with the more
     of 150,000 LAK and their view cash, never both.
4. **Build order.** The six 0b intents build in this order: 0041 → 0042 → 0045 → 0043 → 0044 →
   0046. Each takes the next free migration number at build time and renumbers on rebase.
   - Part 1 (the Founding Creators page) is a small dashboard PR on top of 0041, for the launch,
     because Founding Creators earn from the launch.
   - Part 2 (the guarantee) comes after 0043, and only once decision #6 is on. The first top-up is
     due on 15 Feb 2027 (January closes then), so there is time to build it after the interviews.

## Affected users and systems
Founding Creators (at most 10; the top-up shows on their creator statement); BD (picks and invites);
Finance (approves invites, reviews top-ups, budgets the guarantee); the product owner (decision #6);
identity (tripbuddy-auth: invite, second approval, the 10-limit, the event fields); this service
(the guarantee lines in `internal/creatorcash`, the `cmd/guarantee` job, staff API routes); the
points dashboard (`web/`). tripbuddy-backend: nothing beyond intent 0042's view event. App users,
vendors and sponsors: nothing.

## Constraints
- Money rules (AGENTS.md, skill `ledger-money-rules`) applied to creator cash: append-only
  `creator_earnings` (trigger, 00014:285-291), one unique `idempotency_key` per row, one transaction
  per write, integer LAK, Lao calendar months. 00014 is never edited. The `guarantee_topup` kind and
  the `creator.guarantee` key come from intent 0042's one migration for creator cash kinds and
  switches; this intent states the rules it needs and does not redefine the CHECKs.
- Creator cash is LAK, never points (decision C1, `Decisions.md:150`; Spec B.3,
  `BuddyPoint_Spec_draft_16.md:510`). Branch `feature/creator-points` is the rejected design and is
  not reused.
- Every manual change to a `creator_earnings` row needs two people (Spec §6,
  `BuddyPoint_Spec_draft_16.md:308`; Spec A:451). A top-up is computed by rule, not typed by a
  person (see Open question 5).
- One 0b launch day for every creator intent: `CREATOR_LAUNCH_DAY`, defined in intent 0041.
- Legal (Business §11.1, `BuddyPoint_RewardMechanism_draft_16.md:465-467`): creator cash e-money
  status, creator KYC and withholding tax block 0b as a whole; a top-up is creator cash and follows
  the same answers.
- Money change: tech-lead review.

Depends on intent 0041 (eligibility event, `creator_eligibility`, `CREATOR_LAUNCH_DAY`), intent
0042 (view cash, `month_close`, the order of cap and budget, budget holds, the kinds-and-switches
migration), intent 0045 (the two-person hold release) and intent 0043 (payout batch).

## Out of scope
- The general creator target and the eligibility rules (intent 0041); view pay, the budget and the
  2,000,000 LAK cap (intent 0042); payout batches and the bank export (intent 0043); disputes and
  hold decisions (intent 0045); migrated creator cash (intent 0046).
- The creator interviews themselves and the decision they feed (BD, Finance, product owner).
- Identity's screens and storage for invites; this intent names what identity must deliver.
- App screens (the creator statement shows the top-up as one line; the app team designs it).
- Changing the guarantee after a month is approved; a later correction is a dispute adjustment
  (intent 0045).

## Open questions
Each has a proposed default; the owner is named.
1. **Is the guarantee on?** Decision #6 (BD + Finance, `Decisions.md:55`), after the interviews.
   Default: off; `creator.guarantee` stays off until they decide.
2. **Who picks and who approves invites?** Default: BD files the invite, Finance approves; the
   approver may not be the inviter or the creator (identity CHECKs, 00005:26-28). Owner: product
   owner.
3. **Where does the invite list live?** Default: identity `account_roles` (identity design draft 3,
   `TripBuddy_IdentityService_draft_3.md:77, 97`; `TripBuddy_IdentityBesideBackend_draft_1.md:68`),
   no points table. Alternative: a points table filled from the points dashboard; rejected because
   eligibility would then have two sources (intent 0041 makes identity the one sender). Owner: tech
   lead + identity owner.
4. **Where do staff file and approve invites?** Default: the points dashboard (Spec §6: admin tools
   "all in the points dashboard", line 308), calling identity's staff API on identity's own origin
   with the staff session of intent 0040. Identity must build that API (spec "Delivered by other
   teams"). Owner: identity owner + product owner.
5. **One reviewer or two for a top-up?** Default **[proposal]**: one person with `bp.approve`. The
   amount comes from the rule, not from a person, and the payout batch gets a second approver anyway
   (intent 0043, Spec A:451). 0043 asks `bp.payout` + `bp.approve` for a batch, so here `bp.approve`
   alone creates owed cash; the batch is the second gate. Owner: Finance.
6. **What is an eligible post?** Default **[proposal]**: a post published in the month (Lao date of
   `posted_at`) with at least one counted view day whose final count is above 0 (intent 0042), so it
   met the §6.2 content rules the backend applies and kept at least one view. Owner: BD + product
   owner.
7. **When do the 6 months run?** Default **[proposal]**: the first 6 full Lao calendar months inside
   the creator's founding window. The window starts no earlier than `CREATOR_LAUNCH_DAY` (intent
   0041, planned 2026-12-17 **[proposal]**), so a creator invited by the launch gets January to June
   2027. A month counts towards the 6 whether or not it paid. Alternative: 6 paid months. Owner:
   BD + Finance.
8. **What does "earned" mean?** Default **[proposal]**: the month's final view cash after the
   2,000,000 LAK cap, the budget cut and any held amount (intent 0042's F = the month's `post_day`
   rows + its `month_close` row), plus any hold of that month already released when the line is
   computed. Migrated cash, adjustments and fraud rows are not earnings of the month. Owner:
   Finance.
9. **New kind or part of `month_close`?** Default **[proposal]**: new kind `guarantee_topup`. Reasons
   in spec.md "Design". Owner: tech lead.
10. **Order against the cap and the budget.** Default **[proposal]**: the top-up is computed last and
    sits outside budget B. The cap cannot cut it: a topped-up creator ends at exactly 150,000 LAK,
    below 2,000,000. Owner: Finance.
11. **A creator banned, held or not eligible in the month.** Default **[proposal]**: no top-up for a
    month in which the creator was not eligible on every Lao day, or is banned when the line is
    computed; such a month still counts towards the 6. Owner: product owner.
12. **A line nobody reviews.** Default **[proposal]**: it stays pending, never expires, and joins the
    payout batch after it is approved. Owner: Finance.
13. **Does `payout_ready` gate earning?** Intent 0041 open question 3, an owner decision. Both
    outcomes and their effect here:
    - (A) Earning gate (0041's default): a Founding Creator who is not `payout_ready` on any day of
      the month is `not_eligible` for that month's guarantee. One verified on 3 January loses the
      January guarantee, and January still counts towards the 6. Founding Creator KYC then becomes
      part of the 0b launch go / no-go.
    - (B) Payout-only gate (Spec §5.1, `BuddyPoint_Spec_draft_16.md:247`): the guarantee ignores
      `payout_ready`; the top-up is owed, and 0043's rule `not_payout_ready` holds the payment until
      the check passes.
    The guarantee reads eligibility only through 0041's `EligibleOn`, so either answer needs no
    change here. Owner: product owner.
14. **A hold released after a top-up.** Default **[proposal]**: the release pays what is left of the
    hold after that month's approved top-up, and pays nothing when the top-up covers it. A release
    while the month's line is still pending is refused until the line is decided. Owner: Finance.
15. **Limits over the guarantee's whole life.** Default **[proposal]**: at most 6 approved top-ups
    per creator and at most 10 distinct creators with an approved top-up, ever. Owner: BD + Finance.

Acceptance: the product owner merges this PR (intent and spec together, written ahead of the code
so the owner accepts the design before any build). Money changes need tech-lead review.
