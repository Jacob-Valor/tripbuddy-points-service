# Intent: Founding Creators and the 150,000 LAK guarantee (step 0b)
Author: points service (Paper Plane), from the owner's decisions of 2026-12-09 on step 0b
"Creators: cash, not points". Origin: idea (draft 16 Feature Inventory "Founding Creators +
guarantee | Staff dashboard | to build", `tripbuddy-point/status/BuddyPoint_Feature_Inventory.md:101`).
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
   `BuddyPoint_RewardMechanism_draft_16.md:248`; Spec A, `BuddyPoint_Spec_draft_16.md:427`). The
   formula is `top-up = max(0, 150,000 − earned)` (`BuddyPoint_HowItWorks_draft_16.md:68`). It is a
   launch go / no-go item for 0b ("Creator interviews done; guarantee decided",
   `BuddyPoint_RewardMechanism_draft_16.md:416`), and decision #6 is open, owned by BD and Finance
   (`tripbuddy-point/draft_16/Decisions.md:55`).
3. **No place to record a top-up.** `creator_earnings` allows only `post_day`, `migration`,
   `month_close`, `payout`, `fraud_deduction` and `adjustment`
   (`db/migrations/00014_spend_and_creator_cash.sql:215`). A top-up written as one of these would
   either hide in `month_close` (one row per creator per month, "final minus estimate", 00014:246-249)
   or need a second approver as a manual `adjustment` (00014:257).

Size: at most 10 creators × 150,000 LAK = 1,500,000 LAK a month for at most 6 months, so at most
9,000,000 LAK in total. Finance budgets it as its own line, outside the view-pay budget
("plus up to [1.5 M LAK] a month for the Founding Creator guarantee",
`BuddyPoint_RewardMechanism_draft_16.md:58`; table 7.3, lines 280-284).

## Proposed outcome
1. **One list of Founding Creators, in identity.** BD picks a creator and files the invite; a
   different staff member (Finance) approves it; at most 10 invites are open at once. Identity keeps
   the invite in `account_roles` as its schema proposal says, and sends the result to points in the
   `creator.eligibility_changed` event of intent 0041 (`founding_from`, `founding_until`). Points
   keeps no second list. The points dashboard shows the list read-only and links each name to the
   creator's guarantee months.
2. **The guarantee is off until decision #6 says on.** A new kill switch `creator.guarantee`
   **[proposal]** is seeded off. Turning it on needs `bp.kill_switch` and a fresh code (step-up), and
   the change is audited. If the interviews show the median Founding Creator earns 150,000 LAK or
   more, it stays off and nothing else here runs.
3. **When it is on, each month is checked by rule and paid after one review.** On the 15th of the
   next month, after the month close of intent 0042 has fixed the creator's final view cash, points
   works out one line per Founding Creator: eligible posts, view cash earned, and the top-up. Finance
   reviews the month on the dashboard by the 20th **[proposal]**, the dispute deadline (Spec §5.1,
   `BuddyPoint_Spec_draft_16.md:246`). It approves each line, or excludes it with a reason. An
   approved line becomes one `creator_earnings` row of a new kind
   `guarantee_topup` **[proposal]**, owed like any other row and paid in the next payout batch
   (intent 0043) by the 25th.
4. **Build in two parts.** Part 1 (the list on the dashboard) ships with intent 0041 for the launch,
   because Founding Creators earn from the launch. Part 2 (the guarantee) is built only once
   decision #6 is on. The first top-up is due on 15 Feb 2027 (January closes then), so there is
   time to build it after the interviews.

## Affected users and systems
Founding Creators (at most 10; the top-up shows on their creator statement); BD (picks and invites);
Finance (approves invites, reviews top-ups, budgets the guarantee); the product owner (decision #6);
identity (tripbuddy-auth: invite, second approval, the 10-limit, the event fields); this service
(event handling from intent 0041, the guarantee lines, a new `creator_earnings` kind, a new kill
switch, staff API routes); the points dashboard (`web/`). tripbuddy-backend: nothing beyond intent
0042's view event. App users, vendors and sponsors: nothing.

## Constraints
- Money rules (AGENTS.md, skill `ledger-money-rules`) applied to creator cash: append-only
  `creator_earnings` (trigger, 00014:285-291), one unique `idempotency_key` per row, one transaction
  per write, integer LAK, Lao calendar months. A new kind needs a **new** migration; 00014 is never
  edited.
- Creator cash is LAK, never points (decision C1, `Decisions.md:150`; Spec B.3,
  `BuddyPoint_Spec_draft_16.md:510`). Branch `feature/creator-points` is the rejected design and is
  not reused.
- Every manual change to a `creator_earnings` row needs two people (Spec §6,
  `BuddyPoint_Spec_draft_16.md:308`; Spec A:451). A top-up is computed by rule, not typed by a
  person (see Open questions 5).
- Legal (Business §11.1, `BuddyPoint_RewardMechanism_draft_16.md:465-467`): creator cash e-money
  status, creator KYC and withholding tax block 0b as a whole; a top-up is creator cash and follows
  the same answers.
- Money change: tech-lead review.

Depends on intent 0041 (eligibility event and `creator_eligibility`), intent 0042 (view cash,
`month_close`, the order of cap and budget) and intent 0043 (payout batch). Coordinated with 0045
(disputes) and 0046 (migrated creator cash): both may add a `creator_earnings` kind, and whichever
migration merges second keeps every kind.

## Out of scope
- The general creator target and the eligibility rules (intent 0041); view pay, the budget and the
  2,000,000 LAK cap (intent 0042); payout batches and the bank export (intent 0043); disputes
  (intent 0045); migrated creator cash (intent 0046).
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
   (intent 0043, Spec A:451). Owner: Finance.
6. **What is an eligible post?** Default **[proposal]**: a post published in the month (Lao date of
   `posted_at`) that has at least one counted view day by the close run (intent 0042), so it met the
   §6.2 content rules the backend applies. Owner: BD + product owner.
7. **When do the 6 months run?** Default **[proposal]**: the first 6 full Lao calendar months inside
   the creator's founding window. A creator invited before or at the 17 Dec launch gets January to
   June 2027. A month counts towards the 6 whether or not it paid. Alternative: 6 paid months.
   Owner: BD + Finance.
8. **What does "earned" mean?** Default **[proposal]**: the month's final view cash after the
   2,000,000 LAK cap, the budget cut and any held amount (intent 0042's `F_c` = the month's
   `post_day` rows + its `month_close` row). Migrated cash, adjustments and fraud rows are not
   earnings of the month. Owner: Finance.
9. **New kind or part of `month_close`?** Default **[proposal]**: new kind `guarantee_topup`. Reasons
   in spec.md "Design". Owner: tech lead.
10. **Order against the cap and the budget.** Default **[proposal]**: the top-up is computed last and
    sits outside budget B. The cap cannot cut it: a topped-up creator ends at exactly 150,000 LAK,
    below 2,000,000. Owner: Finance.
11. **A creator banned, held or not eligible in the month.** Default **[proposal]**: no top-up for a
    month in which the creator was not eligible on every Lao day, or is banned at the close run;
    such a month still counts towards the 6. Owner: product owner.
12. **A line nobody reviews.** Default **[proposal]**: it stays pending, never expires, and joins the
    payout batch after it is approved. Owner: Finance.

Acceptance: the product owner merges this PR (intent and spec together, written ahead of the code
so the owner accepts the design before any build). Money changes need tech-lead review.
