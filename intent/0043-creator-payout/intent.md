# Intent: Pay creators their cash: monthly payout batch, second approver, export, bank transfer record
Author: points service (Paper Plane), from the owner's decisions of 2026-12-09 (step 0b "Creators:
cash, not points"). Origin: idea. Record: none. Status: draft.

Sources (spec repo `tripbuddy-point`, `origin/main` ae8e7fc, `draft_16/`): Spec =
`BuddyPoint_Spec_draft_16.md`, RM = `BuddyPoint_RewardMechanism_draft_16.md`, HIW =
`BuddyPoint_HowItWorks_draft_16.md`, Seq = `BuddyPoint_Sequences_draft_16.md`, Dec =
`Decisions.md`, TechStack = `BuddyPoint_TechStack_draft_16.md`, SLA =
`BuddyPoint_SLA_SOP_draft_16.md`. Code paths are this repo at `develop` e4d9f0f.

## Problem
Creators earn cash in LAK, never points (Dec:151, C1 decided 2026-11-27). The cash is owed in
`creator_earnings` (`db/migrations/00014_spend_and_creator_cash.sql:209-265`), but nothing pays it.
Today there is no batch, no approval, no export, no way to record a bank transfer, and no screen.

- The spec says how creators are paid. The final amount is fixed on the 15th, disputes close on the
  [20th], and finance pays by the [25th] (Spec:246-247). The minimum is [100,000 LAK]; smaller
  amounts carry over and are paid anyway after [6 months] (Spec:248, RM:247, HIW:67). A deleted
  account is paid if it is owed ≥ [20,000 LAK] (Spec:195, Spec:411).
- Finance pays by manual bank transfer from a monthly export, BCEL One first. **Every batch needs a
  second approver before any transfer.** Each transfer becomes a `payout` row with the bank
  reference (Spec:247, Spec:308, Spec:451). Decision #16 "payout batches always" is still open
  (Dec:65).
- A P1 alert must fire when the payout export total differs from the approved total (Spec:297).
  That needs a stored approved total from 0b (Spec:300). No such table exists: `payout_batch_id`
  is free text on each row (00014:224) and `approval_id` has no foreign key (00014:226).
- Bans hold creator cash. A cheating ban holds it [90 days], cancelled if confirmed. A timed ban
  holds it until the ban ends (Spec:194, Spec:198, Spec:415). Points cannot tell the two apart:
  `user.banned` carries only `user_id` and `version` (`docs/events.md:216-231`,
  `contracts/events/user.banned.v1.schema.json`).
- Fraud: payment can be held or cancelled; fraud found later is taken from future earnings
  (Spec:250).
- Tax: withholding tax and receipts are not decided (Spec:249; Dec:59 #10 open; RM:467).
- Kill switch `payout.all` exists but is stored only (`internal/killswitch/killswitch.go:23`), and
  ops describes it as "vendor payouts" (`ops/kill-switches.md:19`). Spec §6 says it stops "all
  creator payouts" (Spec:287).
- The staff permission `bp.payout` is named as "later" (TechStack:485).

The planned flow is Seq:2223-2297 (flow 39). Its own gap list says the batch table is missing
(Seq:2297).

## Proposed outcome
1. From the [21st] **[proposal]**, after disputes close on the 20th, finance builds the **monthly
   payout batch** for a closed month in the points dashboard. Points lists every creator owed money
   and says, per creator, why they are in or left out: not ready to be paid (intent 0041
   `payout_ready`), held, below the minimum, or nothing owed. An **extra batch** **[proposal]** can
   be built any day after the month is closed, for late corrections (intent 0045) and failed
   transfers only.
   **Not ready to be paid is the only identity gate** (Business #22, decided by the owner
   2026-12-09: RM:458 at `tripbuddy-point` ae8e7fc). Creators earn before the identity check, and
   their owed cash is carried, never lost, until `payout_ready` is true; the first batch after that
   pays it all. Cash of creators who never verify builds up, so the held list shows each one with
   the amount owed and since when.
2. A **different** staff member approves the batch with a fresh sign-in code. The approved total is
   stored. A batch nobody decides in [72 h] expires. The requester can withdraw it.
3. Finance downloads the **export file** of the approved lines: one file per batch, the same on
   every download. Points checks the file it writes against the stored approved total and refuses
   it, paging P1, when they differ.
4. Finance transfers each line by hand, then **records the transfer** with the bank reference. That
   writes one negative `payout` row per creator. A failed transfer is recorded as failed; its amount
   stays owed and goes into a later batch. A transfer that already left the bank is always
   recordable: an approver confirms it with a fresh sign-in code and a reason, even after a failed
   mark or a hold.
5. Creators on a ban or fraud **hold** are left out and shown on a held list. A hold placed after
   the build takes the creator's line out of the file, so no new transfer starts. A cheating ban
   starts a [90-day] review. A timed ban ends with the unban. Fraud found later is a negative
   `fraud_deduction` through the creator cash request of intent 0045. A negative owed sum is taken
   from future earnings.
6. `payout.all` off stops building, approving and exporting batches.
7. Creators get paid by the 25th. Finance has a two-person record of every LAK that left.

## Affected users and systems
- Creators: paid by bank transfer by the [25th].
- Finance: builds, exports, transfers and records. A second finance approver approves.
- Product owner and Legal: tax and ban rules.
- This service: a new payout module, migration, staff routes, monitor rule and view, kill switch
  use, `user.banned` fields, admin contract.
- Points dashboard (`web/`): five screens (build, approve, export, record, held list).
- **tripbuddy-backend**: two optional fields on `user.banned` (cheating or timed, and the end
  time) and the planned `user.deleted` event.
- **Identity**: a signed lookup of a creator's verified payout bank account for the export, and the
  `creator_payout` KYC level behind `payout_ready` (intent 0041).
- Vendors and app users: nothing.

## Constraints
- Money rules (AGENTS.md, skill `ledger-money-rules`): `creator_earnings` stays append-only; every
  row has a unique `idempotency_key`, and a duplicate means already applied; one transaction per
  write; integer LAK only; Lao dates for "the 20th" and "the 25th".
- New tables and new CHECKs come in a new migration. Migration 00014 is never edited. Grants are a
  `db/roles.sql` change, never a migration.
- Two people for every batch, regardless of size (Spec:308, Spec:451).
- Lock order shared by intents 0041-0046 (0041 req. 6): the `creators` row first, except 0042's
  month advisory lock and an event transaction's `inbound_events` row (and `user_status` for the
  ban port), which come before it; the builder locks several in `user_id` order. One
  0b launch day for all: 0041's `CREATOR_LAUNCH_DAY`.
- Build order: 0041 → 0042 → 0045 → 0043 → 0044 → 0046; each takes the next free migration number
  and renumbers on rebase.
- Legal: creator cash e-money status, KYC and tax (RM:467, Dec:59). The 0b launch go / no-go item
  needs one test transfer to reach a real BCEL One account (RM:416).
- Money change: tech-lead review.

## Out of scope
- Paying through a bank API or the parked `payment` module (Spec:247). Transfers stay manual.
- Who may earn and the `creators` row: intent 0041.
- Daily pay from views, month close and budget holds: intent 0042.
- Founding Creator top-up: intent 0044.
- Disputes and the creator cash request (`adjustment`, `fraud_deduction`): intent 0045.
- Migrated creator cash returned to points: intent 0046. This intent only obeys its rule when it
  builds a batch.
- Storing bank account numbers or KYC data in points.
- Computing withholding tax before Legal and Finance decide (#10).
- Recycled phone numbers (Spec:197). The cash stays on the old `user_id`, so it is held for the old
  owner without any new code.
- Vendor payouts and a "not paid by the 25th" alert.
- The creator's own statement screen in the app.

## Open questions
1. Finance + tech lead: permissions. Proposed: `bp.payout` for every payout route; approve and reject
   also need `bp.approve`. Accepted on purpose: intents 0044 and 0045 create owed cash with
   `bp.approve` alone, and the payout batch is the second gate before any LAK leaves. Finance may
   change this.
2. Product owner + Finance: confirm #16 "payout batches always need a second approver" (Dec:65).
   Proposed: yes.
3. Finance: export columns and file format. Proposed: the plain CSV in spec.md. BCEL One's bulk
   upload format becomes a second format once finance has BCEL's template.
4. Legal + Finance (#10): withholding tax, and whether the `payout` row holds gross or net.
   Proposed: the row holds gross, the line keeps `withholding_lak` (0 until decided), and the file
   pays net.
5. Product owner: what starts the [6-month] carry-over clock. Proposed: the Lao month of the oldest
   row since the creator's last payout. Pay anyway once that month is M − 5 or older.
6. Product owner: deletion. Proposed: a final deletion pays ≥ [20,000 LAK] even below the 100,000
   minimum. Below 20,000 it stays owed on the ledger and is never paid. Finance decides any
   write-off.
7. Backend lead: how points tells a cheating ban from a timed ban. Proposed: optional
   `ban_kind` (`cheating`, `timed`, `other`) and `ends_at` on `user.banned` v1. A ban without them
   is held like a cheating ban.
8. Product owner + Legal: what "confirmed" means for a cheating ban, and what happens at day 90 if
   nobody confirms. Proposed: confirmed means a second person approved a `fraud_deduction` for the
   held cash (intent 0045). At day 90 nothing moves by itself; the held list shows "review due" and
   a person releases or cancels.
9. Identity lead: a signed lookup of the verified payout account (bank, holder name, account
   number). Proposed: points reads it at build and at export and stores only bank name and last 4
   digits.
10. Tech lead: when the mismatch alert fires. Proposed: both a refusal at export time and the P1 rule
    `payout_total_mismatch` on the 5-minute loop. The rule also checks recorded payouts against the
    approved total.
11. Finance: can an approved batch be edited? Proposed: no. Withdraw or reject it and build a new
    one. A failed line goes to a later batch.
12. Finance: the calendar. Proposed: the monthly batch from the [21st] of the next month; extra
    batches any day after the month is closed (the spec says only "a monthly export", Spec:247).

Acceptance: the product owner merges this PR (intent and spec together, written ahead of the code
by the owner's request of 2026-12-09). Money change: tech-lead review.
