# Intent: Pay creators cash from qualified views and clicks (CPM / CPC, step 0b)
Author: points service (Paper Plane), from the owner's decisions of 2026-12-09 (creator cash is
LAK, never points; the backend qualifies views and sends a daily count; points pays). Origin: idea
(Business §6.2, §6.3; Spec §5.1, Appendix A, B.3; Sequences "Creator cash: daily earnings and month
close"; every spec-repo line number is at `tripbuddy-point` `ae8e7fc`). Record: none. Status: draft.

## Problem
Creators can't earn any cash from their Reels and photo posts. Step 0b of the one launch promises
it, and nothing on `develop` (e4d9f0f) pays it.

1. The rules are written. Business §6.2 (`BuddyPoint_RewardMechanism_draft_16.md:231-233`) says
   what earns: a Reel view watched 40 s or more, or a photo click of 10 s or more, from Home feed
   or Discover, by a logged-in, phone-verified user who isn't the creator, once per person ever,
   only in the first 60 days after posting. Business §6.3 (`:237-247`) sets the pay: [5,000 LAK]
   per 1,000 Reel views (floor [3,000]), [1.25 LAK] per photo click (floor [0.75]), a monthly
   budget [X LAK] with a rate drop to the floor and a hold for finance, and at most [2,000,000
   LAK] per creator per month.
2. The table exists, and nothing writes `post_day` or `month_close` rows to it. `creator_earnings`
   (`db/migrations/00014_spend_and_creator_cash.sql:209-265`) has those kinds and their checks,
   and `points_app` may insert (`db/roles.sql:139`). Only the old-wallet import
   (`cmd/import-wallets`, intent 0025) writes to it, and only `migration` rows
   (`db/queries/ledger.sql:157`, `internal/ledger/migration.go:20-22`). No event, endpoint or
   screen uses the table. The Sequences flow marks the input as "[planned, event not defined]"
   (`BuddyPoint_Sequences_draft_16.md:2177`).
3. The backend doesn't produce qualified views. On tripbuddy-backend `origin/develop` (a9ff178d):
   - The Reel view call stores only `for-you`, `profile`, `search`, `following`, `sound` and
     `other` as sources. Any other source is stored as `other`, so there is no `discover`
     (`app/modules/reels/services/reels_service.py:789-792`, `app/modules/reels/api/feed.py:33`).
   - It counts a view at most once per 5 minutes per viewer (`:62`,
     `_VIEW_DEDUP_TTL_SECONDS = 300`), not "once per person per Reel ever" (Business:232).
   - It doesn't check that the viewer's phone is verified.

   Spec 0a asks for the `discover` source, a log row on every call and phone-verified viewers
   only (`BuddyPoint_Spec_draft_16.md:67`).
4. Some money rules have no home in the table. The budget cut can only be known after the month,
   and the held overage isn't money owed, while the table's sum is "the amount owed"
   (00014:209-211). No kind or table records a hold.

The view contract and the finance numbers block every creator cash feature. The Sequences flow
has no event for views (`BuddyPoint_Sequences_draft_16.md:2177`). Budget X and the rate-drop
formula are open: "Monthly budget [X LAK]" (Business:244), "this formula is our reading"
(`BuddyPoint_HowItWorks_draft_16.md:65`), and #5 is open (`Decisions.md:54`).

## Proposed outcome
- The backend decides which views and clicks qualify. After each Lao day it sends points one
  signed event per post: `creator.views_qualified`, with the post, its creator, the metric
  (`reel_views_40s` or `photo_clicks_10s`), the count, the Lao day and the post's publish time.
  During the 15-day check it may send corrected counts for the same post and day.
- Points pays. For each post and day it checks the creator's eligibility (intent 0041, decided
  once per post on the Lao posting day), bans, the 60-day window and a kill switch. It then writes
  one `post_day` row: count × rate, rounded down to whole LAK. The creator's dashboard shows it as
  an estimate, in LAK, never as points (Spec §5.1, `:244`).
- The identity check (`payout_ready`) gates payout only, not earning. This is Business #22,
  decided by the owner 2026-12-09 (`BuddyPoint_RewardMechanism_draft_16.md:458` at
  `tripbuddy-point` ae8e7fc). A creator with a basis (founding or target) earns from the first
  day, and intent 0043 holds the cash until the check passes.
- On the 15th of the next month a month-close job fixes each creator's final amount. It uses the
  corrected counts, applies the 2,000,000 LAK cap and the monthly budget (rates drop equally, to
  the floor at most), and writes one `month_close` row with the difference from the estimate. Any
  amount still over the budget is held for finance in a new table. It is not owed, so payouts
  (intent 0043) never see it. Finance releases or cancels each hold, with two people.
- Staff see each month's close (budget, totals, rate cut, holds) and each creator's days in the
  points dashboard. A kill switch stops new creator cash earning without a deploy.

## Affected users and systems
- Creators: they earn LAK. The app's creator screen reads an estimate per post per day.
- Viewers: their behaviour isn't changed.
- Finance: sets the budget, reads the close, and decides holds.
- tripbuddy-backend: a new outbox producer and the qualification rules, listed below. **A backend
  PR is needed.**
- This service: a new event, new tables and a migration, a close job, staff and app read routes,
  and a kill switch.
- Points dashboard: a month-close screen and a creator screen.
- Identity: nothing directly. Eligibility comes through intent 0041.
- Vendors and sponsors: nothing.

## Constraints
- Money rules (AGENTS.md, applied to LAK):
  - `creator_earnings` stays append-only (trigger, 00014:285-292);
  - every row has a unique `idempotency_key`, and a duplicate means "already applied";
  - one transaction per write;
  - integer LAK (`amount_lak` bigint), with `rate_lak` numeric and never float;
  - the Lao day (Asia/Vientiane) for `earn_day` and for months.
- A new kind or table needs a NEW migration; 00014 is never edited.
- Points and cash never share a table, and no endpoint converts one into the other (Spec B.3,
  `:510`). Creator cash is never shown as points (C1, `Decisions.md:151`).
- Legal: creator cash tax, e-money status and the 18+ age are open (#10, #11, `Decisions.md:59-60`).
  So the earning switch ships **off**, and a person turns it on after Legal answers.
- Rates, floors and the cap are open (#5, `Decisions.md:54`). They are settings, never constants
  in code.
- Build order (shared by the 0b intents): 0041 → 0042 → 0045 → 0043 → 0044 → 0046.
  - This intent depends on intent 0041 (`creator.eligibility_changed`; who may earn, and since
    when).
  - It owns the one migration that adds every new `creator_earnings` kind and both creator switch
    keys for all six intents.
  - Intent 0043 (payout) reads what this writes.
  - Intent 0044 (Founding guarantee) runs its own job after this close, inside this intent's
    `internal/creatorcash` module.
  - Intent 0045 (disputes) carries the two-person request that releases or cancels a hold.

## Out of scope
- Who is eligible and the targets (intent 0041).
- Payout batches, minimum, carry-over and bank export (0043).
- The Founding guarantee top-up (0044).
- Disputes and the two-person creator cash change screen (0045).
- Migrated creator cash (0046).
- Building qualification in points: points gets counts, never raw view logs.
- Detecting "original" content or bots (backend).
- The app's creator screens (tripbuddy-app).
- A monitor alert on creator cash. None is in Spec §6, and T38 needs a playbook first.

## Open questions
Each one has a proposed default (marked [proposal] in spec.md) and its owner.
1. Budget X per month (Finance). Default: no default. The close job refuses to run without a
   value for the month.
2. Rate-drop formula (Finance). Default: HowItWorks' reading, `rate' = max(floor, rate × B ÷ E)`
   (`BuddyPoint_HowItWorks_draft_16.md:65`), applied once per month at close. With the spec
   values both metrics fall to the same 0.6 of their rate, so one factor serves both.
3. Order of the cap and the budget (Finance). Default: the cap first, then the budget. The part
   over the cap is not owed and never held. The cost: at the floor, a capped creator gets
   1,200,000 LAK (2,000,000 × 0.6). Under HowItWorks' order (cut, then cap) the same creator can
   still get 2,000,000. The guarantee (0044) comes after both.
4. How to split the held amount between creators (Finance). Default: in proportion to each
   creator's amount after the rate drop.
5. Do views during a ban, or while the switch is off, ever pay (Product owner)? Default: no. The
   post's day is decided and never paid later, as for points.
6. Which sources count as "Home feed or Discover" (Product owner + backend lead). Default:
   `for-you`, `following` and the new `discover`. `profile`, `search`, `sound`, `link` and
   `other` don't count.
7. Meaning of "reported" and "Not interested" views (Product owner). Default: a view by a viewer
   who reported the post or marked it "Not interested", at any time before the check ends.
8. Does a view by another creator count (Product owner)? Default: yes. The spec excludes only the
   post's own creator.
9. Day 1 of the 60 days (Product owner). Default: the Lao day of `posted_at`, so days 1 to 60.
10. When the backend's check ends, and when the close runs (Finance + backend lead). Default: the
    last correction arrives by the end of the 14th of M+1, Lao time. The close runs on the 15th at
    [02:00] Lao time.
11. Rate changes (Finance). Default: each day keeps the rate it was decided at. Finance changes
    rates only from the 1st of a month.
12. A post deleted or made private later (Product owner). Default: days already counted stay. The
    backend stops sending counts after it.
13. Kill-switch key (Tech lead). Default: `creator.earn`, a new key seeded off.
14. Does `payout_ready` gate earning? **Decided as Business #22 (owner, 2026-12-09;
    RewardMechanism `:458`): payout-only gate.** Earning ignores `payout_ready`. A post earns from
    its first day if the creator has a basis (founding or target) on the Lao posting day. Intent
    0043's `not_payout_ready` rule holds the cash until the check passes (Business `:227`, Spec
    `:206`, `:247`).

Acceptance: the product owner merges this PR (intent and spec, written ahead of the code). The
rates and budget need Finance, and the money design needs the tech lead.
