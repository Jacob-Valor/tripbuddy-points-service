# Spec: Creator statement disputes and creator cash corrections (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6), write-intent. Line numbers
as in intent.md (`tripbuddy-point` `origin/main` 30587ae). Every value not in the spec is marked
**[proposal]** with its reason.

## Terms
- **Statement month M**: a calendar month of creator earnings. Its final amount is fixed on the 15th
  of M+1 (Spec :246), disputes run until the [20th] of M+1 (Spec :246, A :428), payment is by the
  [25th] of M+1 (Spec :247).
- **Lao time**: Asia/Vientiane (UTC+7). Every date below is a Lao date; times are stored UTC.
- **Working day**: Monday to Friday, 08:00-18:00 Lao time (SLA :153). No holiday calendar
  **[proposal]**: none exists; finance may add one (open question 7).

## Requirements

### Disputes
1. New table `creator_disputes` (data shape in Design). One row per dispute. Its `status` is one of
   `open`, `no_change`, `corrected`. Only `open` changes; `no_change` and `corrected` are final.
2. `POST /api/v1/admin/creator-disputes` (`bp.adjust`) records a dispute. Body: `user_id` (the
   creator, same bounds as an adjustment's `user_id`), `period_month` (`YYYY-MM`), `channel`
   (`whatsapp`, `messenger`, `in_app`, `email`, `other` **[proposal]**: Spec :316 names WhatsApp and
   Messenger "to confirm"), `received_at` (UTC ISO-8601 with offset: when the creator's message
   arrived), `summary` (the creator's claim, 5 to [1,000] characters after trimming
   **[proposal]**: same minimum as a reason, a cap so a chat log is not pasted in), `claimed_lak`
   (optional integer ≥ 0: the amount the creator says is right). Answer 201 with the dispute.
   - 422 `VALIDATION_ERROR`: a field out of bounds; `period_month` is not before the current Lao
     month; `received_at` is in the future or before the first day of M+1 (a month cannot be
     disputed before it ends).
   - 409 `DISPUTE_OPEN`: an `open` dispute exists for the same `user_id` and `period_month`
     **[proposal]**: one open dispute per creator per month keeps a double click or a second
     message from making a second case.
   - Any `user_id` is accepted, with or without `creator_earnings` rows: "you paid me nothing" is a
     valid dispute.
3. Each dispute shows, computed and never stored:
   - `late`: true when the Lao date of `received_at` is after the 20th of M+1 (Spec :246).
   - `first_answer_due`: 18:00 on the first working day after the Lao date of `received_at` (SLA
     :167, [1 working day]).
   - `resolve_due`: 00:00 on the 25th of M+1, before the payment day (SLA :167); for a `late`
     dispute, 00:00 on the 25th of the month after the Lao month of `received_at` **[proposal]**:
     the next payment it can still reach.
   - `first_answer_at`: `answered_at`, or `resolved_at` when no answer was marked (closing a
     dispute answers it).
   - `overdue`: `first_answer_due` passed with no `first_answer_at`, or `resolve_due` passed while
     `open`.
   - `pay_by` (only when `corrected`): for an on-time dispute, the later of the end of the 25th of
     M+1 and 18:00 on the second working day after the correction's approval (SLA :266, late
     payment within [2 working days]); for a `late` one, the end of the 25th of the month after
     the approval's Lao month (next regular batch, open question 5).
4. `POST /api/v1/admin/creator-disputes/{id}/answered` (`bp.adjust`) records the first answer:
   `answered_by` = caller, `answered_at` = now. Calling it again returns the dispute unchanged. 409
   `DISPUTE_CLOSED` when the dispute is not `open`.
5. `POST /api/v1/admin/creator-disputes/{id}/no-change` (`bp.adjust`, body `reason`, 5+
   characters) closes it as `no_change`. 409 `DISPUTE_CLOSED` when not `open`; 409
   `CORRECTION_PENDING` while its linked request is `pending`.
6. `GET /api/v1/admin/creator-disputes` (`bp.read`): filters `status`, `period_month`, `user_id`,
   `overdue=true`; newest `received_at` first; `limit` as the adjustments list (50, max 200).
   `GET /api/v1/admin/creator-disputes/{id}` (`bp.read`) adds the creator's statement for M (req.
   14) and the linked request.
7. Audit (same transaction, `subject_type` `creator_dispute`): `creator_dispute.opened`,
   `creator_dispute.answered`, `creator_dispute.no_change`, `creator_dispute.corrected`, with
   before and after.

### Creator cash requests (the correction flow; intent 0043 uses it for `fraud_deduction`)
8. `adjustment_requests` gains a `target`: `wallet` (every row today, points) or `creator_cash`
   (LAK). A `creator_cash` request has a `creator_kind`, `adjustment` or `fraud_deduction`, and its
   `amount` is integer LAK. Spec §6 :308: each manual change to `creator_earnings` is an
   `adjustment_requests` row.
9. `POST /api/v1/admin/adjustments` (`bp.adjust`, unchanged for wallet requests) accepts `target:
   "creator_cash"`, `creator_kind`, and optional `dispute_id`. Rules for `creator_cash`:
   - `needs_approval` is always true, whatever the amount (Spec :308, A :451). Nothing applies at
     once.
   - `amount` ≠ 0 and within ±[2,000,000] LAK **[proposal]**: the cap per creator per month (Spec A
     :426); one correction never exceeds a month's legal maximum. `fraud_deduction` needs `amount` <
     0 (00014:232).
   - It is left out of the [1,000]-point threshold sums (points and LAK never mix; Spec B.3 :510).
   - With `dispute_id`: the dispute must be `open`, have the same `user_id`, have no linked
     `pending` request (409 `DISPUTE_CLOSED`, 422 `VALIDATION_ERROR`, 409 `CORRECTION_PENDING`),
     and `creator_kind` must be `adjustment`. The request and the link
     (`creator_disputes.adjustment_request_id`) are written in one transaction.
   - The `reason` is shown to the creator (Spec :308: "the user's History shows the reason only").
     The dashboard says so next to the field.
10. Approve (`POST /api/v1/admin/adjustments/{id}/approve`, `bp.approve`, step-up) keeps every
    existing rule: 403 `SAME_APPROVER`, 403 `SELF_ADJUSTMENT` (intent 0029), 409
    `ALREADY_DECIDED`, 409 `ADJUSTMENT_EXPIRED` after [72 h] (intent 0022). For `creator_cash`, one
    transaction:
    1. locks the request and, if one links to it, the dispute;
    2. inserts the `creator_earnings` row: `kind` = `creator_kind`, `amount_lak` = `amount`,
       `idempotency_key` `<creator_kind>:<request id>`, `approval_id` = request id, `reason` = the
       request's reason, `created_by` = the approver;
    3. stores the request `approved` with `creator_entry_id`;
    4. stores the linked dispute `corrected` (`resolved_by` = approver, `resolved_at` = now,
       `resolution_reason` = the request's reason);
    5. writes the audit rows (`adjustment.approved`, `creator_dispute.corrected`).
    A unique violation on `idempotency_key` means already applied: return the stored request.
11. Reject, withdraw and expiry are unchanged. They write nothing to the dispute. A dispute whose
    linked request is no longer `pending` and not `approved` is `open` again for a new decision; the
    dispute shows the linked request's status, so the two never disagree. Expiry is lazy today
    (`internal/adjust/adjust.go:222-249`), so every dispute read and the `CORRECTION_PENDING` check
    expire stale requests first, as the adjustments list does.
12. `GET /api/v1/admin/adjustments` gains a `target` filter and returns `target`, `creator_kind`,
    `creator_entry_id`. `GET /api/v1/admin/me` `settings` gains `creator_max_amount_lak`.

### Payment (intent 0043)
13. A dispute never holds a payment (intent outcome 5, open question 3). The payout batch (intent
    0043) pays what the creator's `creator_earnings` rows add up to when it is built, so a
    correction approved before then is in it. Intent 0043 allows more batches for the same month and
    waives the [100,000 LAK] minimum for a creator already paid in a batch for that month. Its build
    screen shows the count of `open` disputes for M, read-only, as a warning.

### Dashboard
14. **Creator disputes** page (`bp.read` to see; buttons by permission):
    - List: creator, month, channel, received, `late`, first answer due, resolve due, status,
      overdue marked, sorted by the nearer due time. Filters as req. 6.
    - **Record dispute** form (req. 2), month preset to the last closed month.
    - Detail: the claim; the creator's statement for M (estimate = `post_day` rows with `earn_day`
      in M, the `month_close` row for M, final = both, the Founding Creator top-up for M if any
      (intent 0044), corrections linked to M's disputes, and the creator's current amount owed =
      all rows); the linked request with its status; the audit trail. Buttons: **Mark answered**,
      **No change** (reason dialog), **Propose correction** (amount in LAK, signed, and a reason the
      creator reads; files req. 9 with `dispute_id`).
    - Amounts in LAK with the LAK formatter, never as points (Spec :244).
15. **Adjustments** page: creator cash requests appear with a "Creator cash (LAK)" label and a link
    to their dispute; approve and reject work as today.

## Design
- **Migration** (number given at build time; intents 0041-0044 and 0046 also add migrations):
  - `creator_disputes`:
    - `id uuid PRIMARY KEY DEFAULT gen_random_uuid()`,
      `user_id text NOT NULL CHECK (user_id <> '')`,
      `period_month date NOT NULL CHECK (extract(day FROM period_month) = 1)`.
    - `channel text NOT NULL CHECK (channel IN ('whatsapp', 'messenger', 'in_app', 'email',
      'other'))`, `received_at timestamptz NOT NULL`, `summary text NOT NULL CHECK
      (char_length(btrim(summary)) BETWEEN 5 AND 1000)`, `claimed_lak bigint NULL CHECK
      (claimed_lak >= 0)`.
    - `opened_by text NOT NULL`, `opened_at timestamptz NOT NULL`, `CHECK (received_at <=
      opened_at)`.
    - `answered_by text NULL`, `answered_at timestamptz NULL`, `CHECK ((answered_by IS NULL) =
      (answered_at IS NULL))`.
    - `status text NOT NULL CHECK (status IN ('open', 'no_change', 'corrected'))`,
      `adjustment_request_id uuid NULL REFERENCES adjustment_requests (id)`, `resolved_by text
      NULL`, `resolved_at timestamptz NULL`, `resolution_reason text NULL`.
    - `CHECK ((status = 'open') = (resolved_at IS NULL AND resolved_by IS NULL AND
      resolution_reason IS NULL))`,
      `CHECK (status <> 'corrected' OR adjustment_request_id IS NOT NULL)`,
      `CHECK (resolution_reason IS NULL OR char_length(btrim(resolution_reason)) >= 5)`.
    - `UNIQUE (user_id, period_month) WHERE status = 'open'` (partial unique index, req. 2);
      index `(status, received_at DESC)`; unique index on `adjustment_request_id` where not null
      (one request corrects one dispute).
    - Trigger: refuses DELETE, TRUNCATE, and any UPDATE of a row whose old `status` is not `open`
      (closed is final). Column grants (below) stop changes to the identity columns.
  - `adjustment_requests` (00007, 00017 stay as they are):
    - `ADD target text NOT NULL DEFAULT 'wallet' CHECK (target IN ('wallet', 'creator_cash'))`,
      `ADD creator_kind text NULL CHECK (creator_kind IN ('adjustment', 'fraud_deduction'))`,
      `ADD creator_entry_id bigint NULL REFERENCES creator_earnings (id)`.
    - `CHECK ((target = 'creator_cash') = (creator_kind IS NOT NULL))`,
      `CHECK (target = 'wallet' OR needs_approval)`,
      `CHECK (creator_kind IS DISTINCT FROM 'fraud_deduction' OR amount < 0)`.
    - `adjustment_entry` redefined: `(status = 'approved') = (entry_id IS NOT NULL OR
      creator_entry_id IS NOT NULL)`, `entry_id IS NULL OR target = 'wallet'`,
      `creator_entry_id IS NULL OR target = 'creator_cash'`.
- **Grants** (`db/roles.sql`): `points_admin` SELECT, INSERT on `creator_disputes`, UPDATE
  (`answered_by`, `answered_at`, `status`, `adjustment_request_id`, `resolved_by`, `resolved_at`,
  `resolution_reason`); it already has SELECT, INSERT on `creator_earnings` (`db/roles.sql:146`)
  and its grants on `adjustment_requests`. No grant to `points_app`.
- **Queries**: `db/queries/adjust.sql` threshold sums (`Totals`) count only `target = 'wallet'`;
  new queries for disputes in the creator module's query file (intent 0042), `make sqlc`.
- **Code** (module first, AGENTS.md):
  - The creator cash module from intent 0042 owns disputes: pure rules (deadlines from
    `received_at` and M, the working-day clock, `late`, `pay_by`, state checks), `handler/` for the
    routes, `pgrepo/` for the table and the row insert.
  - `internal/adjust`: a request has a target. Approve picks the apply step by target: the ledger
    for `wallet` (today), the creator cash module for `creator_cash`. `adjust/pgrepo` owns the
    transaction, as it does for the ledger today.
  - `internal/arch_test.go`: add the edge adjust → creator module.
  - `internal/server/staff/router.go`: mount the dispute routes behind `Need` (no step-up on
    dispute routes; step-up stays on approve and reject).
- **Contract**: `contracts/http/admin.openapi.json` adds the dispute paths, the `CreatorDispute`
  schema, the new error codes and the request fields; `make openapi`.
- **Events**: none. The backend sends nothing new.
- **Kill switches**: none new **[proposal]**: a dispute and a correction pay nothing by themselves;
  money leaves only through a payout batch, which `payout.all` stops (intent 0043).
- **Monitor**: no new rule **[proposal]** (T38: no alert ships without a playbook). Overdue disputes
  show on the dashboard.

## Money and security check
- **Append-only.** `creator_earnings` keeps its triggers (00014:285-291). A correction is a new
  `adjustment` row; a closed month's rows never change. A closed dispute cannot change (trigger).
- **Never below 0.** Applies to point wallets, not creator cash. A negative correction can leave the
  creator owing; the batch pays only a positive amount owed, and the rest is taken from future
  earnings as for fraud (Spec :250). See Areas of concern.
- **Unique key.** `adjustment:<request id>` and `fraud_deduction:<request id>` (00014 CHECK `LIKE
  kind || ':%'` holds). A retried approve returns the stored request. The partial unique index stops
  a second open dispute for the same creator and month.
- **One transaction.** Request decision, `creator_earnings` row, dispute status and audit rows
  commit together (req. 10).
- **Integers.** `amount` (int4 holds ±2,000,000), `amount_lak` and `claimed_lak` are integers.
- **Lao day.** Every deadline is computed on the Lao date (Terms); stored times are UTC.
- **Second person.** `needs_approval` is true for every creator cash request (CHECK), and the
  existing `adjustment_second_person` CHECK refuses a decision by the requester. The approver is
  never the creator (`SELF_ADJUSTMENT`). Approving needs step-up (Spec §6 :310).
- **Who can do what.** `bp.adjust`: record, answer, close with no change, propose a correction.
  `bp.approve`: approve or reject. `bp.read`: see. Per-user staff rate limits apply (intent 0021).
  Every action is in `audit_log` with the actor.
- **Personal data.** `summary` holds the claim only, never bank or ID numbers (dashboard hint). The
  creator's bank account is intent 0043's.

## Areas of concern
- **`points_app` can insert any `creator_earnings` kind** (`db/roles.sql:139`), so an `adjustment`
  row could appear without an approved request. The CHECK only needs a non-empty `approval_id`.
  Proposal: a nightly check in `cmd/reconcile` that every `adjustment` and `fraud_deduction` row
  has an approved `creator_cash` request whose `creator_entry_id` is that row (exit 1 = money bug),
  or a trigger limiting `points_app` to `post_day` and `month_close`. Owner: tech lead (with intent
  0042, which writes `post_day`).
- **A correction is dated when approved**, not in the disputed month: `period_month` is allowed only
  on `month_close` rows (00014:246-248). The link to M is the dispute. Monthly totals by
  `created_at` (D.9c) count it in the month of approval. Owner: finance.
- **Negative corrections** can make the amount owed negative. Spec :250 covers fraud only. Owner:
  finance.
- **Founding Creator top-up** (intent 0044, kind `guarantee_topup`) is never recomputed. When a
  correction raises M's view cash by d for a creator with a top-up t for M, staff enter d − min(d,
  t) by hand: the raise less the part of the top-up it makes unnecessary. The detail shows both
  rows. Owner: finance.
- **Staff-entered `received_at`** is trusted: it sets `late` and the deadlines. The audit row keeps
  both `received_at` and `opened_at`. Owner: product owner.
- **SLA numbers are not yet promises** (SLA §2: measured 30 days, met 2 months, remedy agreed, in
  the contract). This spec makes them measurable; the late-payment remedy is a proposal (SLA :266).
  Owner: finance and product owner.

## Open questions carried from intent.md
1. Intake channel. Default: chat link in the app, staff record. Product owner.
2. Record disputes in points. Default: yes, `creator_disputes`. Product owner, tech lead.
3. Hold the payment. Default: no. Product owner, finance.
4. Permissions. Default: reuse `bp.adjust`, `bp.approve`, `bp.read`. Product owner.
5. Dispute after the 20th. Default: recorded as late, next regular batch. Product owner.
6. Correction after the 25th batch. Default: extra batch within [2 working days]. Finance.
7. Working day and holidays. Default: Monday to Friday, 08:00-18:00, no holidays. Finance, product
   owner.
8. Size and sign of a correction. Default: either sign, ±[2,000,000] LAK. Finance.
9. Extend `adjustment_requests` or a new table. Default: extend. Tech lead.
