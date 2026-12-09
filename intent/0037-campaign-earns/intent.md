# Intent: Campaign earns with a per-user daily quota (ledger option C, step 3)
Author: points service (Paper Plane), from the product owner's choice of option C (intent 0028).
Origin: idea (`tripbuddy-point/draft_16/option-c-design.md` §2, §5, §6 "Earn (campaign)", §11
"Not built: campaign earns with daily quota"). Record: none. Status: draft.

## Problem
Intent 0030 (PR #57) lets BD create a sponsor campaign (sponsor account, activity,
`quota_per_user_day`, `starts_at`, `ends_at`) and end it with a refund of the unused points, but
nothing pays a user from it: "the campaign earn that pays it is a later producer"
(`internal/issue/campaign.go`). The product needs it:
- Business §3 (Play): "Sponsor games (Phase 3) · Set by the sponsor · During the event; sponsor pays
  (Spec §2.4) · Set by the sponsor · Right away"; Business §2: sponsor games do not count toward the
  [150]/day limit; Business §10: step 3 "Sponsors" is in the one launch (17–23 Dec 2026).
- Spec §2.4: "Sponsors buy points at [12 LAK] … paid before the event. Points not handed out are
  refunded at 12 LAK." The purchase is in the issue log (#54); without a producer nothing is handed
  out, so every sponsor would get everything back and no sponsor point would ever exist.
- Spec §6 kill switches: "each sponsor game"; the key `game.sponsor.<id>` is stored but read by
  nothing. Spec §3.3: sponsor games are [18]+.
- Option C exists for sponsors (intent 0028): a sponsor statement (#56) is exact only when points
  actually flow from `sponsor:{sid}` into `user:{id}:sponsor:{sid}`. Today `given` is always 0.

## Proposed outcome
- When a user completes a sponsor activity (a sponsor game round, a sponsor quest step, a kiosk
  check-in at a sponsor's stand), tripbuddy-backend sends one new signed event. This service pays
  the campaign's points per action from the sponsor's account into the user's wallet, right away
  (not locked), at most the campaign's quota per user per Lao day, only while the campaign runs.
- It stops exactly when the sponsor's prepaid points run out: an action the account can no longer
  pay earns 0 (outcome `sponsor_empty`), is never paid later, and a top-up (a new approved purchase)
  pays only actions after it. The sponsor never pays for more points than it bought, and Tripbuddy
  never pays a sponsor's reward.
- Points stay on option A: a campaign earn is an ordinary A earn (`type = earn`, `category = play`,
  `funded_by = sponsor:{sid}`); while `ledger.funder_shadow` is on, the funder shadow mirrors it
  into `user:{id}:sponsor:{sid}` like any sponsor-funded earn, so spend rule v1 uses it first and
  the statement shows it as given. The shadow is on before the rule is (open questions, tech lead).
- Staff see, per campaign, how many points were paid to how many users and how many actions were
  refused and why.

## Affected users and systems
App users 18+ (earn from sponsor activities; younger users never see them, enforced by the
backend, Spec §3.3); sponsors, BD and Finance (statements, refunds); tripbuddy-backend (**new event
and an outbox producer: a backend PR is needed**; it must also know the campaign id for each
activity it runs); this service (ledger event handler, campaign table, migration, contract,
reconcile); points dashboard (campaign totals, intent 0038). Vendors and creators: nothing.

## Constraints
Money rules (AGENTS.md, skill `ledger-money-rules`): never below 0 (the sponsor account and every
slice, the hard stop), unique `rule_key`, one transaction per write (event, wallet, entry, sponsor
draw, shadow), integers, Lao day for the quota. Who earns (T41): banned and not-eligible users get
nothing. Legal (Business §11.1): "Sponsor promotions" and VAT on sponsor sales block switching
step 3 on, so the new earn rule ships switched **off** and is turned on per environment only after
Legal answers. Launch freeze 17 Dec: review after launch. Money code needs tech-lead review.

Depends on #57 (intent 0030, migration 00025: `campaigns`, sponsor slices, `campaign_refunds`;
stacked on #54 / 00024; open). The shadow mirror uses #53 (intent 0033, `entry_moves`; merged into
`develop`) when it is on.

## Out of scope
Variable prizes (a game score deciding the points); several active campaigns sharing one sponsor
account (#57 allows one); a campaign ending itself at `ends_at` (staff end it, #57); per-campaign
kill switch `campaign:{id}` (design §7: one active campaign per sponsor makes `game.sponsor.<sid>`
the same thing); budget-at-20 % alerts; sponsor rewards on the spend side (Business §4.1); app
screens; end-account slices (intent 0036); dashboard screens (intent 0038).

## Open questions
- Backend lead: event name and payload (proposed in spec.md); where the backend keeps the campaign
  id of each sponsor activity it runs; that `activity_id` is unique per completed action.
- Product owner: points per action fixed per campaign (proposed) or variable per action.
- Product owner: when the quota leaves less than the points per action, pay the rest (proposed,
  like the daily cap) or nothing.
- Product owner + BD: when the sponsor account holds less than one action's points, pay nothing
  (proposed: `sponsor_empty`; the remainder is refunded at the end) or pay what is left.
- Product owner: should the [150]/day monitor rules (`points_spike`, `points_day_high`) count
  sponsor earns (today `v_earn_entries` includes every earn except `source_type = 'migration'`,
  excluded since migration 00019).
- Tech lead: a C table (sponsor slices, campaigns) now gates an A earn before reads move to C
  (spec "Areas of concern").
- Tech lead: the shadow opens a user's accounts from the wallet as TripBuddy-funded, so sponsor
  points paid while `ledger.funder_shadow` is off are later counted as TripBuddy's (spec "Areas of
  concern"). Default chosen: `ledger.funder_shadow` is on, and its 14-night proof
  (`ops/funder-shadow.md`) has started, before `earn.rule.sponsor_activity` is turned on; the
  runbook step for turning the sponsor rule on checks it. Still open: what to do with the sponsor
  rule when a stop rule turns the shadow off while campaigns run.
- Legal: §11.1 sponsor promotions and VAT, before `earn.rule.sponsor_activity` is turned on.
- Carried (defaults as chosen elsewhere): spend rule v1 sponsor first; hard-stop budgets; [12] LAK
  a sponsor point (Spec §2.4, prepaid); sponsor take-backs are not refunded to the sponsor.

Acceptance: the product owner merges this PR (intent, spec and plan together, written ahead of the
code so the build can start once #57 merges and the backend agrees the event). Money changes need
tech-lead review.
