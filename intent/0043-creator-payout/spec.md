# Spec: Creator payout batch, second approver, export and transfer record (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules; intents 0007, 0016, 0022, 0030 (approval
pattern), 0041, 0042, 0045, 0046. Sources and short names as in intent.md. A value marked
**[proposal]** is not in the spec; its reason follows it.

## Build order
0041 → 0042 → 0045 → 0043 → 0044 → 0046. Each takes the next free migration number at build time
(00028 is the highest on `develop`) and renumbers on rebase; `make check` after every rebase.
0043 needs 0041 (`creators`), 0042 (`creator_month_closes`) and 0045 (creator cash request) in
the schema before its own migration.

## Contract with the other 0b intents
- **0041** owns the `creators` row (PK `user_id`): `payout_ready` (18+ AND KYC `creator_payout`
  verified AND Creator Terms accepted) and `payout_ready_first_at`. It owns the setting
  `CREATOR_LAUNCH_DAY` (Lao date, no default; the later of the day 0b is switched on in production
  and the day identity's `creator_payout` KYC and Creator Terms consent go live; planned
  2026-12-17 **[proposal]**). Its `db/roles.sql` change grants `UPDATE (updated_at) ON creators`
  to every role that locks the row, `points_admin` included, so this spec's `FOR UPDATE` works.
  Event `creator.eligibility_changed` is defined there.
- **Lock order** (0041 req. 6): the `creators` row first, except 0042's month advisory lock and,
  in an event transaction, its `inbound_events` row (and `user_status` for the ban port), which
  come before it (this spec never takes the month lock). This spec takes several `creators` rows
  only in `user_id` order, then batch rows (`FOR UPDATE`, in `id` order), then lines.
- **0042** owns `post_day` and `month_close` rows, the close run record `creator_month_closes` (PK
  `period_month`), over-budget money kept outside `creator_earnings` (`creator_budget_holds`), and
  the one migration that redefines the `creator_earnings` kind CHECKs and adds the creator switch
  keys (`hold_release`, `guarantee_topup`, `to_points`; `creator.earn`, `creator.guarantee`). This
  spec adds no kind and no switch key. Event `creator.views_qualified` is defined there.
- **0044** owns kind `guarantee_topup` (Founding Creator top-up).
- **0045** owns disputes (`creator_disputes`) and the **creator cash request**: an
  `adjustment_requests` row with `target = 'creator_cash'` and `creator_kind` `adjustment`,
  `fraud_deduction` or `hold_release`. It is always two-person, and its approval writes the
  `creator_earnings` row.
- **0046** owns kind `to_points` (migrated cash returned to points) and the deadline rule:
  `CREATOR_LAUNCH_DAY` + 6 calendar months, 00:00 Lao, clamped to the month's end **[proposal, in
  0046]**.
- **Modules**: `internal/creator` (0041, eligibility, no money), `internal/creatorcash` (0042 and
  0044), `internal/payout` (this spec: batches, export, `payout` rows), `adjust` (0045), ledger
  (0046's one-off return).
- **0043** (this spec) reads every kind as owed. It writes only `payout` rows and its own tables.

## Requirements
1. **What a creator is owed for month M.** Owed(M) is the sum of the creator's `creator_earnings`
   rows (00014:209-211), leaving out every row dated after M: `post_day` rows with `earn_day` on or
   after the first day of M+1 (estimates of a month not yet closed, Seq:2164), and rows whose
   `period_month` is after M (`month_close`, `guarantee_topup`). Every other row counts:
   `migration`, `adjustment`, `fraud_deduction`, `payout`, 0042's `hold_release` and 0046's
   `to_points`. Leaving out later-dated rows lets a batch for an older closed month see the money
   as it stood at that month's close. Over-budget money is not in `creator_earnings` (0042), so it
   is never paid here.
2. **Migrated cash rule (0046, RM:245, Spec:247).** The deadline is 0046's: `CREATOR_LAUNCH_DAY`
   (0041) + [6] months (Spec:421), computed only by `creator.Deadline` (0041), which the builder
   calls. After the deadline, the builder leaves the `migration` rows' amount out of Owed(M) for
   a creator in this case:
   - `creators.payout_ready_first_at` is null or on or after the deadline;
   - and no `to_points` row exists for the creator yet.
   That cash belongs to points now. The builder reads this under the `creators` row lock, so it
   cannot race 0046's return.
3. **Two batch kinds** **[proposal: Spec:247 says "a monthly export"; late corrections (0045,
   SLA:266) and failed transfers need a way to pay before the next month]**:
   - `monthly`: at most one per M that is not rejected, withdrawn or expired (unique partial
     index). Allowed from the **[21st]** of M+1 (Lao date) **[proposal: disputes are open until
     the [20th], Spec:246]**.
   - `extra`: any day once M is closed, any number per M. Only for a creator who already has a
     `paid` line in a batch for M (a late correction) or whose last line for M is `failed`. The
     minimum (rule 6) does not apply to them.
4. **Build** (`POST /api/v1/admin/payouts`, body `{"month": "YYYY-MM", "kind": "monthly" |
   "extra"}`). Build and `GET …/candidates` first expire every stale pending batch (req. 9), so a
   batch past [72 h] never blocks `MONTHLY_BATCH_EXISTS` or leaves a creator out as `open_line`.
   These checks run next, and each refusal writes nothing:
   1. `payout.all` off: 409 `PAYOUTS_PAUSED` (Spec:287, Seq:2245, Seq:2292).
   2. Month M has no row in `creator_month_closes` (0042): 409 `MONTH_NOT_CLOSED`.
   3. `monthly` before the [21st] of M+1: 409 `PAYOUT_TOO_EARLY`; a second live `monthly` batch for
      M: 409 `MONTHLY_BATCH_EXISTS`.
   Then the builder takes the creators with `creator_earnings` rows (for `extra`, only those of
   req. 3), locks their `creators` rows with `creator/pgrepo.LockCreator` (`FOR UPDATE`) in
   `user_id` order, and decides for each in this order. The first rule that matches leaves the
   creator out with that reason; the build screen lists them:
   1. `not_payout_ready`: no `creators` row, or `payout_ready` is false (0041; Spec:247 identity
      check before the first payout). **This is the only identity gate on creator cash**
      (Business #22, decided by the owner 2026-12-09: RM:458 and Spec:247 at `tripbuddy-point`
      ae8e7fc). Creators earn before the check passes (0042), and this rule keeps their owed cash
      out of every batch until `payout_ready` is true. The cash is carried, never lost: the first
      batch after the check passes pays all of it (with req. 2 for migrated cash). A creator with
      no `creators` row is skipped: not locked, and no row is inserted (only 0041's handler, 0045's
      approval and 0046's return call `EnsureCreator`, 0041 req. 6).
   2. `held`: the creator has an open hold, or `user_status.banned` is true (req. 13). If the
      creator has an `open` line in another batch, the build cancels it (cause `hold`, audit
      `payout_line.cancelled`) after locking that batch row.
   3. `open_line`: the creator is on an open line of another batch (req. 7). This runs before
      Owed(M) is read; the unique open-line index backs it.
   4. `nothing_owed`: Owed(M) after req. 2 is ≤ 0. A negative sum is fraud found later, taken from
      future earnings (Spec:250).
   5. `deleted_below_minimum`: the account deletion is final (req. 14) and Owed(M) <
      [20,000 LAK] (Spec:195, Spec:411).
   6. `below_minimum` (`monthly` only): Owed(M) < [100,000 LAK] (Spec:248) and neither applies:
      - (a) the oldest row since the creator's last `payout` row has a Lao month of M − 5 or
        earlier **[proposal: six closed months M−5…M; the spec does not say where the 6 months
        start]**;
      - (b) the deletion is final and Owed(M) ≥ 20,000 **[proposal: deletion is the last chance
        to pay]**.
   7. `no_bank_account`: identity has no verified payout account (req. 5).
   8. Otherwise the creator gets a line: `gross_lak` = Owed(M), with the flags `paid_anyway` (6a),
      `deletion` (6b), `late` (req. 3 extra) and `released_hold_id` (the last released hold, if
      any).
   No line at all: 409 `NOTHING_TO_PAY`. Otherwise the batch is stored `pending` with `line_count`
   and `total_lak` = Σ `gross_lak`, in one transaction with the locks, its lines and an audit row
   `payout_batch.requested`.
5. **Bank account on the line.** The builder reads the verified payout account from identity
   (req. 16) and stores `bank` and `account_last4` only. Bank numbers and holder names are never
   stored in points **[proposal: identity holds KYC data, encrypted (Spec:247)]**.
6. **Approve** (`POST /api/v1/admin/payouts/{id}/approve`, body `{"expected_total_lak": n}`), one
   transaction:
   - Refusal order, each writing nothing: `payout.all` off → 409 `PAYOUTS_PAUSED`; the caller is
     the requester → 403 `SAME_APPROVER` (Spec:308, Dec:65); the batch is expired → 409
     `PAYOUT_BATCH_EXPIRED`; the batch is not `pending` → 409 `ALREADY_DECIDED`; no `open` line of
     a creator without an open hold or ban → 409 `NOTHING_TO_PAY`; `expected_total_lak` ≠
     `total_lak` → 409 `BATCH_TOTAL_CHANGED`.
   - On success: `approved`, `approved_total_lak` = `expected_total_lak`, `decided_by` and
     `decided_at`, an audit row. The same transaction cancels the open lines of held or banned
     creators (cause `hold`, audit `payout_line.cancelled`). The stored approved total is the
     number the approver saw (Spec:300).
7. **Lines keep their creator and amount.** No route changes them after the build **[proposal:
   to change a batch, withdraw or reject it and build again; an edit would need its own second
   approval]**. A creator has at most one `open` line across all batches (unique partial index).
   Line states and causes:
   - `open` → `paid`, `failed` or `cancelled`;
   - `failed` → `paid` (req. 11);
   - `cancelled` with cause `hold` or `bank_changed` → `paid` (req. 11, confirmed record, only for
     a line with an `export_id`);
   - `cancelled` causes: `batch_not_approved` (the batch was rejected, withdrawn or expired, same
     transaction), `hold` (req. 13), `bank_changed` (req. 10), `superseded` (req. 11). A
     `superseded` line never goes to `paid`.
   Any transaction that leaves an `approved` batch with no `open` line sets it `closed`: a
   record, a supersede, or a build, approve, export or record that cancels a held creator's last
   open line. A `pending` batch with no payable open line is refused on approve (409
   `NOTHING_TO_PAY`) and ends by withdraw, reject or expiry.
8. **Reject and withdraw** (`POST /api/v1/admin/payouts/{id}/reject`, body `{"reason": "…"}`,
   reason ≥ 5 characters). A second person rejects (`rejected`). The requester rejecting their own
   batch withdraws it (`withdrawn`), as intent 0022 does. Neither moves money.
9. **Expiry.** A batch still `pending` [72 h] after `requested_at` is `expired`, `decided_by =
   'system'`, `decided_at = requested_at + 72 h` (Spec:447; same rule and same lazy store as
   intent 0022, `internal/adjust/adjust.go:222-306`). An approved batch never expires.
10. **Export** (`GET /api/v1/admin/payouts/{id}/export.csv`). The batch must be `approved` or
    `closed` (else 409 `BATCH_NOT_APPROVED`); `payout.all` off → 409 `PAYOUTS_PAUSED`.
    - **One file per batch** **[proposal: a re-download must not create a second, different
      payment list]**. Every export locks the batch row (`FOR UPDATE`) before it reads or sets any
      line's `export_id` or `status`; the supersede rule (req. 11) takes the same lock, so the two
      never interleave. The first export fixes the file's lines: every `open` line whose creator
      has no open hold and is not banned. Each gets `export_id`. The open lines of held or banned
      creators are cancelled in the same transaction (cause `hold`, audit `payout_line.cancelled`)
      and never written. Every later download returns the same rows in the same order, except:
      - a line `cancelled` since then, for any cause, is left out;
      - a line recorded `failed` is left out **[proposal: its amount goes into a later batch, so
        it must never be a payable row again]**;
      - each download first cancels the open lines of creators held or banned since (cause
        `hold`).
      Every line left out counts on the "not in the file" side of the total check. The new hash
      is stored, and the screen names each line left out. Lines already recorded `paid` are
      written as recorded and marked "already paid: do not transfer again"; there is no `paid` →
      `cancelled`.
    - **Bank check, on `open` rows only.** For each `open` row the server reads the account
      number from identity. If the last 4 digits differ from the line's, that one line is
      cancelled (cause `bank_changed`, audit `payout_line.cancelled`) and left out; it counts on
      the "not in the file" side and its amount stays owed for a later batch. The rest of the file
      is sent **[proposal: the approver approved that account; one changed account must not block
      every other creator in the batch]**. A `paid` row is never re-checked.
    - **Total check, from the file itself.** The server parses the bytes it is about to send:
      `file_gross_lak` = Σ `gross_lak` of the file rows, `file_net_lak` = Σ `net_lak`. It is a
      match when every row's `gross_lak` and `net_lak` equal its line's, and `file_gross_lak` + Σ
      `gross_lak` of the batch's lines not in the file = `approved_total_lak`. Every download
      writes one `creator_payout_exports` row (both sums, row count, SHA-256, who, when,
      `matched`). No match → the row is stored with `matched = false`, 409 `EXPORT_TOTAL_MISMATCH`,
      no file, and the monitor pages P1 (req. 12).
11. **Record a transfer.** Every record locks the creator's `creators` row, then the batch rows it
    touches (`FOR UPDATE`, in `id` order: this line's batch and, under the supersede rule, the
    batch of the creator's later open line), then the lines.
    - **Paid**: `POST /api/v1/admin/payouts/{id}/lines/{user_id}/paid`, body `{"bank_reference":
      "…"}` (1–128 characters), `bp.payout`. For an `open` line of a creator with no open hold and
      no ban. A held or banned creator → 409 `CREATOR_HELD`: use the confirmed record below.
    - **Confirmed record of a transfer already made**: the same route with `{"bank_reference",
      "confirm_reason"}` (reason ≥ 5 characters). It needs `bp.approve` as well as `bp.payout`,
      and step-up. It records a `failed` line whose transfer landed after all, a line `cancelled`
      with cause `hold` or `bank_changed` that has an `export_id`, or an `open` line of a held or
      banned creator. **It is never refused for a hold or a ban** **[proposal: the ledger must show
      money that left the bank; a hold only stops new exports; the hold stays open]**. Audit
      `payout_line.paid_confirmed`.
    - Both records:
      - The line has an `export_id` from a `matched` export; else 409 `EXPORT_REQUIRED`
        **[proposal: money leaves only from a file the check has seen]**.
      - A `paid` line with the same reference returns the original result (money rule 3); another
        reference → 409 `ALREADY_RECORDED`. A `superseded` or `batch_not_approved` line → 409
        `LINE_NOT_OPEN`.
      - **Supersede rule** (for every record of a line that is not `open`). If the creator has an
        `open` line in another batch: when that line has an `export_id`, refuse with 409
        `LATER_LINE_EXPORTED` until that line is recorded `failed`; otherwise set it `cancelled`
        (cause `superseded`) in the same transaction **[proposal: the later line may already sit
        in a file finance can transfer; a superseded line never returns to `paid`]**. The later
        batch row is locked before its line's `export_id` is read, as export locks it (req. 10).
      - One transaction: insert the `creator_earnings` row (`kind payout`, `amount_lak =
        −gross_lak`, `payout_batch_id` = batch id, `bank_reference`, `approval_id` = batch id,
        `created_by` = the recorder, key `payout:<batch>:<user>`, 00014:250-255); set the line
        `paid` with `payout_entry_id`; apply the supersede rule; write an audit row; close every
        batch left with no open line (req. 7).
      - `payout.all` does not block a record **[proposal: the money already left the bank;
        refusing the record would make the ledger wrong]**.
    - **Failed**: `POST …/lines/{user_id}/failed`, body `{"reason": "…"}`, `bp.payout`, on an
      `open` line. No money row. The amount stays owed and the creator can join an `extra` or
      later batch (Seq:2294).
12. **Monitor rule `payout_total_mismatch`, P1** (Spec:297). Every [5 min] (Spec:293) the monitor
    reads the view `v_payout_batch_mismatch` (req. 19) and opens one alert per batch and problem
    (fingerprint). Playbook: runbook "payout_total_mismatch" in `ops/monitor.md`; first action
    `payout.all` off. The rule lands in `monitor.Rules` and `ops/bands.yaml`, and the "Later" line
    `ops/monitor.md:47` loses "payout total mismatch".
13. **Holds** (`creator_payout_holds`). An open hold, or `user_status.banned` true, stops new lines
    and new exports for the creator and the plain record (reqs. 4, 10, 11). Placing a hold writes
    only the hold row. The creator's `open` lines are cancelled (cause `hold`, audit
    `payout_line.cancelled`) by the next `points_admin` path that meets them: build, approve,
    export or record, each of which re-checks holds. Export never writes a held creator's line,
    so no new transfer starts. The batch's approved total does not change; a cancelled line counts
    on the "not in the file" side of req. 10.
    - `ban_cheating`, `ban_timed`, `ban_unknown`: written by the `user.banned` handler (cmd/api,
      `points_app`) through a narrow port called inside the event transaction, after
      `user_status`, under the creator's `creators` lock when the row exists, for a user with a
      `creators` row or a `creator_earnings` row. **The port runs only when `applyUserStatus`
      applied the event** (outcome `applied`; never on `stale_version`,
      `internal/ledger/service.go:213-227`), so a late, older `user.banned` never opens a hold
      after a newer unban. On `user.banned` it inserts a ban hold, or, when the user already has
      an open ban hold, updates that hold's `kind`, `ends_at`, `review_due_at` and `event_id`
      (a timed ban made a cheating ban, a new end time), so the one-open-ban-hold index never
      fails. On `user.unbanned` it releases the open ban hold (system, outcome `released`). It
      writes no line, batch or audit row; the hold row is the record. Cheating or unknown:
      `review_due_at` = ban time + [90 days] (Spec:194, Spec:415). Timed: `ends_at` stored
      (Spec:198).
    - `fraud_review`: placed by one staff member (`POST /api/v1/admin/payouts/holds`, body
      `{"user_id", "reason"}`) (Spec:250) **[proposal: one person, because it moves no money, like
      turning a switch off]**.
    - Release (`POST /api/v1/admin/payouts/holds/{id}/release`, body `{"reason", "outcome"}`):
      `released` lets the creator join the next batch, whose line shows `released_hold_id` to the
      approver; `cancelled` needs `request_id` of an approved 0045 creator cash request
      (`fraud_deduction`) for this creator. That approval is the confirmation (Spec:194).
    - Nothing happens by itself at day 90. The held list shows "review due" **[proposal: money
      never moves without a person; open question 8]**.
    - The migration backfills a `ban_unknown` hold for every user with `user_status.banned = true`
      and `creator_earnings` rows.
14. **Final deletion** comes from `user.deleted` v1. `docs/events.md:241` names it only as
    "later"; this spec proposes the event **[proposal]**: `{user_id, version, deleted_at}`, sent by
    tripbuddy-backend when the [30-day] grace ends (Spec:195). Points stores it on `user_status`
    (new column `deleted_at`, same version guard). If another intent defines `user.deleted`
    first, this spec uses that definition.
15. **`user.banned` v1 gains two optional fields** **[proposal: names and values; the spec has no
    ban reason in the event]** (an addition, allowed in a version per `contracts/README.md:22`):
    - `ban_kind`: one of `cheating`, `timed`, `other`;
    - `ends_at`: RFC 3339; required when `ban_kind` is `timed`.
    Points accepts them before the backend sends them. `cheating` → `ban_cheating`; `timed` →
    `ban_timed`; `other` or no field → `ban_unknown`, held like a cheating ban **[proposal: the
    safe side, since no cash leaves]**.
16. **Identity lookup** (identity delivers) **[proposal: route, secret and shape]**: `GET
    /internal/v1/creators/{user_id}/payout-account`, signed with the internal HMAC recipe
    (`docs/events.md` §3) and a new secret `IDENTITY_SECRET`; returns `{bank, account_name,
    account_number, verified_at}`; 404 when no verified `creator_payout` account exists. Points
    calls it at build (req. 5) and at export (req. 10). The response is never logged.
17. **Kill switch `payout.all`** (`internal/killswitch/killswitch.go:23`) becomes live. It blocks
    build, approve and export (reqs. 4, 6, 10). Record, holds and reads keep working. The code PR
    changes `ops/kill-switches.md:19` to: "`payout.all` | **live** | creator payout batches:
    build, approve, export (intent 0043); recording a transfer already made still works". Spec §6
    names only creator payouts for this key (Spec:287). Vendor payouts get their own key when they
    ship.
18. **Permissions.** New `bp.payout` (TechStack:485 "later `bp.payout`") in
    `internal/auth/staff_guard.go:18-22`. Every payout route needs it. Approve and reject also
    need `bp.approve` and step-up **[proposal: a points-only approver cannot release cash, and a
    payout clerk cannot approve]**. Export needs step-up **[proposal: the file holds bank account
    numbers]**. Writes count against the per-user staff write limit (intent 0021). `GET
    /api/v1/admin/me` lists `bp.payout` and the payout settings.
    Accepted on purpose: 0044's top-up and 0045's corrections create owed cash with `bp.approve`
    alone. The payout batch, approved by a different person with `bp.payout` + `bp.approve`, is
    the second gate before any LAK leaves. Finance may change this (open question 1).
19. **View `v_payout_batch_mismatch`** (`batch_id`, `period_month`, `approved_total_lak`,
    `lines_total_lak`, `recorded_total_lak`, `problem`). One row per batch and problem:
    - `export_total`: an export row with `matched = false`;
    - `lines_total`: Σ `gross_lak` of the batch's lines ≠ `approved_total_lak` (approved or closed
      batch);
    - `recorded_total`: −Σ of the batch's `payout` rows > `approved_total_lak`;
    - `payout_amount`: a `payout` row ≠ −`gross_lak` of its line, or its line is not `paid`;
    - `payout_without_batch`: a `payout` row whose `payout_batch_id` is not an approved or closed
      batch.
    `points_app` (the monitor's role, `db/roles.sql:29`) gets SELECT on it, as on the other `v_*`
    views.
20. **Tax (#10, Dec:59).** Every line has `withholding_lak` (0 until Legal and Finance decide) and
    `net_lak = gross_lak − withholding_lak`. The `payout` row is −`gross_lak`. The file pays
    `net_lak` **[proposal: the creator's owed sum drops by what they earned; the withheld part
    goes to the tax office outside this service]**.
21. **Screens** (points dashboard, `web/`; see Design).

## Design
- **Migration** (number per "Build order"; never 00014). Tables:
  - `creator_payout_batches`: `id` uuid PK, `kind` in (`monthly`, `extra`), `period_month` date
    (day 1), `status` in (`pending`, `approved`, `rejected`, `withdrawn`, `expired`, `closed`),
    `line_count` int > 0, `total_lak` bigint > 0, `approved_total_lak` bigint NULL,
    `requested_by`, `requested_at`, `decided_by`, `decided_at`, `decision_reason`, `closed_at`.
    CHECKs as `issue_log` (00024:55-58): a second person for `approved` and `rejected`;
    `withdrawn` only by the requester; `expired` only by `system`; `approved_total_lak` set iff
    `approved` or `closed`, and = `total_lak`. Unique partial index (`period_month`) WHERE `kind =
    'monthly' AND status IN ('pending', 'approved', 'closed')`. A guard trigger allows only
    pending → a decision and approved → closed. No DELETE, no TRUNCATE.
  - `creator_payout_lines`: PK (`batch_id`, `user_id`), `gross_lak` bigint > 0, `withholding_lak`
    bigint ≥ 0, `net_lak` (CHECK = gross − withholding, > 0), `bank`, `account_last4` (4 digits),
    `paid_anyway`, `deletion`, `late` (booleans), `released_hold_id` NULL, `status` in (`open`,
    `paid`, `failed`, `cancelled`), `cancel_cause` in (`batch_not_approved`, `hold`,
    `bank_changed`, `superseded`) (set iff `cancelled`), `export_id` NULL, `payout_entry_id`
    bigint NULL REFERENCES `creator_earnings` (set iff `paid`), `bank_reference`, `failed_reason`,
    `confirm_reason`, `recorded_by`, `recorded_at`. Unique partial index (`user_id`) WHERE
    `status = 'open'`. The guard allows only the transitions of req. 7 and never changes
    `batch_id`, `user_id`, `gross_lak`, `withholding_lak` or `net_lak`.
  - `creator_payout_exports`: append-only (`money_append_only`, 00014:268). `id`, `batch_id`,
    `format` (`csv`), `row_count`, `file_gross_lak`, `file_net_lak`, `file_sha256`, `matched`,
    `exported_by`, `exported_at`.
  - `creator_payout_holds`: `id` uuid, `user_id`, `kind` in (`ban_cheating`, `ban_timed`,
    `ban_unknown`, `fraud_review`), `reason`, `event_id` (set iff a ban kind), `placed_by`,
    `placed_at`, `ends_at`, `review_due_at`, `released_by`, `released_at`, `release_reason`,
    `outcome` in (`released`, `cancelled`), `request_id` (uuid, set iff `cancelled`, REFERENCES
    `adjustment_requests`, 00007:7). One open ban hold per user (partial unique index). The guard
    allows one release, and on an open ban hold an update of `kind`, `ends_at`, `review_due_at`
    and `event_id` (req. 13).
  - `user_status.deleted_at` timestamptz NULL (req. 14).
  - View `v_payout_batch_mismatch` (req. 19).
- **Grants (`db/roles.sql`, not the migration).** `db/roles.sql` starts by revoking everything
  from `points_app` and `points_admin` (`db/roles.sql:15`, `:76`) and is re-run after every
  migrate (`:1`), so every grant this spec needs is a `db/roles.sql` change:
  - `points_admin`: SELECT and INSERT on the four tables; UPDATE on these columns only:
    - `creator_payout_batches`: `status`, `decided_by`, `decided_at`, `decision_reason`,
      `approved_total_lak`, `closed_at`;
    - `creator_payout_lines`: `status`, `cancel_cause`, `export_id`, `payout_entry_id`,
      `bank_reference`, `failed_reason`, `confirm_reason`, `recorded_by`, `recorded_at`;
    - `creator_payout_holds`: `released_by`, `released_at`, `release_reason`, `outcome`,
      `request_id`;
    and SELECT on `user_status` (the builder's `held` and deletion rules and the record's
    `CREATOR_HELD` read it in cmd/admin; `db/roles.sql:35` grants it to `points_app` only).
  - `points_app`: SELECT and INSERT on `creator_payout_holds`, and UPDATE on its `kind`,
    `ends_at`, `review_due_at`, `event_id` (a newer ban) and `released_by`, `released_at`,
    `release_reason`, `outcome` (an unban) (the ban port); SELECT on `creator_payout_lines`
    (intent 0046's return, running as `points_app`, skips a creator with an open line); SELECT
    on the view (the monitor). No INSERT or UPDATE on lines, nothing on batches, and no
    `audit_log` rows for payouts.
  - `points_report`: SELECT on the four tables.
  - The `creators` lock grant is 0041's (see the contract).
- **Module `internal/payout`** (pure): Owed(M) and the decision table of req. 4, the batch and
  line state machines (`Batch.Approve`, `Reject`, `Expire`, `Close`; line transitions of req. 7),
  hold kinds and the ban mapping, the CSV writer and the file check of req. 10. Lao dates come in
  as a `time.Location` from `cmd/admin`, so `payout` needs no `earn` import. `payout/handler` has
  the staff routes; `payout/pgrepo` (sqlc `payoutdb`, `db/queries/payout.sql`) inserts `payout`
  rows (its only `creator_earnings` kind) and writes its own tables. It calls
  `creator/pgrepo.LockCreator` (adapter → adapter is allowed) and `creator.Deadline` (req. 2).
  The `user.banned` and `user.unbanned` handlers reach holds through a port `ledger.BanHolds`,
  whose methods use builtin types only (as `Switches` does), so `payout/pgrepo` does not import
  `ledger`. `cmd/api` wraps the `payout/pgrepo` constructor in a closure and passes it to
  `ledgerpg.New` as the factory `func(pgx.Tx) ledger.BanHolds`; the ledger's transaction repo
  calls it with its own `pgx.Tx`, so the port runs in the event transaction. `ledger/pgrepo`
  never imports `payout`: `TestForbiddenEdges` checks
  edges transitively (`internal/arch_test.go:78-80`), and `payout/pgrepo` writes audit rows,
  which the existing row ledger ↛ audit forbids (`internal/arch_test.go:122`). The 0b edge table
  shared by 0041-0046, copied verbatim
  (`internal/arch_test.go` `TestForbiddenEdges`):

  | Module | May import (new edges in bold) |
  |---|---|
  | `creator` (0041) | nothing |
  | `creatorcash` (0042, 0044) | **creator**, **earn**, **audit** |
  | `adjust` (0045) | ledger, audit, earn (existing), **creatorcash**, **creator** |
  | `payout` (0043) | **creator**, **audit** |
  | `ledger` (0046) | earn (existing), **creator** |

- **Identity client** `internal/clients/identity` (req. 16). `IDENTITY_URL` and `IDENTITY_SECRET`
  (≥ 32 characters, distinct) in `LoadAdmin` only; cmd/api never calls identity.
- **Staff routes** (`contracts/http/admin.openapi.json`, then `make openapi`):

  | Method and path | Permission | Answer |
  |---|---|---|
  | `GET /api/v1/admin/payouts/candidates?month=&kind=` | `bp.payout` | payable and left-out creators with reasons, totals, open disputes for M (0045, read-only warning) |
  | `POST /api/v1/admin/payouts` | `bp.payout` | 201 batch with lines |
  | `GET /api/v1/admin/payouts`, `GET /api/v1/admin/payouts/{id}` | `bp.payout` | batches; one batch with lines and exports |
  | `POST /api/v1/admin/payouts/{id}/approve`, `/reject` | `bp.payout` + `bp.approve`, step-up | batch |
  | `GET /api/v1/admin/payouts/{id}/export.csv` | `bp.payout`, step-up | file |
  | `POST /api/v1/admin/payouts/{id}/lines/{user_id}/paid`, `/failed` | `bp.payout` (confirmed record: + `bp.approve`, step-up) | line |
  | `GET /api/v1/admin/payouts/holds`, `POST /api/v1/admin/payouts/holds`, `POST /api/v1/admin/payouts/holds/{id}/release` | `bp.payout` | holds, plus every creator left out as `not_payout_ready` with Owed (latest closed month) and the Lao date of their oldest unpaid row |

- **Export file** **[proposal, open question 3]**. UTF-8 CSV with a header row and LAK as
  integers. Columns: `batch_id`, `period_month` (YYYY-MM), `line_no`, `user_id`, `bank`,
  `account_name`, `account_number`, `gross_lak`, `withholding_lak`, `net_lak`, `transfer_note`
  (`TripBuddy creator YYYY-MM <batch short id>`). Rows sorted by `user_id`. The bank pays Σ
  `net_lak`. File name: `payout-<YYYY-MM>-<batch short id>.csv`. BCEL One bulk upload is a later
  `format=bcel_one` from finance's template.
- **Audit** (`audit_log`, subjects `payout_batch`, `payout_line`, `payout_hold`):
  `payout_batch.requested`, `.approved`, `.rejected`, `.withdrawn`, `.expired`, `.exported`;
  `payout_line.paid`, `.paid_confirmed`, `.failed`, `.cancelled`; `payout_hold.placed`,
  `.released` for staff holds only (a ban hold's record is the hold row with its `event_id`).
  Each in the same transaction as the change.
- **Dashboard screens** (`web/src/features/payouts`, route `_staff/payouts`):
  1. **Build batch**: pick a closed month and `monthly` or `extra`. It shows candidates (payable
     lines with flags; left-out creators by reason), the total, and the open-dispute count as a
     warning. **Build**.
  2. **Approve**: shown to a person other than the requester. Lines, flags, released holds, bank
     and last 4 digits, total. **Approve** sends the total shown. **Reject** needs a reason. The
     requester sees **Withdraw** and the text "payout batches need a second person".
  3. **Export**: download the file (step-up). It shows past downloads, `matched`, lines removed
     by a hold and lines already paid.
  4. **Record transfer**: per line, a bank reference and **Paid**, or **Failed** with a reason;
     **Confirm transfer already made** (approver, step-up, reason) on a failed line, a line
     cancelled by a hold or a bank change after export, or a held creator's line. Progress shows
     paid, failed, cancelled and open counts.
  5. **Held list**: open holds by kind, ban end time, "review due" from `review_due_at`. **Place
     fraud hold** and **Release** (outcome `released`, or `cancelled` with the 0045 request). A
     second section, **Waiting for the identity check**, lists creators left out as
     `not_payout_ready` with their owed cash and since when, largest first, and the total.
- **Settings**: `LoadAdmin` (`internal/platform/config/admin.go`) reads `PAYOUT_MINIMUM_LAK`
  [100000], `PAYOUT_DELETION_MINIMUM_LAK` [20000], `PAYOUT_CARRY_MONTHS` [6], `PAYOUT_BUILD_DAY`
  [21] **[proposal]**, `PAYOUT_BATCH_EXPIRY` [72h], and 0041's `CREATOR_LAUNCH_DAY`. `config.Load`
  (`internal/platform/config/api.go:36`, cmd/api) reads `CREATOR_BAN_HOLD_DAYS` [90].
- **Docs**: `docs/events.md` (`user.banned` fields, `user.deleted`), `ops/kill-switches.md:19`
  (req. 17), `ops/monitor.md` (rule, view, runbook), `ops/payout.md` (new finance runbook: build,
  approve, export, transfer, record, failed and late lines), and `AGENTS.md` (endpoints, env,
  `bp.payout`; needs `SDLC_TASK=config`).

## Money and security check
1. Append-only: `creator_earnings` (00014:285-292) and `creator_payout_exports` by trigger.
   Batches, lines and holds change only by the guarded transitions of reqs. 7 and 13.
2. Never below 0: there is no balance column. Owed(M) ≤ 0 is never paid (req. 4.4). A payout row is
   exactly −`gross_lak` of an approved line, which was ≤ Owed(M) at build under the `creators`
   lock. A deduction approved after the build can leave the sum negative, and future earnings
   repay it (Spec:250).
3. Unique key: `payout:<batch>:<user>` (00014:254) and the unique open line per creator. A retried
   record returns the first result. A creator is never on two open lines. A `failed → paid`
   record cancels the creator's later open line in the same transaction.
4. One transaction each for build, approve, expire, export row, record and staff hold change,
   with its audit row. A ban hold change runs inside the event transaction and writes no audit
   row; its record is the hold row with its `event_id` (req. 13). Lock order: `creators` rows (in `user_id`
   order), then batch rows (in `id` order), then lines.
5. Integer LAK (bigint). Lao dates for the build day and for months.
- Two people: approve refuses the requester (`SAME_APPROVER`), and the CHECK refuses it in the
  database too. The payout row carries the batch id as `approval_id` (00014:257).
- Who can act: staff with `bp.payout`; approval and the confirmed record also need `bp.approve`
  and step-up (intent 0016). Ban holds come from tripbuddy-backend events (HMAC `EVENTS_SECRET`).
- Personal data: no bank numbers or names stored in points, and none in logs or audit rows.
  Export is step-up and audited with the file hash.

## Areas of concern
- Owed cash builds up for creators who never pass the identity check (Business #22, req. 4.1):
  it stays in `creator_earnings` and is never paid. The held list shows each creator and the total
  (req. 21, screen 5). Migrated cash of such creators goes back to points after the deadline
  (0046); earned cash has no such rule. Owner: Finance (whether to remind, report or write off).
- Spec:247 says a monthly export is "of approved amounts", while Seq:2273 checks the total at
  export. This spec stores the approved total, checks the file it writes at export, and checks
  lines and payouts on the loop. Owner: tech lead.
- Extra batches go beyond "monthly" (Spec:247). Owner: Finance.
- A transfer that already left the bank is always recordable through the confirmed record
  (req. 11), even while the creator is held or banned. If a creator is paid twice (a `failed`
  line paid at the bank after its `extra` line was also paid), the owed sum goes negative and
  future earnings repay it. Owner: Finance.
- Decision #16 is open (Dec:65). If finance drops "always" for small batches, req. 6 changes.
  Owner: Finance.
- A cheating-ban hold past day 90 with no decision blocks cash indefinitely (req. 13). Owner:
  product owner + Legal.
- Identity has no `creator_payout` level or payout account today. tripbuddy-auth
  `origin/feature/identity-service` `internal/auth/kyc.go:67-70` handles only `level_1` and
  `level_2`, and the file never names `creator_payout`. Without req. 16
  no line can be built. Owner: identity lead.
- `ops/report.md:34` says `creator_earnings` lives in tripbuddy-backend. It is in this service
  (00014). The fix belongs to the report doc, outside this intent. Owner: tech lead.
- Tax: paying net with withholding 0 is a placeholder. The 0b go / no-go needs the 11.1 tax answer
  (RM:416). Owner: Legal + Finance.

## Open questions carried from intent.md
1. Permissions `bp.payout` plus `bp.approve` for approval; 0044 and 0045 rely on the batch as the
   second gate (Finance + tech lead).
2. #16 always two people (proposed yes).
3. Export format: plain CSV now, BCEL One later (Finance).
4. Withholding and gross vs net: row gross, file net, withholding 0 until decided (Legal +
   Finance).
5. Carry-over clock: oldest row since the last payout, M − 5 (product owner).
6. Deletion: ≥ 20,000 paid even below the minimum; below that, never paid (product owner).
7. Ban kind on `user.banned` (backend lead).
8. "Confirmed" and day 90: confirmed = an approved 0045 `fraud_deduction`; nothing automatic at
   day 90 (product owner + Legal).
9. Identity payout-account lookup (identity lead).
10. Alert timing: export refusal plus the 5-minute rule (tech lead).
11. No edit after approval (Finance).
12. Calendar: monthly batch from the [21st], extra batches any day after the month closes
    (Finance).
