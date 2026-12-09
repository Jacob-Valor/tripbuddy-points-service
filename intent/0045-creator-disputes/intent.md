# Intent: Creators can dispute their monthly cash statement, and staff fix it with a second person
Author: points service (Paper Plane), for step 0b "Creators: cash, not points" (owner decisions
2026-12-09). Origin: idea (Spec §5.1 :246, §6 Support :316; SLA :167). Record: none.
Status: draft.

Line numbers below are in `tripbuddy-point` at `ae8e7fc` (`docs/spec-source.md` names
the draft). Spec = `draft_16/BuddyPoint_Spec_draft_16.md`, SLA =
`draft_16/BuddyPoint_SLA_SOP_draft_16.md`, Sequences = `draft_16/BuddyPoint_Sequences_draft_16.md`,
Decisions = `draft_16/Decisions.md`.

## Problem
From Phase 0b creators earn cash in LAK, never points (Decisions C1, `Decisions.md:151`, decided
2026-11-27; Spec §5.1 :240). Each month has a statement: the month closes on its last day, the
final amount is fixed on the 15th, the creator may dispute it **until the [20th]**, and payment is
made **by the [25th]** (Spec :245-247, Appendix A :428). The spec promises the creator a service
level and a way to fix a wrong amount, and this service has nothing for either:

1. **Service level.** First answer within [1 working day], resolved before the payment on the
   [25th] (SLA :167). If we miss the payment, the creator is paid within [2 working days] (SLA
   :266, a proposed remedy). Nothing records when a dispute arrived, when it was answered or how it
   ended, so none of this can be measured (SLA §2 asks for a measured number before a promise goes
   into a contract).
2. **Intake.** "A human contact in the app (WhatsApp / Messenger, to confirm)" (Spec §6 Support
   :316). The channel is not chosen, and "a user's support question is answered" is not measured
   because no support tool is chosen (SLA :31).
3. **The fix.** A wrong closed month changes only through a new `adjustment` row with a second
   approver and a reason of 5+ characters (Sequences :2204-2207, :2219). Spec §6 :308 (and
   Appendix A :451) says "any manual change to a `creator_earnings` row" needs a second approver
   regardless of size, and "each request is an `adjustment_requests` row". The table refuses such a
   row without `approval_id` and reason (`db/migrations/00014_spend_and_creator_cash.sql:257-259`).
   But no request flow exists for creator cash: `adjustment_requests` (00007) and `internal/adjust`
   move **points** only, and `approval_id` on `creator_earnings` is free text with no link to
   anything.
4. **Payment.** Nothing says whether an open dispute stops the creator's line in the monthly payout
   batch (intent 0043), or what happens to a dispute that arrives after the 20th or is accepted
   after the 25th.

Who is affected: every creator paid from Phase 0b (intent 0041's `CREATOR_LAUNCH_DAY`, planned
2026-12-17 **[proposal]** of 0041), the staff who answer them, finance who pay, and the second
approver.

## Proposed outcome
1. A creator with a question about a monthly statement contacts TripBuddy through the human contact
   the app links to (Spec :316). Staff record the dispute in the points dashboard the same day:
   creator, statement month, channel, when the message arrived, what the creator claims.
2. The dashboard lists disputes with two due times: first answer (by 18:00 on the next working day
   **[proposal]**, our reading of "[1 working day]") and resolved (before the 25th payment).
   Overdue ones are marked. Staff mark the first answer when they send it.
3. A dispute ends one of two ways.
   - **No change.** Staff record why, and the creator is told.
   - **Corrected.** Staff file a creator cash correction (amount in LAK, a reason the creator will
     read). A different person with `bp.approve` approves it. Approval writes one `adjustment` row
     in `creator_earnings` and closes the dispute as corrected, in one transaction. A rejected,
     withdrawn or expired correction leaves the dispute open for a new decision.
4. The correction flow is the existing staff adjustment flow (`adjustment_requests`), extended to
   creator cash as Spec §6 :308 says: always a second person, 72 h expiry, withdraw, the same
   step-up and self-adjustment rules. The same **creator cash request** serves intent 0043
   (`fraud_deduction` for fraud found later) and intent 0042 (release or cancel a budget hold: a
   release writes a `hold_release` row, a cancel writes no money). Every approval locks the
   creator's `creators` row (intent 0041) before it writes, as every other writer of owed cash does.
5. **An open dispute does not hold the payment** **[proposal]** (open question 3). The 25th batch
   pays what the creator's rows add up to when finance builds it. A correction approved before the
   batch is built is in it. A correction for an on-time dispute approved after that month's batch
   was built is paid in an extra batch within [2 working days] of its approval (SLA :266)
   **[proposal]** when intent 0043 admits the creator to an extra batch (a `paid` line for that
   month, or a last line that is `failed`); any other creator is paid in the next monthly batch.
6. A dispute that arrives after the 20th is still recorded, marked late, and decided the same way
   **[proposal]**. Its correction is paid in the next monthly batch not yet built when it is
   approved. The target date (`pay_by`) is fixed at approval from the batches that exist then.

## Affected users and systems
- Creators: get a dated answer and a correction they can see. The reason on the correction is shown
  to them (Spec §6 :308: "the user's History shows the reason only").
- Staff with `bp.adjust` (record, answer, decide, request a correction or a hold decision) and
  `bp.approve` (approve): points dashboard (`web/`), new dispute screens, creator cash requests in
  the adjustments screen, Release and Cancel on intent 0042's budget holds list.
- Finance: payout batches (intent 0043) include approved corrections and hold releases; the build
  screen shows how many disputes are still open for that month.
- This service: a new `creator_disputes` table and staff routes in `internal/adjust`,
  `adjustment_requests` extended to creator cash (new migration). On approval `adjust` writes the
  row through `internal/creatorcash` (intent 0042) after locking the `creators` row of
  `internal/creator` (intent 0041).
- tripbuddy-backend and app: link the human contact on the creator statement screen, with the
  dispute deadline. No new event or API in this intent.
- Identity: nothing new if the existing permissions are reused (open question 4).

## Constraints
- Money rules (AGENTS.md, skill `ledger-money-rules`): `creator_earnings` stays append-only
  (00014:285-291); a correction is a new row; one transaction for the request decision, the row,
  the dispute and the audit; integer LAK; the deadlines use the Lao date (Asia/Vientiane).
- Spec §6 :308: every manual change to `creator_earnings` needs a second, different approver,
  whatever the size. Decisions #16 (`Decisions.md:65`; threshold, "payout batches always") is still
  open.
- A new table or column needs a new migration; 00014 and 00007 are never edited.
- Money change: tech-lead review (AGENTS.md). Payment rules: finance.
- Build order for the six 0b intents: 0041 → 0042 → 0045 → 0043 → 0044 → 0046. Each takes the next
  free migration number at build time and renumbers on rebase. This one needs 0041's `creators`
  table and grants and 0042's `creator_budget_holds`, `hold_release` kind and `creatorcash` module;
  intent 0043 needs this one (batches, the extra batch, the open-dispute count).

## Out of scope
- An in-app dispute form or a dispute event from the backend (open question 1 gives the data shape
  for later).
- The creator's statement screen in the app (intent 0042 and the backend) and messages to the
  creator; staff answer in the chat channel.
- Disputes about eligibility (intent 0041), the Founding Creator top-up (intent 0044), migrated cash
  (intent 0046) or a failed bank transfer (intent 0043). Staff handle those through their own
  intents; a correction to the amount still uses the flow above.
- Vendor statement disputes (Spec §5.2, intent 0026) and user take-back appeals (Spec :316).
- A monitor alert for overdue disputes (T38: no alert without a playbook); the dashboard marks
  them.
- Holding a payment because of a dispute.

## Open questions
Each has a proposed default; the code follows the default unless the owner decides otherwise.

1. **Intake channel** (Spec :316 "to confirm"). Default: the app links to WhatsApp or Messenger, and
   staff record each dispute in the dashboard. An in-app form later sends `user_id`, statement
   month, message and time to points through the backend. Decides: product owner.
2. **Does points record disputes?** Default: yes, in a new `creator_disputes` table. Without it the
   SLA cannot be measured and the correction has no link to the complaint. Decides: product owner,
   tech lead.
3. **Does an open dispute hold the creator's payment?** Default: no (outcome 5); the creator gets
   the amount nobody disputes on time. Alternative: hold the creator's whole line until resolved.
   Decides: product owner, finance.
4. **Permissions.** Default: record, answer, decide and request need `bp.adjust`; approve needs
   `bp.approve` and step-up; read needs `bp.read`. No new permission. Alternative: `bp.dispute`
   for support staff who may not move money. Decides: product owner (identity adds the grant if
   chosen).
5. **A dispute after the 20th.** Default: recorded, marked late, decided the same way, its
   correction paid in the next regular batch. Alternative: refused. Decides: product owner.
6. **A correction approved after the monthly batch.** Default: on-time dispute, extra batch within
   [2 working days] of approval when intent 0043 req. 3 (`extra`) admits the creator (a `paid` line
   for that month, or a last line that is `failed`; the [100,000 LAK] minimum does not apply to
   them); any other creator, and a late dispute, the next monthly batch. Decides: finance.
7. **Working day.** Default: Monday to Friday, 08:00-18:00 Lao time (SLA :153), no holiday calendar
   until finance gives one. Decides: finance, product owner.
8. **Size and sign of a correction.** Default: either sign, at most ±[2,000,000 LAK] per request
   (the monthly creator cap, Spec A :426); a negative correction may leave the creator owing, taken
   from future earnings as for fraud (Spec :250). Decides: finance.
9. **Separate table for creator cash requests.** Default: extend `adjustment_requests` (Spec :308).
   Alternative: a new table like the issue log's approvals (intent 0030). Decides: tech lead.
10. **Who may create owed cash.** Approving a creator cash request needs `bp.approve` and step-up;
    intent 0043's batch approval needs `bp.payout` as well. Default: accept it, because the batch
    approval is the second gate before money leaves. Alternative: require `bp.payout` on creator
    cash approvals too. Decides: finance.
