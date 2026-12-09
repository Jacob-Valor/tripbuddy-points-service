# Intent: Who earns creator cash, and from when (step 0b, creator eligibility)
Author: points service (Paper Plane), from the owner's decisions of 2026-12-09 on step 0b "Creators:
cash, not points". Origin: idea (Business §6.1, Spec §5.1, decision C1). Record: none. Status:
draft. Spec source: `tripbuddy-point` `origin/main` `ae8e7fc` (draft 16, with decision #22).

## Problem
Creators earn cash in LAK, never points (Decisions C1, decided 2026-11-27, `Decisions.md:151`;
Spec §5.1 `BuddyPoint_Spec_draft_16.md:238-240`). The points service has the cash ledger
(`creator_earnings`, `db/migrations/00014_spend_and_creator_cash.sql:209-229`) and the old-wallet
migration writes opening cash rows into it (`internal/ledger/migration.go`, intent 0025). Nothing
in this service knows **who is a creator, and from which day their new content may earn**. So no
other 0b intent can be built:
- 0042 (pay from views) must not pay a post whose author was not eligible on the day it was posted.
- 0043 (payout) must leave out a creator whose identity check is not done (Spec §5.1
  `BuddyPoint_Spec_draft_16.md:247`; `BuddyPoint_Sequences_draft_16.md:2250-2252`).
- 0044 (Founding Creator guarantee) needs each Founding Creator's 12-month window.
- 0046 (migrated creator cash) needs the first day a creator met the basics (18+, verified
  identity, Creator Terms) to know whether they qualified within [6 months] of the 0b launch
  (Business §6.3 `BuddyPoint_RewardMechanism_draft_16.md:245`; Spec A `:421`).

The rules (Business §6.1, `BuddyPoint_RewardMechanism_draft_16.md:216-227`):
- **Founding Creator** (invited): earns "from the **later of Phase 0b launch or their invite
  date**, for **[12 months]**, no target" (`:222`; Spec A `:420`).
- **Everyone else**: phone-verified Tripbuddy followers ≥ max([100], [1%] of monthly users) **and**
  qualified views in the last 30 days ≥ max([1,500], [0.5%] of all qualified views). "The targets
  are recalculated on the first day of each quarter from the previous month. Each creator's own
  numbers are checked at every month close; passing → eligible from the next day, failing → new
  content stops earning from the next day" (`:223`; Spec A `:422`; HowItWorks `:69`).
- **All creators**: "Before the first payout every creator must be 18+, have a verified identity
  and a bank account in their own name, and have accepted the Creator Terms (`payout_ready`).
  This gates payout only, not earning (#22, owner 2026-12-09): creators earn from day 1 and owed
  cash is held until the check passes. Falling below the target stops new content from earning;
  content already earning continues to its day 60" (`:227`; Spec §3.3 `:206`, §5.1 `:247`).

The facts behind these rules live in two other systems, neither of which tells points anything
today:
- **Identity** (design): creator roles `creator` and `founding_creator` with dates and a second
  approver for invites (`architecture/identity-schema/00005_roles_orgs.sql:13-33`); KYC level
  `creator_payout`, 18+, "name matches the bank account", verified only by a person
  (`00006_launch_fixes.sql:24-31,51`); consent `creator_terms` (`00006:80-82`). The built
  identity (`tripbuddy-auth/internal/auth/kyc.go:67-70,190-196`, same on
  `origin/feature/identity-service`) has only KYC
  `level_1` and `level_2`.
- **Backend** (`origin/develop`): followers (`social_follows`, `app/db/models/social.py:208-215`),
  phone verification (`users.phone_number_verified`, `app/db/models/user.py:66`), the creator
  program (`users.creator_status`: NONE, PENDING, APPROVED, REJECTED, SUSPENDED, `user.py:72`),
  and from 0042 the qualified views (owner, 2026-12-09: the backend qualifies views).

## Proposed outcome
- **One event tells points each creator's state.** Points learns eligibility from a new signed
  event `creator.eligibility_changed` (owner, 2026-12-09), on the same pattern as
  `user.earning_changed` (`docs/events.md` §6, intent 0018): a full snapshot per user with a
  per-user `version`, any delivery order, a retry never changes anything twice. The snapshot
  says: the Founding Creator window, the latest month-close target result with its numbers, and
  one flag `payout_ready` (18+, KYC `creator_payout` verified, Creator Terms accepted).
- **Points decides per Lao day.** From the snapshot in force on a Lao day, points answers "may new
  content posted by this user on this day earn, and on what basis (founding or target)". 0042 asks
  this once per post, for the Lao day the post was published; a post that may earn keeps earning to
  its day 60 whatever happens later (Business §6.1 `:227`). `payout_ready` does not gate earning
  (Business #22, `BuddyPoint_RewardMechanism_draft_16.md:458`); it gates payout (0043).
- **Points keeps the record.** Every snapshot is kept for good (finance and disputes need to see
  why a post did or did not earn). One row per creator holds the latest state and the first time
  the creator was `payout_ready`, never cleared or moved later **[proposal]**. 0042, 0043 (the
  payout builder and its ban port), 0044, 0045 and 0046 lock this row before anything else,
  except 0042's month advisory lock, which comes before it, and, in the event transaction, the
  `inbound_events` row (and `user_status` for 0043's ban port).
- **One launch day for all of 0b.** A points setting `CREATOR_LAUNCH_DAY` (a Lao date, no default)
  is the "Phase 0b launch" of Business §6.1 (`:222`) and §6.3 (`:245`): the later of the day 0b is
  switched on in production and the day identity's `creator_payout` KYC and Creator Terms consent
  go live. Planned 2026-12-17 **[proposal]**. 0043, 0044 and 0046 use this one setting and its
  6-month deadline; nothing else defines the launch day.
- **Staff see it.** The points dashboard gets a read-only creators list and creator page: basis
  and eligibility today, Founding window, last target check (followers and views against their
  targets), `payout_ready` and its first date, and the history of changes.
- **Others compute, points pays** [proposal]: the backend computes the targets and each creator's
  numbers at the month close (it owns followers, qualified views and monthly users); identity
  holds the roles, KYC and consents and sends the event. Identity's design already has the
  pattern (`user.earning_changed`, `00007_earn_eligibility.sql:52-82`, transport ID22), but it is
  not built: the built identity has no `earning_changed` producer and publishes its outbox to the
  Redis stream `idn:events` (`tripbuddy-auth` `origin/feature/identity-service`,
  `internal/events/envelope.go:1,12`), not to points' signed HTTP endpoint. Points never computes
  followers or views itself.

## Affected users and systems
- Creators: whether their new content earns cash, from which day; Founding Creators from their
  invite. App screens are not in this intent.
- Finance and BD: the creators list and page in the points dashboard (read-only).
- Identity (**new producer work**): a creator eligibility view over `account_roles`,
  `kyc_requests` (`creator_payout`) and `consents` (`creator_terms`); the outbox row on every
  change, with `accounts.status_version` bumped (as the design `00007_earn_eligibility.sql` does
  for `user.earning_changed`); delivery of those rows to `POST /internal/v1/events` over the
  signed HTTP relay (today it publishes only to Redis `idn:events`); the `creator_payout` KYC level
  and Creator Terms consent built; an identity call the backend uses to record each month-close
  target result; the same `CREATOR_LAUNCH_DAY` value for `founding_from`.
- tripbuddy-backend (**new work**): the quarterly targets and the month-close check per creator,
  sent to identity (data shape in spec.md).
- This service: event handler, a new migration (two tables), grants in `db/roles.sql`, a pure
  rule, two staff routes, the contract, the dashboard screens.
- Other 0b intents: 0042 calls the rule; 0043 reads `payout_ready`; 0044 reads the Founding
  window; 0046 reads `payout_ready_first_at`.

## Constraints
- Money rules (AGENTS.md, skill `ledger-money-rules`): the event writes no money. No
  `creator_earnings` row, no point entry, no wallet change, no feed item. It is stored in one
  transaction with its `inbound_events` row (same dedupe as every event, `docs/events.md` §5).
- Lao day (Asia/Vientiane) for every date in the rule; times stored UTC.
- No personal data in the event or in points: no name, date of birth, ID number or bank account.
  Only booleans, dates of the creator windows and counts.
- Committed migrations are never edited: the tables come in a new migration.
- Legal (Business §11.1 `:466-468`): creator cash as e-money, creator KYC, tax all block 0b; this
  intent records eligibility only and pays nothing.
- Phase: one launch 17–23 Dec 2026 (Business `:60`). Written after the launch freeze; code after
  the owner accepts this intent. Needs the identity and backend producers before anything earns.
- Build order of the 0b intents: 0041 → 0042 → 0045 → 0043 → 0044 → 0046. Each takes the next free
  migration number at build time, renumbers on rebase and runs `make check` after every rebase.

## Out of scope
- Paying views and clicks (0042), payout batches and the bank account (0043), the Founding Creator
  guarantee (0044), disputes (0045), migrated creator cash and its conversion back to points (0046).
- Holding creator cash on a ban (Spec §3.2 `:194-198`): eligibility does not change on a ban; the
  hold belongs to payout (0043).
- The identity and backend producers themselves (other repos; this intent states what points
  needs from them).
- Inviting Founding Creators from the points dashboard: invites are made in identity, with a
  second approver (`00005:25-31`).
- App screens for creators.

## Open questions
Each has a proposed default the spec uses until someone decides.
1. **Who sends the event** (tech lead + identity lead + backend lead). Default: identity, because it
   holds roles, KYC and consents and its design already has `user.earning_changed` with the
   per-user version (not built; see "Proposed outcome"). Alternative: the backend sends it and
   asks identity for KYC and consents.
2. **Who computes the targets and stores the result** (tech lead + backend lead). Default: the
   backend computes both the quarterly targets and each creator's numbers, and records the result
   in identity (`account_roles` role `creator`, source `target_met`; identity's
   `granted_by = 'points'` comment changes to the backend). Points only stores what it receives.
3. **Does earning need the identity check, or only payout.** **Decided: Business #22** (owner
   2026-12-09, `BuddyPoint_RewardMechanism_draft_16.md:458`): the check gates payout only.
   Earning ignores `payout_ready`; cash accrues, and 0043's rule `not_payout_ready` holds it until
   the check passes; 0046 reads `payout_ready_first_at`. Business §6.1 `:227`, Spec §3.3 `:206`
   and §5.1 `:247` now say the same. It was a question because, before #22, §6.1 listed verified
   identity under "Who can earn" and §3.3 said "Creator earnings: 18+" (`tripbuddy-point`
   `ae8e7fc^`, the text #22 replaced).
4. **The value of `CREATOR_LAUNCH_DAY`** (product owner). Definition decided across the 0b
   intents: the later of the 0b switch-on in production and identity's `creator_payout` KYC and
   Creator Terms go-live. Planned value: 2026-12-17, the first launch day (Business `:60`)
   **[proposal]**.
5. **Which views count for the views target** (BD, decision #4 open). Default: Reel qualified views
   only, as written ("qualified views"); photo clicks do not count. A photo-only creator can then
   qualify only as a Founding Creator.
6. **Followers counted when** (BD). Default: followers whose phone is verified at the time of the
   check, not at the time they followed.
7. **Rounding and windows** (BD). Default: targets rounded up to a whole number; "last 30 days" =
   the 30 Lao days ending on the month's last day; "0.5% of all qualified views" = all qualified
   Reel views in the previous calendar month; monthly users = Spec D.1 (`:574`, a lower bound
   until counted opens exist, `:553`).
8. **The first check after launch** (BD). Default: the first check is the 31 Dec 2026 close, with
   the floor targets (100 followers, 1,500 views) and the qualified views counted since launch.
   Before 1 Jan 2027 only Founding Creators earn.
9. **Does backend `creator_status = APPROVED` gate cash** (product owner + backend lead). Default:
   the backend runs the target check only for APPROVED creators; a SUSPENDED creator's next check
   fails. A Founding Creator invite implies approval.
10. **Content made in a Founding window, after it ends** (product owner). Default: like a failed
    target, a post that was allowed to earn on its publication day earns to its day 60.
11. **Is passing the basics once enough** (product owner; 0046 open question 2). Default:
    `payout_ready_first_at` is never cleared or moved later **[proposal]**, so a creator who was
    once `payout_ready` counts as qualified for 0046 even if the flag turns false later.

Acceptance: the product owner merges this PR. The spec is in the same PR so 0042–0046 can cite its
contract; it is a money-adjacent change, so the tech lead reviews it.
