# Spec: Creator statement disputes and creator cash requests (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6), write-intent. Line numbers
as in intent.md (`tripbuddy-point` `ae8e7fc`). Every value not in the spec is marked
**[proposal]** with its reason.

## Build order
0041 → 0042 → **0045** → 0043 → 0044 → 0046. Each takes the next free migration number at build
time (00028 is the highest on `develop`) and renumbers on rebase; `make check` after every rebase.
This intent needs 0041's `creators` table (its migration) and grants (its `db/roles.sql` change),
and 0042's `creator_budget_holds` (a foreign key below).

## Terms
- **Statement month M**: a calendar month of creator earnings. Its final amount is fixed on the 15th
  of M+1 (Spec :246), disputes run until the [20th] of M+1 (Spec :246, A :428), payment is by the
  [25th] of M+1 (Spec :247).
- **Lao time**: Asia/Vientiane (UTC+7). Every date below is a Lao date; times are stored UTC.
- **Working day**: Monday to Friday, 08:00-18:00 Lao time (SLA :153). No holiday calendar
  **[proposal]**: none exists; finance may add one (open question 7).
- **Creator cash request**: an `adjustment_requests` row with `target = 'creator_cash'` (req. 8).
  Its approval is the only way this intent changes what a creator is owed.

## Requirements

### Disputes
1. New table `creator_disputes` (data shape in Design). One row per dispute. Its `status` is one of
   `open`, `no_change`, `corrected`. Only `open` changes; `no_change` and `corrected` are final.
2. `POST /api/v1/admin/creator-disputes` records a dispute (`bp.adjust` **[proposal]**: open
   question 4). Body: `user_id` (the creator, same bounds as an adjustment's `user_id`,
   `internal/adjust/adjust.go:141`), `period_month` (`YYYY-MM`), `channel` (`whatsapp`,
   `messenger`, `in_app`, `email`, `other` **[proposal]**: Spec :316 names WhatsApp and Messenger
   "to confirm"), `received_at` (UTC ISO-8601 with offset: when the creator's message arrived),
   `summary` (the creator's claim, 5 to [1,000] characters after trimming **[proposal]**: same
   minimum as a reason, a cap so a chat log is not pasted in), `claimed_lak` (optional integer ≥
   0: the amount the creator says is right). Answer 201 with the dispute.
   - 422 `VALIDATION_ERROR`: a field out of bounds; `period_month` is not before the current Lao
     month; `received_at` is in the future or before the first day of M+1 (a month cannot be
     disputed before it ends).
   - 409 `DISPUTE_OPEN`: an `open` dispute exists for the same `user_id` and `period_month`
     **[proposal]**: one open dispute per creator per month keeps a double click or a second
     message from making a second case.
   - Any `user_id` is accepted, with or without `creator_earnings` rows: "you paid me nothing" is a
     valid dispute.
3. Each dispute shows these values, computed at read time and never stored (`pay_by` is the one
   exception: stored at approval):
   - `late`: true when the Lao date of `received_at` is after the 20th of M+1 (Spec :246).
   - `first_answer_due`: 18:00 on the first working day after the Lao date of `received_at`
     **[proposal]**: our reading of "[1 working day]" (SLA :167).
   - `resolve_due`: 00:00 on the 25th of M+1, before the payment day (SLA :167). For a `late`
     dispute, 00:00 on the 25th of the month after the Lao month of `received_at` **[proposal]**:
     the next payment it can still reach.
   - `first_answer_at`: `answered_at`, or `resolved_at` when no answer was marked (closing a
     dispute answers it).
   - `overdue`: `first_answer_due` passed with no `first_answer_at`, or `resolve_due` passed while
     `open`.
   - `pay_by` (only when `corrected`) **[proposal]**: the spec gives only "by the [25th]" (Spec
     :247) and the late-payment remedy (SLA :266). Req. 10 computes it once, when the correction
     is approved at instant A, from 0043's batches and lines as they stand at A, and stores it on
     the dispute; it never changes afterwards. "Live monthly batch for M" means a `monthly` batch
     for M that is not rejected, withdrawn or expired (0043 req. 3). 0043 expires batches lazily
     (0043 req. 9), so a batch still stored `pending` [72 h] or more after its `requested_at`
     (0043's `PAYOUT_BATCH_EXPIRY`) counts as expired here, whatever its stored status. Two cases:
     1. **Extra batch.** An on-time dispute, M already has a live monthly batch at A, and the
        creator has a `paid` line in a batch for M or their last line for M is `failed`: the
        later of the end of the 25th of M+1 and 18:00 on the second working day after A's Lao
        date (SLA :266 "within [2 working days]"). 0043 req. 3 (`extra`) admits exactly these
        creators to an extra batch for M, and the [100,000 LAK] minimum does not apply to them.
     2. **Next monthly batch.** Every other case: M has no live monthly batch yet at A (the
        correction is in that batch when it is built), the creator has no `paid` or `failed` line
        for M (below the minimum, held, or no line at all, such as "you paid me nothing"), or the
        dispute is `late`. Let K be the earliest month from M on with no live monthly batch at A:
        the later of the end of the 25th of K+1 and 18:00 on the second working day after A's Lao
        date (a monthly batch built after its 25th is already late for everyone).
     - Until 0043 is built (Build order) no batch exists, so case 2 applies with K = M. The read
       of 0043's batches and lines in the approval transaction comes with 0043's build.
     - `pay_by` is a target. 0043's rules still decide whether the creator gets a line (minimum,
       holds, `payout_ready`). The identity check gates payout, not earning (Business #22, decided
       by the owner 2026-12-09, `BuddyPoint_RewardMechanism_draft_16.md:458`; Spec :247): a
       correction is owed from its approval whatever the identity check says, and 0043 holds the
       cash until `payout_ready`.
4. `POST /api/v1/admin/creator-disputes/{id}/answered` (`bp.adjust` **[proposal]**) records the
   first answer: `answered_by` = caller, `answered_at` = now. Calling it again returns the dispute
   unchanged. 409 `DISPUTE_CLOSED` when the dispute is not `open`.
5. `POST /api/v1/admin/creator-disputes/{id}/no-change` (`bp.adjust` **[proposal]**, body
   `reason`, 5+ characters) closes it as `no_change`. 409 `DISPUTE_CLOSED` when not `open`; 409
   `CORRECTION_PENDING` while its linked request is `pending`.
6. `GET /api/v1/admin/creator-disputes` (`bp.read` **[proposal]**): filters `status`,
   `period_month`, `user_id`, `overdue=true`; newest `received_at` first; `limit` as the
   adjustments list (50, max 200, `adjust.go:57-58`). `GET /api/v1/admin/creator-disputes/{id}`
   (`bp.read`) adds the creator's statement for M (req. 15) and the linked request.
7. Audit (same transaction, `subject_type` `creator_dispute`): `creator_dispute.opened`,
   `creator_dispute.answered`, `creator_dispute.no_change`, `creator_dispute.corrected`, with
   before and after.

### Creator cash requests (disputes, fraud found later, budget holds)
8. `adjustment_requests` gains a `target`: `wallet` (every row today, points) or `creator_cash`
   (LAK). Spec §6 :308: each manual change to `creator_earnings` is an `adjustment_requests` row.
   A `creator_cash` request has one `creator_kind`:

   | `creator_kind` | Used by | `amount` | Approval writes | `creator_earnings` key |
   |---|---|---|---|---|
   | `adjustment` | disputes (this intent), other corrections | ≠ 0 | one `adjustment` row | `adjustment:<request id>` |
   | `fraud_deduction` | fraud found later (0043) | < 0 (00014:232) | one `fraud_deduction` row | `fraud_deduction:<request id>` |
   | `hold_release` | budget hold (0042) | the hold's `amount_lak` H | one `hold_release` row (kind from 0042's migration), netted by 0044 (req. 10) | `hold_release:<hold_id>` |
   | `cancel_hold` | budget hold (0042) | the hold's `amount_lak` (shown, never paid) | **no money row** | none |

   `hold_id` (FK to 0042's `creator_budget_holds.id`) is set exactly for `hold_release` and
   `cancel_hold`. 0042 keeps no decision table: an approved request with that `hold_id` is the
   hold's decision, and a hold is open while none exists.
9. `POST /api/v1/admin/adjustments` (`bp.adjust`, unchanged for wallet requests) accepts `target:
   "creator_cash"`, `creator_kind`, and either `dispute_id` (only with `adjustment`) or `hold_id`
   (required with `hold_release` and `cancel_hold`). Rules for `creator_cash`:
   - `needs_approval` is always true, whatever the amount (Spec :308, A :451). Nothing applies at
     once.
   - `Request` branches on target. The ±1,000,000-point cap (`adjust.go:145-146`) applies to
     `wallet` only. A `creator_cash` `amount` is ≠ 0 and within ±[2,000,000] LAK **[proposal]**:
     the cap per creator per month (Spec A :426); one correction never exceeds a month's legal
     maximum.
   - It is left out of the [1,000]-point threshold sums: the query `AdjustTotals`
     (`db/queries/adjust.sql:38-44`) counts only `target = 'wallet'` (points and LAK never mix;
     Spec B.3 :510).
   - With `dispute_id`: the dispute must be `open`, have the same `user_id`, and have no linked
     `pending` request (409 `DISPUTE_CLOSED`, 422 `VALIDATION_ERROR`, 409 `CORRECTION_PENDING`).
     The request and the link (`creator_disputes.adjustment_request_id`) are written in one
     transaction.
   - With `hold_id`: the hold must exist for the same `user_id` (422 `VALIDATION_ERROR`), have no
     `approved` request (409 `HOLD_DECIDED`) and no `pending` one (409 `HOLD_PENDING`). The server
     sets `amount` to the hold's `amount_lak` H; a body `amount` that differs is 422. The whole hold
     is decided, never part of it (0042). The request keeps H even when the release is netted
     (req. 10 step 4).
   - The `reason` of `adjustment`, `fraud_deduction` and `hold_release` is shown to the creator
     (Spec :308: "the user's History shows the reason only"). The dashboard says so next to the
     field.
10. Approve (`POST /api/v1/admin/adjustments/{id}/approve`, `bp.approve`, step-up) keeps every
    existing rule: 403 `SAME_APPROVER`, 403 `SELF_ADJUSTMENT` (intent 0029; it compares the
    approver with `user_id`, the creator), 409 `ALREADY_DECIDED`, 409 `ADJUSTMENT_EXPIRED` after
    [72 h] (intent 0022). `approve` branches on target: `wallet` posts the ledger entry as today
    (`adjust.go:330-347`); `creator_cash` runs one transaction in this lock order (0041 req. 6:
    the `creators` row first):
    1. read the request's `user_id`; `EnsureCreator` and `LockCreator` (`FOR UPDATE`) on the
       `creators` row through `creator/pgrepo` (0041). `EnsureCreator` inserts only `(user_id,
       updated_at)`. Only 0041's event handler, 0045's approval and 0046's return insert a
       missing row; 0043's builder skips a creator with none;
    2. lock the request (`FOR UPDATE`) and run the existing checks (expired, decided, same
       person);
    3. lock the linked dispute, if any;
    4. unless `cancel_hold`: call the `creatorcash` service inside this transaction through
       `creatorcash/pgrepo.WithTx` (the pattern of `ledger/pgrepo.WithTx` +
       `ledger.Service.ApplyAdjustment`). `creatorcash/pgrepo` inserts the `creator_earnings` row
       with its own query: `kind` = `creator_kind`, `amount_lak` = `amount`, key as in req. 8,
       `approval_id` = request id, `reason` = the request's reason, `created_by` = the approver.
       For `hold_release` the `creatorcash` writer applies 0044's netting (0044 req. 13, 0042
       req. 18, **[proposal]** of 0044): when month M of the hold has an approved Founding
       Creator guarantee line with top-up T, it writes H − min(H, T), and writes **no row** when
       that is 0. While M's guarantee line is pending it refuses: 409 `GUARANTEE_PENDING`, nothing
       written, the request stays `pending`. The hold-release approval checks the guarantee line
       under the `creators` lock taken in step 1, and `cmd/guarantee` (0044) takes the same lock
       before it reads the releases, so either the release sees the line or the job sees the
       release;
    5. store the request `approved`, with `creator_entry_id` (NULL for `cancel_hold` and for a
       `hold_release` netted to 0);
    6. store the linked dispute `corrected` (`resolved_by` = approver, `resolved_at` = now,
       `decision_reason` = the request's reason, `pay_by` computed by req. 3 from 0043's batches
       and lines read in this transaction);
    7. write the audit rows (`adjustment.approved`, `creator_dispute.corrected`).

    A retried approve finds the request `approved` and returns it (`adjust.go:287-289`). A unique
    violation on the `creator_earnings` key while the request is still `pending` means a row
    someone else wrote: answer 500, log it as a money bug, write nothing.
11. Reject, withdraw and expiry are unchanged and take no `creators` lock (they change nothing
    owed). They write nothing to the dispute or the hold. A dispute or hold whose request is no
    longer `pending` and not `approved` is open again for a new decision; the dispute shows the
    linked request's status, so the two never disagree. Expiry is lazy today
    (`internal/adjust/adjust.go:222-249`), so every dispute read and the `CORRECTION_PENDING`,
    `HOLD_PENDING` checks expire stale requests first, as the adjustments list does.
12. `GET /api/v1/admin/adjustments` gains a `target` filter and returns `target`, `creator_kind`,
    `hold_id`, `creator_entry_id`. `GET /api/v1/admin/me` `settings` gains
    `creator_max_amount_lak`.
13. **Who creates owed cash** **[proposal]**: approving a creator cash request needs `bp.approve`
    and step-up, not 0043's `bp.payout`. The payout batch approval (0043: `bp.payout` +
    `bp.approve` + step-up) is the second gate before money leaves. Finance decides (open
    question 10).

### Payment (intent 0043)
14. **No dispute holds a payment** **[proposal]**: open question 3's default; the spec does not say.
    The payout batch (0043) pays what the creator's `creator_earnings` rows add up to when it is
    built, so a correction approved before then is in it. A correction approved after the monthly
    batch for M is paid in an extra batch for M when 0043 req. 3 (`extra`) admits the creator (a
    `paid` line in a batch for M, or a last line for M that is `failed`), on any day after M is
    closed; otherwise in the next monthly batch not yet built. Req. 3 fixes the `pay_by` for both
    at approval. 0043's build screen shows the count of `open` disputes for M, read-only, as a
    warning.

### Dashboard
15. **Creator disputes** page (`bp.read` to see; buttons by permission):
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
16. **Adjustments** page: creator cash requests appear with a "Creator cash (LAK)" label, their
    `creator_kind`, and a link to their dispute or hold; approve and reject work as today.
17. **Budget holds** (0042's "Creator cash" screen, its holds list): **Release** and **Cancel**
    (`bp.adjust`, reason dialog) file req. 9 with `hold_id`; the row shows the pending request and
    its status. 0042 says these buttons belong to 0045.

## Design
- **Migration** (next free number at build time, after 0041's and 0042's; see Build order):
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
      NULL`, `resolved_at timestamptz NULL`, `decision_reason text NULL`, `pay_by timestamptz
      NULL`.
    - `CHECK ((status = 'open') = (resolved_at IS NULL AND resolved_by IS NULL AND
      decision_reason IS NULL))`,
      `CHECK (status <> 'corrected' OR adjustment_request_id IS NOT NULL)`,
      `CHECK ((status = 'corrected') = (pay_by IS NOT NULL))`,
      `CHECK (decision_reason IS NULL OR char_length(btrim(decision_reason)) >= 5)`.
    - Partial unique index on `(user_id, period_month) WHERE status = 'open'` (req. 2); index
      `(status, received_at DESC)`; unique index on `adjustment_request_id` where not null (one
      request corrects one dispute).
    - Trigger: refuses DELETE, TRUNCATE, and any UPDATE of a row whose old `status` is not `open`
      (closed is final). Column grants (below) stop changes to the identity columns.
  - `adjustment_requests` (00007 and 00017 stay as they are):
    - `ADD target text NOT NULL DEFAULT 'wallet' CHECK (target IN ('wallet', 'creator_cash'))`,
      `ADD creator_kind text NULL CHECK (creator_kind IN ('adjustment', 'fraud_deduction',
      'hold_release', 'cancel_hold'))`, `ADD hold_id bigint NULL REFERENCES creator_budget_holds
      (id)`, `ADD creator_entry_id bigint NULL REFERENCES creator_earnings (id)`.
    - `CHECK ((target = 'creator_cash') = (creator_kind IS NOT NULL))`,
      `CHECK (target = 'wallet' OR needs_approval)`,
      `CHECK (creator_kind IS DISTINCT FROM 'fraud_deduction' OR amount < 0)`,
      `CHECK (COALESCE(creator_kind IN ('hold_release', 'cancel_hold'), false) = (hold_id IS NOT
      NULL))`,
      `CHECK (creator_kind NOT IN ('hold_release', 'cancel_hold') OR amount > 0)`.
    - `adjustment_entry` (00007:21) redefined. Approved means an entry, except an approved
      `cancel_hold`, which never has one, and an approved `hold_release`, which has none when 0044's
      netting leaves 0 (req. 10 step 4):
      `NOT (status = 'approved' AND COALESCE(creator_kind NOT IN ('cancel_hold', 'hold_release'),
      true)) OR entry_id IS NOT NULL OR creator_entry_id IS NOT NULL`,
      `status = 'approved' OR (entry_id IS NULL AND creator_entry_id IS NULL)`,
      `creator_kind IS DISTINCT FROM 'cancel_hold' OR creator_entry_id IS NULL`,
      `entry_id IS NULL OR target = 'wallet'`,
      `creator_entry_id IS NULL OR target = 'creator_cash'`.
    - Unique index on `hold_id WHERE status IN ('pending', 'approved')`: a hold has at most one
      live request and is decided once (0042 relies on it).
  - View `v_creator_cash_unapproved` **[proposal]**, owner's rights like `v_admin_entries`
    (00018:1-3): every `creator_earnings` row of kind `adjustment`, `fraud_deduction` or
    `hold_release` with no `adjustment_requests` row where `target = 'creator_cash'`, `status =
    'approved'`, `creator_entry_id` = the row's id, `id::text` = its `approval_id`, the same
    `user_id` and `creator_kind`, the same `amount` (for `hold_release`: the row's amount is
    between 1 and the request's H, because of the netting), and `decided_by <> requested_by`.
- **Grants** are `db/roles.sql` changes, never a migration: that script revokes everything from
  `points_app` and `points_admin` (`db/roles.sql:15`, `:76`) and is re-run after every migrate
  (`db/roles.sql:1`). This intent adds:
  - `points_admin`: SELECT, INSERT on `creator_disputes`, UPDATE (`answered_by`, `answered_at`,
    `status`, `adjustment_request_id`, `resolved_by`, `resolved_at`, `decision_reason`,
    `pay_by`). It already has SELECT, INSERT on `creator_earnings` (`db/roles.sql:146`) and its
    grants on `adjustment_requests`; SELECT on `creator_budget_holds` comes with 0042's
    `db/roles.sql` change, and SELECT on 0043's batches and lines with 0043's. The `creators`
    lock needs INSERT (`EnsureCreator`) and UPDATE (`updated_at`) on `creators`, both in 0041's
    `db/roles.sql` change: the UPDATE by 0041's lock rule, the INSERT as 0041's **[proposal]**
    (0041 spec, Grants).
  - `points_app`: SELECT on `v_creator_cash_unapproved` only (it never reads
    `adjustment_requests`, `db/roles.sql:28-29`).
- **Queries**: `db/queries/adjust.sql`: `AdjustTotals` adds `AND target = 'wallet'`; the insert
  and decide queries take the new columns; the dispute queries go in the same file (sqlc package
  `adjustdb`); `make sqlc`.
- **Code** (module first, AGENTS.md):
  - `internal/adjust` owns disputes and creator cash requests: pure rules (deadlines from
    `received_at` and M, the working-day clock, `late`, `pay_by`, state checks, the request
    checks of req. 9) with table tests; `handler/` for the dispute routes; `pgrepo/` for the
    table and the transaction.
  - Modules (service packages; `internal/arch_test.go` `TestForbiddenEdges`), the one table
    shared by intents 0041-0046:

    | Module | May import (new edges in bold) |
    |---|---|
    | `creator` (0041) | nothing |
    | `creatorcash` (0042, 0044) | **creator**, **earn**, **audit** |
    | `adjust` (0045) | ledger, audit, earn (existing), **creatorcash**, **creator** |
    | `payout` (0043) | **creator**, **audit** |
    | `ledger` (0046) | earn (existing), **creator** |

    - Creator events reach their module through ports, not imports. The ledger's event handler
      gets `creator.eligibility_changed` and `creator.views_qualified` through a narrow port
      called inside the event transaction, wired in `cmd/api`. There is no `ledger →
      creatorcash` edge.
    - The writer rule. Each adapter inserts only the `creator_earnings` kinds its module owns,
      with its own sqlc queries. `creatorcash/pgrepo`: `post_day`, `month_close`,
      `guarantee_topup`, `hold_release`, `adjustment`, `fraud_deduction`. `payout/pgrepo`:
      `payout`. `ledger/pgrepo`: `migration` (exists) and `to_points`. This is not a departure,
      so no ARCHITECTURE.md entry is needed.
    - The `creators` row lock lives in `creator/pgrepo` (`EnsureCreator`, `LockCreator`); other
      adapters call it (adapter → adapter is allowed).
  - On approval of a `creator_cash` request, `adjust/pgrepo` owns the transaction: it locks the
    `creators` row through `creator/pgrepo` and runs the `creatorcash` service calls through
    `creatorcash/pgrepo.WithTx` (req. 10), as it uses `ledger/pgrepo.WithTx` +
    `ApplyAdjustment` for points today.
  - `internal/server/staff/router.go`: mount the dispute routes behind `Need` (no step-up on
    dispute routes; step-up stays on approve and reject).
  - `cmd/reconcile`: exits 1 when `v_creator_cash_unapproved` has a row **[proposal]** (exit 1 =
    money bug, the existing meaning).
- **Contract**: `contracts/http/admin.openapi.json` adds the dispute paths, the `CreatorDispute`
  schema, the new error codes (`DISPUTE_OPEN`, `DISPUTE_CLOSED`, `CORRECTION_PENDING`,
  `HOLD_DECIDED`, `HOLD_PENDING`, and `GUARANTEE_PENDING` on approve) and the request fields;
  `make openapi`.
- **Events**: none. The backend sends nothing new.
- **Kill switches**: none new **[proposal]**: a dispute and a creator cash request pay nothing by
  themselves; money leaves only through a payout batch, which `payout.all` stops (0043).
- **Monitor**: no new rule **[proposal]** (T38: no alert ships without a playbook). Overdue
  disputes show on the dashboard; unapproved rows fail the nightly reconcile.

## Money and security check
- **Append-only.** `creator_earnings` keeps its triggers (00014:285-291). A correction is a new
  row; a closed month's rows never change. A closed dispute cannot change (trigger). 0042's holds
  are never updated; the approved request is the decision.
- **Never below 0.** Applies to point wallets, not creator cash. Every write of owed cash here
  takes the `creators` row lock first, as 0041, 0043 and 0046 do, so 0046's "cash never below 0"
  check and 0043's Owed(M) never race a correction. A negative correction can leave the creator
  owing; the batch pays only a positive amount owed, and the rest is taken from future earnings as
  for fraud (Spec :250).
- **Unique key.** `adjustment:<request id>`, `fraud_deduction:<request id>`,
  `hold_release:<hold_id>` (00014 CHECK `LIKE kind || ':%'` holds). A retried approve returns the
  stored request; a collision while pending is a money bug (req. 10). The `hold_id` index decides
  a hold once; the partial unique index stops a second open dispute for the same creator and month.
- **One transaction.** `creators` lock, request decision, `creator_earnings` row, dispute status
  and audit rows commit together (req. 10).
- **Integers.** `amount` (int4 holds ±2,000,000), `amount_lak` and `claimed_lak` are integers.
- **Lao day.** Every deadline is computed on the Lao date (Terms); stored times are UTC.
- **Second person.** `needs_approval` is true for every creator cash request (CHECK), and the
  existing `adjustment_second_person` CHECK refuses a decision by the requester. The approver is
  never the creator (`SELF_ADJUSTMENT`). Approving needs step-up (Spec §6 :310).
- **Who can do what** **[proposal]** (open question 4): `bp.adjust` records, answers, closes with
  no change, and requests a correction, release or cancel. `bp.approve` approves or rejects.
  `bp.read` sees. Per-user staff rate limits apply (intent 0021). Every action is in `audit_log`
  with the actor.
- **Personal data.** `summary` holds the claim only, never bank or ID numbers (dashboard hint). The
  creator's bank account is 0043's.

## Areas of concern
- **`points_app` can insert any `creator_earnings` kind** (`db/roles.sql:139`). The CHECK needs
  only a non-empty `approval_id` (00014:257), so `points_app` (the public API, `cmd/monitor`,
  `cmd/reconcile`, `cmd/import-wallets`) could write `adjustment`, `fraud_deduction` or
  `hold_release` without an approved request. Proposal: the reconcile view above. A stronger
  option for the tech lead: an allow-list for `points_app` (trigger on `current_user`, or RLS
  `WITH CHECK`) of `post_day`, `month_close` (0042), `migration` (`cmd/import-wallets`, which runs
  as the runtime role, `cmd/import-wallets/main.go:5`) and `to_points` (0046). 0043's
  `payout_without_batch` view covers `payout`. Owner: tech lead.
- **A correction is dated when approved**, not in the disputed month: `period_month` is allowed only
  on `month_close` rows (00014:246-248). The link to M is the dispute. Monthly totals by
  `created_at` (D.9c) count it in the month of approval. Owner: finance.
- **Negative corrections** can make the amount owed negative. Spec :250 covers fraud only. Owner:
  finance.
- **Founding Creator top-up** (intent 0044, kind `guarantee_topup`) is never recomputed. When a
  correction raises M's view cash by d for a creator with a top-up t for M, staff enter d − min(d,
  t) by hand: the raise less the part of the top-up it makes unnecessary. The detail shows both
  rows. A `hold_release` for a topped-up month is netted by 0044's rule. Owner: finance.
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
5. Dispute after the 20th. Default: recorded as late, paid in the next regular batch. Product
   owner.
6. Correction after the monthly batch. Default: extra batch when 0043 req. 3 (`extra`) admits the
   creator, otherwise the next monthly batch; `pay_by` as req. 3. Finance.
7. Working day and holidays. Default: Monday to Friday, 08:00-18:00, no holidays. Finance, product
   owner.
8. Size and sign of a correction. Default: either sign, ±[2,000,000] LAK. Finance.
9. Extend `adjustment_requests` or a new table. Default: extend. Tech lead.
10. Approving creator cash with `bp.approve` alone. Default: yes, the batch approval is the second
    gate; alternative: also require `bp.payout`. Finance.
