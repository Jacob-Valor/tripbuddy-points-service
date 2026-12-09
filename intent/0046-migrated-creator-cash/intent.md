# Intent: Migrated creator cash: paid when the creator qualifies, else back to points
Author: points service (Paper Plane), from the owner's step 0b decisions (2026-12-09: creators are
paid cash, never points; points learns creator status from identity events). Origin: idea (Business
§6.3, Spec §5.1, Spec B.0 step 3; spec source `docs/spec-source.md`, tripbuddy-point `ae8e7fc`,
where every spec-repo line below is checked). Record: none. Status: draft.

## Problem
The old wallet migration (intent 0025) turns old creator points into opening creator cash: one
`creator_earnings` row per user, `kind = 'migration'`, key `migration:<user_id>`
(`internal/ledger/migration.go:15-23`, `db/queries/ledger.sql:155-161`; Spec B.0 step 3,
`BuddyPoint_Spec_draft_16.md:472`). Nothing says what happens to that cash next. Intent 0025 left
"the creator cash module and its payout (0b)" out (`intent/0025-old-wallet-migration/intent.md:33`).

The product rule has two halves:
- Paid in the first payout after the creator passes the eligibility check (18+, verified identity,
  accepted Creator Terms) and reaches the payout minimum (`BuddyPoint_Spec_draft_16.md:247`).
- **Never forfeited.** If the creator does not qualify within [6 months] of Phase 0b launch, the
  cash goes back into their Buddy Point wallet at 10 LAK per point
  (`BuddyPoint_RewardMechanism_draft_16.md:245`; Spec Appendix A,
  `BuddyPoint_Spec_draft_16.md:421`).

The second half already sits inside the Spec: §5.1 says migrated cash "of creators who never
qualify goes back to points (Business §6.3)" (`BuddyPoint_Spec_draft_16.md:247`), while Spec B.3
says "Points and cash never share a table, and no endpoint converts one into the other"
(`BuddyPoint_Spec_draft_16.md:510`). The table cannot hold it either. `creator_earnings` allows
six kinds (`db/migrations/00014_spend_and_creator_cash.sql:215`). `adjustment` and
`fraud_deduction` need a second approver (`:257`). `month_close` takes any sign without one
(`:234`), but it is the monthly close row, with `period_month` and key
`month_close:<user>:<YYYY-MM>` (`:246-249`). No kind fits a one-way return.

How many users this touches is unknown. Spec D.6 has run only on the development database (33
users, intent 0025). The old creator points come from a parked feature (`SCAN_CREATOR_SHARE`,
`GO_WITH_BONUS`), so the count may be zero. Decision #13 ("converting old points") is open with
Finance (`draft_16/Decisions.md:62`).

## Proposed outcome
- A user with migrated creator cash keeps it as cash while the 6 months run. When the 0b
  eligibility check first passes (intent 0041: `creators.payout_ready`, first true at
  `creators.payout_ready_first_at`), the cash is part of what they are owed and is paid by the
  normal monthly payout (intent 0043) once they reach the minimum. Nothing new is built for that
  half: it is a requirement on 0041 and 0043.
- A user who has not passed the check by the deadline gets the cash back as Buddy Points, once,
  rounded up to a whole point. They see one History line ("Old creator cash returned as points").
  The points are spendable at once and count as activity, so their 12-month expiry clock restarts.
- Finance sees the list and the totals before anything is written, signs them off, and then ops
  runs the return. The creator cash owed falls by the returned LAK; the points liability rises by
  the points × 10 LAK, plus at most 9 LAK of rounding per user.
- No endpoint, no screen, and no person can turn points into cash, or cash into points, in any
  other case. Spec B.3 gets one written exception for this rule (pending owner decision, open
  question 1).
- **Built only if needed.** If the production import writes no `migration` cash row, the code is
  not built and this intent closes with the policy answers only.

## Affected users and systems
- Users with old creator points: the History line, wallet balance, expiry clock.
- Finance: the creator cash owed, the points liability, rounding, sign-off before the run
  (Decision #13).
- Ops: one command run after the deadline, and re-runs for held users.
- On-call: the return must not page the spike rules.
- Identity (through intent 0041): the eligibility event and `creators.payout_ready_first_at`.
- Intent 0043 (payout): owed amount, the shared lock, and leaving out cash that belongs to points.
- tripbuddy-backend: the History text for the new reason code; the reminder push (app lane).
- This service: a migration, the ledger module, one command, a runbook.

## Constraints
- Money rules (AGENTS.md, skill `ledger-money-rules`). Both ledgers stay append-only. Unique
  `rule_key` and unique `idempotency_key`: a re-run never returns twice. One transaction holds the
  `creators` lock, the wallet lock, the cash row, the point entry, the wallet update and the
  record. Integer LAK and integer points. The day is the Lao date.
- Creator cash is LAK and is never points (Decision C1, `draft_16/Decisions.md:151`). This rule
  moves value one way only: unclaimed migrated cash into points. Points never become cash.
- Every manual change to a `creator_earnings` row needs two approvers
  (`BuddyPoint_Spec_draft_16.md:308`, Appendix A `:451`). The return is a system rule, not a
  manual change: see the open question for the owner.
- Legal: whether creator cash or points are e-money (Business §11.1, Decision #10,
  `draft_16/Decisions.md:59`).
- The deadline is about six months after launch (mid-2027). The code is not needed before then, so
  it waits for the production import result and the owner's answers.
- Depends on intent 0041 (the `creator.eligibility_changed` event, the `creators` row and the one
  0b launch day setting `CREATOR_LAUNCH_DAY`), intent 0042 (its "creator cash kinds and switches"
  migration adds the kind `to_points`) and intent 0043 (payout builder, `user_status.deleted_at`).
  Build order for step 0b: 0041 → 0042 → 0045 → 0043 → 0044 → 0046.

## Out of scope
- Paying migrated cash. That is intent 0043's normal payout, with the requirements written in
  `spec.md`.
- The eligibility check itself and the `creator.eligibility_changed` event: intent 0041.
- Any conversion of points into cash (rejected design C1, branch `feature/creator-points`), and any
  conversion of non-migration cash (`post_day`, `month_close`, `adjustment`) into points.
- Reminders to affected users before the deadline (backend and app lane; points can give the
  list). The History text for the reason code (backend and app).
- The deletion payout rule (Spec §3.2, `BuddyPoint_Spec_draft_16.md:195`): intent 0043, which also
  adds `user.deleted` and `user_status.deleted_at`. This intent only skips deleted users (question
  6).
- A dashboard screen. The return shows in the staff wallet lookup as an entry, and as a
  `creator_earnings` row wherever 0043 lists a creator's cash rows.

## Open questions
Each has a proposed default, used by `spec.md` until someone decides otherwise.
1. **Product owner, with Finance and Legal: Spec B.3 vs Spec §5.1 and Business §6.3.** The
   conflict is inside the Spec (`:247` against `:510`). Proposed: keep B.3 for every endpoint and
   every person, and add one exception. Unclaimed migrated creator cash returns
   to points once per user, after the deadline, by a system run that finance signs off. It moves
   one way only, and there is no endpoint for it. Spec B.3 text: "…and no endpoint converts one
   into the other. One exception (Business §6.3): migrated creator cash not claimed within
   [6 months] of Phase 0b launch returns to points once, by a system run; points never become
   cash."
2. **Product owner: what "qualifies" means.** Proposed: 0041's `payout_ready`, which is the rule in
   `BuddyPoint_Spec_draft_16.md:247` and `BuddyPoint_RewardMechanism_draft_16.md:245`: 18+,
   verified identity (KYC `creator_payout`) and accepted Creator Terms. The follower and view
   target and Founding Creator status do not count. Being payout-ready once before the deadline is
   enough, even if it later lapses (`payout_ready_first_at` is never cleared or moved later).
3. **Product owner: the deadline.** The 0b launch day is the one setting `CREATOR_LAUNCH_DAY`
   defined by intent 0041 (the later of the day 0b is switched on in production and the day
   identity's `creator_payout` check and Creator Terms consent go live; planned 2026-12-17
   **[proposal]**, `BuddyPoint_RewardMechanism_draft_16.md:388`, `:416`). 0043 and 0044 use the
   same setting, so there is one deadline. Proposed here: the deadline is that day + 6 calendar
   months at 00:00 Lao time, clamped to the month's last day when the month is shorter. The last
   day to qualify is the day before.
4. **Finance: rounding.** Proposed: round up to a whole point. For example, 12,345 LAK becomes
   1,235 points, worth 12,350 LAK. "Never forfeited" rules out rounding down. TripBuddy adds at most
   9 LAK per user.
5. **Product owner and Finance: automatic or two-person.** Proposed: automatic per row, with no
   `approval_id`. Each amount follows from stored rows that B.0 step 4 has already checked. The
   human gate is on the run: dry run, finance signs off the list and totals, then ops runs it with
   `RETURN_APPLY=true`.
   Alternative: each return as a two-person creator-cash adjustment. That needs an adjustment path
   for `creator_earnings` that does not exist yet.
6. **Product owner: which users are skipped.** Proposed: a banned user is skipped while banned
   (cash held, Spec §3.2 `BuddyPoint_Spec_draft_16.md:194-198`). They are returned on a re-run
   after the ban ends, or never if the cash is cancelled. A deleted user (`user_status.deleted_at`
   set, intent 0043 req. 14) is skipped: points on a deleted account are lost after the grace
   period (`:195`), so the cash stays for 0043's deletion rule. A creator with an open 0043 hold
   (`creator_payout_holds`, req. 13, for example fraud review) is skipped while it is open:
   points spendable at once would defeat the hold. A user who may not earn
   (`earn_eligibility.can_earn = false`, vendor or staff member) still gets the points back. This
   returns value they already own, and the import entry ignored eligibility too.
7. **Product owner: spike rules.** Proposed: leave the return out of `v_earn_entries`, as the
   import is (Spec §6 `BuddyPoint_Spec_draft_16.md:297`, migration 00019). One run may return
   many users in an hour. The P1 text then reads "excluding source_types `migration` and
   `migrated_cash`".
8. **Finance: Decision #13** confirms the whole rule (B.0 step 3 and this return) before the code
   PR's command runs in production.
9. **Tech lead: where the code lives.** Proposed: the ledger module, beside the old wallet
   migration (`internal/ledger/migration.go`), as in the 0b module map (0041 `creator`, 0042
   `creatorcash`, 0043 `payout`, 0045 `adjust`, 0046 ledger). The ledger already writes the
   `migration` cash row there, and `ledger/pgrepo` writes `to_points` by the 0b writer rule (each
   adapter inserts only its module's kinds), not as a departure. One new edge, `ledger → creator`,
   for 0041's deadline function and the `creators` lock (`creator/pgrepo.EnsureCreator`,
   `LockCreator`).
10. **Product owner: reminders.** Proposed: the app reminds affected users [30] and [7] days before
    the deadline, like expiry reminders (`BuddyPoint_Spec_draft_16.md:505`). Backend lane; the dry
    run gives the list.

Decided (owner, 2026-12-09; Business #22, `BuddyPoint_RewardMechanism_draft_16.md:458`,
tripbuddy-point `ae8e7fc`; 0041 open question 3): `payout_ready` is a **payout-only gate**, and
Spec §5.1 `:247` now says so. Earning ignores it, so a creator may earn view cash (`post_day`)
before they are payout-ready, and 0043's `not_payout_ready` holds that cash. For this intent: at
the deadline the return takes only min(migrated LAK, the creator's cash balance); the earned view
cash stays cash and waits for 0043.

Acceptance: the product owner merges this PR (intent and spec together). The tech lead reviews it,
because it is a money change. The code waits for the answers above and for a non-zero count of
`migration` cash rows after the production import.
