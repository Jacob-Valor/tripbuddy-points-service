# Spec: Creator payout batch, second approver, export and transfer record (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules; intents 0007, 0016, 0022, 0030 (approval
pattern), 0041, 0042, 0045, 0046. Sources and short names as in intent.md. A value marked
**[proposal]** is not in the spec; its reason follows it.

## Contract with the other 0b intents
- **0041** owns the `creators` row (PK `user_id`): `payout_ready` (18+ AND KYC `creator_payout`
  verified AND Creator Terms accepted) and `payout_ready_first_at` (set once, never cleared). Event
  `creator.eligibility_changed` is defined there. Lock order: the `creators` row before anything
  else.
- **0042** owns `post_day` and `month_close` rows, the close run record `creator_month_closes` (PK
  `period_month`), over-budget money kept outside `creator_earnings` (`creator_budget_holds`), and
  kind `hold_release`. Its earning switch is `creator.earn`. Event `creator.views_qualified` is
  defined there.
- **0044** owns kind `guarantee_topup` (Founding Creator top-up). A person with `bp.approve`
  approves it, and the payout batch approval is its second check.
- **0045** owns disputes (`creator_disputes`) and the **creator cash request**: an
  `adjustment_requests` row with `target = 'creator_cash'` and `creator_kind` `adjustment` or
  `fraud_deduction`. It is always two-person, and its approval writes the `creator_earnings` row.
- **0046** owns kind `to_points` (migrated cash returned to points).
- **0043** (this spec) reads all of these as owed rows. It writes only `payout` rows and its own
  tables.

## Requirements
1. **What a creator is owed for month M.** Owed(M) is the sum of the creator's `creator_earnings`
   rows (00014:209-211), minus `post_day` rows with `earn_day` on or after the first day of M+1.
   Those rows are estimates of a month not yet closed (Seq:2164). Every kind counts: `migration`,
   `month_close`, `adjustment`, `fraud_deduction`, `payout`, 0042's `hold_release`, 0044's
   `guarantee_topup` and 0046's `to_points`. Over-budget money is not in `creator_earnings` (0042), so it is never
   paid here.
2. **Migrated cash rule (0046, RM:245, Spec:247).** The deadline is the 0b launch Lao date + [6]
   months (Spec:421). After the deadline, the builder leaves the `migration` rows' amount out of
   Owed(M) for a creator in this case:
   - `creators.payout_ready_first_at` is null or on or after the deadline;
   - and no `to_points` row exists for the creator yet.
   That cash belongs to points now. The builder reads this under the `creators` row lock
   (`FOR UPDATE`, the row 0041's handler locks), so it cannot race 0046's return.
3. **Build** (`POST /api/v1/admin/payouts`, body `{"month": "YYYY-MM"}`). The checks run in this
   order, and each refusal writes nothing:
   1. `payout.all` off: 409 `PAYOUTS_PAUSED` (Spec:287, Seq:2245, Seq:2292).
   2. Month M has no row in `creator_month_closes` (0042): 409 `MONTH_NOT_CLOSED`. M is not the
      latest closed month: 409 `MONTH_NOT_LATEST` [proposal: Owed(M) of req. 1 then never meets a
      later month's `month_close` row; a late batch is built for the latest closed month].
   3. The Lao date is before the [21st] of M+1: 409 `PAYOUT_TOO_EARLY`. Disputes are open until
      the [20th] (Spec:246).
   Then, for every creator with rows, the builder locks the `creators` row (when it exists) and
   decides in this order. The first rule that matches leaves the creator out, with that reason
   (the build screen lists them):
   1. `open_line`: the creator is on an open line of another batch (req. 6).
   2. `not_payout_ready`: no `creators` row, or `payout_ready` is false (0041; Spec:247 identity
      check before the first payout).
   3. `held`: the creator has an open hold (req. 12).
   4. `nothing_owed`: Owed(M) after req. 2 is ≤ 0. A negative sum is fraud found later, taken from
      future earnings (Spec:250).
   5. `deleted_below_minimum`: the account deletion is final (req. 13) and Owed(M) <
      [20,000 LAK] (Spec:195, Spec:411).
   6. `below_minimum`: Owed(M) < [100,000 LAK] (Spec:248) and none of these applies:
      - (a) the oldest row since the creator's last `payout` row has a Lao month of M − 5 or
        earlier [proposal: six closed months M−5…M; the spec does not say where the 6 months
        start];
      - (b) the deletion is final and Owed(M) ≥ 20,000 [proposal: deletion is the last chance
        to pay];
      - (c) the creator already has a `payout` row in a batch for the same M [proposal: a late
        correction (intent 0045, SLA:266) completes that month's payment].
   7. Otherwise the creator gets a line: `gross_lak` = Owed(M), with the flags `paid_anyway`
      (6a), `deletion` (6b), `late` (6c) and `released_hold_id` (the last released hold, if
      any).
   No line at all: 409 `NOTHING_TO_PAY`. Otherwise the batch is stored `pending` with `line_count`
   and `total_lak` = the sum of `gross_lak`, in one transaction with its lines and an audit row
   `payout_batch.requested`. More than one batch per M is allowed: a late batch after the monthly
   one pays failed lines and late corrections.
4. **Bank account on the line.** For each line, the builder reads the verified payout account from
   identity (req. 15) before rule 7 adds the line. It stores `bank` and `account_last4` only. A
   creator whose lookup fails is left out with `no_bank_account`. Bank numbers and holder names
   are never stored in points [proposal: identity holds KYC data, encrypted (Spec:247)].
5. **Approve** (`POST /api/v1/admin/payouts/{id}/approve`, body `{"expected_total_lak": n}`). These
   steps run in one transaction:
   - Refusal order: `payout.all` off → 409 `PAYOUTS_PAUSED`; the caller is the requester → 403
     `SAME_APPROVER` (Spec:308, Dec:65); the batch is expired → 409 `PAYOUT_BATCH_EXPIRED`; the
     batch is not `pending` → 409 `ALREADY_DECIDED`; `expected_total_lak` ≠ `total_lak` → 409
     `BATCH_TOTAL_CHANGED`.
   - On success the batch becomes `approved`, `approved_total_lak` = `expected_total_lak`, and
     `decided_by` and `decided_at` are set. An audit row is written.
   The stored approved total is the number the approver saw (Spec:300).
6. **Lines are fixed.** No route changes a line's creator or amount after the build [proposal:
   answers Scout OPEN (8) "edit after approval"; to change a batch, withdraw or reject it and build
   again]. A creator has at most one `open` line across all batches (unique partial index). A
   rejected, withdrawn or expired batch sets its lines to `cancelled` in the same transaction.
7. **Reject and withdraw** (`POST /api/v1/admin/payouts/{id}/reject`, body `{"reason": "…"}`,
   reason ≥ 5 characters). A second person rejects (`rejected`). The requester rejecting their own
   batch withdraws it (`withdrawn`), as intent 0022 does. Neither moves money.
8. **Expiry.** A batch still `pending` [72 h] after `requested_at` is `expired`, `decided_by =
   'system'`, `decided_at = requested_at + 72 h` (Spec:447; same rule and same lazy store as
   intent 0022). Only a pending batch expires. An approved batch never expires.
9. **Export** (`GET /api/v1/admin/payouts/{id}/export.csv`). The batch must be `approved` or
   `closed`; otherwise 409 `BATCH_NOT_APPROVED`. `payout.all` off → 409 `PAYOUTS_PAUSED`. The
   server reads every line of the batch in one transaction. For each open line it reads the
   account number from identity. If the account's last 4 digits differ from the line's → 409
   `BANK_ACCOUNT_CHANGED` and no file [proposal: the approver approved that account]. Every export
   writes one `creator_payout_exports` row: `export_total_lak` (Σ `gross_lak` of every line of the
   batch, whatever its status), `file_net_lak` (Σ `net_lak` of the lines in the file), line count,
   SHA-256 of the file, who, when, `matched`. If `export_total_lak` ≠ `approved_total_lak`, the
   row is stored with `matched = false`, the answer is 409 `EXPORT_TOTAL_MISMATCH` with no file,
   and the monitor pages P1 (req. 11). The file holds only `open` lines, so a re-download after
   some transfers never pays a line twice.
10. **Record a transfer.**
    - Paid: `POST /api/v1/admin/payouts/{id}/lines/{user_id}/paid`, body `{"bank_reference": "…"}`
      (1–128 characters). The batch must be `approved` with a `matched` export; otherwise 409
      `EXPORT_REQUIRED` [proposal: money leaves only from a file the alert has checked]. The line
      must be `open`. A `paid` line with the same reference returns the original result (money
      rule 3); another reference is 409 `ALREADY_RECORDED`. One transaction does all of this:
      - lock the line (`FOR UPDATE`);
      - insert the `creator_earnings` row: `kind payout`, `amount_lak = −gross_lak`,
        `payout_batch_id` = batch id, `bank_reference`, `approval_id` = batch id (the approved
        batch), `created_by` = the recorder, key `payout:<batch>:<user>` (00014:250-255);
      - set the line `paid` with `payout_entry_id`;
      - write an audit row;
      - set the batch to `closed` when no open line is left.
      `payout.all` does not block a record [proposal: the money already left the bank; refusing
      the record would make the ledger wrong].
    - Failed: `POST …/lines/{user_id}/failed`, body `{"reason": "…"}`. The line becomes `failed`
      and no money row is written. The amount stays owed and the creator can join a later batch
      (Seq:2294).
11. **Monitor rule `payout_total_mismatch`, P1** (Spec:297). Every [5 min] (Spec:293) the monitor
    reads the view `v_payout_batch_mismatch` (req. 18). The alert opens for each batch the view
    lists. Fingerprint: batch id and problem. Playbook: runbook "payout_total_mismatch" in
    `ops/monitor.md`; its first action is `payout.all` off. The rule lands in `monitor.Rules` and
    in `ops/bands.yaml`, and the "Later" line `ops/monitor.md:47` loses "payout total mismatch".
12. **Holds** (`creator_payout_holds`). An open hold leaves the creator out of every batch:
    - `ban_cheating`, `ban_timed`, `ban_unknown`: written by the `user.banned` handler in the same
      transaction as `user_status` (system), as long as the user has a `creators` row or a
      `creator_earnings` row. A cheating or unknown ban sets `review_due_at` = ban time + [90 days]
      (Spec:194, Spec:415). A timed ban stores `ends_at` (Spec:198). `user.unbanned` releases every
      open ban hold of the user (system, outcome `released`).
    - `fraud_review`: placed by staff (`POST /api/v1/admin/payouts/holds`, body `{"user_id",
      "reason"}`; one person; it moves no money, like turning a switch off) (Spec:250).
    - Release (`POST /api/v1/admin/payouts/holds/{id}/release`, body `{"reason", "outcome"}`):
      - `released`: the creator can join the next batch. That line shows `released_hold_id`, so
        the second approver sees it.
      - `cancelled`: only with `request_id` of an approved 0045 creator cash request
        (`fraud_deduction`) for this creator. That approval is the confirmation (Spec:194).
    - Nothing happens by itself at day 90. The held list shows "review due" [proposal: money never
      moves without a person; open question 8].
    - The migration backfills a `ban_unknown` hold for every user with `user_status.banned = true`
      and `creator_earnings` rows.
13. **Final deletion** comes from `user.deleted` v1 (planned in `docs/events.md:401-411`,
    proposed here): `{user_id, version, deleted_at}`, sent by tripbuddy-backend when the [30-day]
    grace ends (Spec:195). Points stores it on `user_status` (new column `deleted_at`, same version
    guard). If another intent defines `user.deleted` first, this spec uses that definition.
14. **`user.banned` v1 gains two optional fields** (an addition, allowed in a version per
    `contracts/README.md:22`):
    - `ban_kind`: one of `cheating`, `timed`, `other`;
    - `ends_at`: RFC 3339; required when `ban_kind` is `timed`.
    Points accepts them before the backend sends them. Hold kinds: `cheating` → `ban_cheating`;
    `timed` → `ban_timed`; `other` or no field → `ban_unknown`, held like a cheating ban [proposal:
    the safe side, since no cash leaves].
15. **Identity lookup** (identity delivers): `GET /internal/v1/creators/{user_id}/payout-account`.
    It is signed with the internal HMAC recipe (`docs/events.md` §3, a new secret
    `IDENTITY_SECRET`) and returns `{bank, account_name, account_number, verified_at}`. It answers
    404 when no verified `creator_payout` account exists. Points calls it at build (req. 4) and at
    export (req. 9). The response is never logged.
16. **Kill switch `payout.all`** (`internal/killswitch/killswitch.go:23`) becomes live. It blocks
    build, approve and export (reqs. 3, 5, 9). Record, holds and reads keep working. The code PR
    changes `ops/kill-switches.md:19` to: "`payout.all` | **live** | creator payout batches:
    build, approve, export (intent 0043); recording a transfer already made still works". Spec §6
    names only creator payouts for this key (Spec:287). Vendor payouts get their own key when they
    ship.
17. **Permissions.** New `bp.payout` (TechStack:485 "later `bp.payout`") in
    `internal/auth/staff_guard.go`. Every payout route needs it. Approve and reject also need
    `bp.approve` and step-up [proposal: a points-only approver cannot release cash, and a payout
    clerk cannot approve]. Export needs step-up [proposal: the file holds bank account numbers].
    Writes count against the per-user staff write limit (intent 0021). `GET /api/v1/admin/me`
    lists `bp.payout` and the payout settings (minimum, deletion minimum, carry-over months, build
    day).
18. **View `v_payout_batch_mismatch`** (`batch_id`, `period_month`, `approved_total_lak`,
    `export_total_lak`, `recorded_total_lak`, `problem`). It lists a row for each of these:
    - `export_total`: an export row with `export_total_lak` ≠ the batch's `approved_total_lak`;
    - `recorded_total`: −sum of the batch's `payout` rows > `approved_total_lak`, or a `payout` row
      ≠ −`gross_lak` of its line;
    - `payout_without_batch`: a `payout` row whose `payout_batch_id` is not an approved or closed
      batch, or whose line is not `paid`.
    `points_app` (the monitor's role, `db/roles.sql:29`) gets SELECT on it, as on the other `v_*`
    views.
19. **Tax (#10, Dec:59).** Every line has `withholding_lak` (0 until Legal and Finance decide) and
    `net_lak = gross_lak − withholding_lak`. The `payout` row is −`gross_lak`. The file pays
    `net_lak` [proposal: the creator's owed sum drops by what they earned; the withheld part goes
    to the tax office outside this service].
20. **Screens** (points dashboard, `web/`; see Design).

## Design
- **Migration** (next free number when the code PR opens; never 00014). Tables:
  - `creator_payout_batches`: `id` uuid PK, `period_month` date (day 1), `status` in (`pending`,
    `approved`, `rejected`, `withdrawn`, `expired`, `closed`), `line_count` int > 0, `total_lak`
    bigint > 0, `approved_total_lak` bigint NULL, `requested_by`, `requested_at`, `decided_by`,
    `decided_at`, `decision_reason`, `closed_at`. CHECKs, as `issue_log` in 00024:
    - a second person for `approved` and `rejected`;
    - `withdrawn` only by the requester;
    - `expired` only by `system`;
    - `approved_total_lak` set iff the status is `approved` or `closed`, and equal to `total_lak`.
    A guard trigger allows only these transitions: pending → a decision, approved → closed. No
    DELETE, no TRUNCATE.
  - `creator_payout_lines`: PK (`batch_id`, `user_id`), `gross_lak` bigint > 0, `withholding_lak`
    bigint ≥ 0, `net_lak` (CHECK = gross − withholding, > 0), `bank`, `account_last4` (4 digits),
    `paid_anyway`, `deletion` and `late` (booleans), `released_hold_id` NULL, `status` in (`open`,
    `paid`, `failed`, `cancelled`), `payout_entry_id` bigint NULL REFERENCES `creator_earnings`
    (set iff `paid`), `bank_reference`, `failed_reason`, `recorded_by`, `recorded_at`. A unique
    partial index on (`user_id`) WHERE `status = 'open'`. The guard allows only open → paid,
    failed or cancelled, once.
  - `creator_payout_exports`: append-only (`money_append_only`, 00014:268). `id`, `batch_id`,
    `format` (`csv`), `line_count`, `export_total_lak`, `file_net_lak`, `file_sha256`, `matched`,
    `exported_by`, `exported_at`.
  - `creator_payout_holds`: `id` uuid, `user_id`, `kind` in (`ban_cheating`, `ban_timed`,
    `ban_unknown`, `fraud_review`), `reason`, `placed_by`, `placed_at`, `ends_at`, `review_due_at`,
    `released_by`, `released_at`, `release_reason`, `outcome` in (`released`, `cancelled`),
    `request_id` (uuid, set iff `cancelled`, REFERENCES `adjustment_requests`). One open ban hold
    per user (partial unique index). The guard allows a release once.
  - `user_status.deleted_at` timestamptz NULL (req. 13).
  - View `v_payout_batch_mismatch` (req. 18).
  - Grants: `points_admin` gets SELECT and INSERT on the four tables, and UPDATE on the decision
    and record columns. `points_app` gets SELECT and INSERT on `creator_payout_holds` and UPDATE on
    its release columns (ban handlers), plus SELECT on the view. `points_report` gets SELECT on all
    four.
- **Module `internal/payout`** (pure): Owed(M) rules and the decision table of req. 3, the batch
  state machine (`Batch.Approve`, `Reject`, `Expire`, `Close`), the hold kinds, and the CSV
  writer. `payout/handler` has the staff routes. `payout/pgrepo` (sqlc `payoutdb`,
  `db/queries/payout.sql`) writes `payout` rows in its own transaction. Edges in
  `internal/arch_test.go`: payout → audit, killswitch (port), earn (Lao date). The ban hold is
  written by the ledger's `user.banned` and `user.unbanned` handlers through a narrow port, so
  ledger → payout is one new edge, or the hold insert lives in `ledger/pgrepo` [tech lead picks].
- **Identity client** `internal/clients/identity` (req. 15), with config `IDENTITY_URL` and
  `IDENTITY_SECRET` (≥ 32 characters, distinct) in `LoadAdmin` and `LoadAPI`.
- **Staff routes** (`contracts/http/admin.openapi.json`, then `make openapi`):

  | Method and path | Permission | Answer |
  |---|---|---|
  | `GET /api/v1/admin/payouts/candidates?month=` | `bp.payout` | payable and left-out creators with reasons, totals, open disputes for M (0045, read-only warning) |
  | `POST /api/v1/admin/payouts` | `bp.payout` | 201 batch with lines |
  | `GET /api/v1/admin/payouts`, `GET /api/v1/admin/payouts/{id}` | `bp.payout` | batches; one batch with lines and exports |
  | `POST /api/v1/admin/payouts/{id}/approve`, `/reject` | `bp.payout` + `bp.approve`, step-up | batch |
  | `GET /api/v1/admin/payouts/{id}/export.csv` | `bp.payout`, step-up | file |
  | `POST /api/v1/admin/payouts/{id}/lines/{user_id}/paid`, `/failed` | `bp.payout` | line |
  | `GET /api/v1/admin/payouts/holds`, `POST /api/v1/admin/payouts/holds`, `POST /api/v1/admin/payouts/holds/{id}/release` | `bp.payout` | holds |

- **Export file** [proposal, open question 3]. UTF-8 CSV with a header row and LAK as integers.
  Columns: `batch_id`, `period_month` (YYYY-MM), `line_no`, `user_id`, `bank`, `account_name`,
  `account_number`, `gross_lak`, `withholding_lak`, `net_lak`, `transfer_note` (`TripBuddy
  creator YYYY-MM <batch short id>`). Open lines only, sorted by `user_id`. The bank pays the sum
  of `net_lak` (`file_net_lak`); `matched` compares `export_total_lak` with `approved_total_lak`
  (req. 9; the approver approved gross). File name: `payout-<YYYY-MM>-<batch short id>.csv`.
  BCEL One bulk upload is a later `format=bcel_one`
  from finance's template.
- **Audit** (`audit_log`, subject `payout_batch`, `payout_line`, `payout_hold`):
  `payout_batch.requested`, `.approved`, `.rejected`, `.withdrawn`, `.expired`, `.exported`;
  `payout_line.paid`, `.failed`; `payout_hold.placed`, `.released`. Each is written in the same
  transaction as the change.
- **Dashboard screens** (`web/src/features/payouts`, route `_staff/payouts`):
  1. **Build batch**: pick a closed month. It shows candidates (payable lines with flags; left-out
     creators by reason), the total, and the open-dispute count as a warning. **Build**.
  2. **Approve**: shown to a person other than the requester. Lines, flags, released holds, bank
     and last 4 digits, total. **Approve** sends the total shown. **Reject** needs a reason. The
     requester sees **Withdraw** and the text "payout batches need a second person".
  3. **Export**: download the file (step-up). It shows past exports and `matched`.
  4. **Record transfer**: per open line, a bank reference input and **Paid**, or **Failed** with a
     reason. Progress shows paid, failed and open counts.
  5. **Held list**: open holds by kind, ban end time, "review due" from `review_due_at`. **Place
     fraud hold** and **Release** (outcome `released`, or `cancelled` with the 0045 request).
- **Settings** (config, `LoadAdmin`): `PAYOUT_MINIMUM_LAK` [100000], `PAYOUT_DELETION_MINIMUM_LAK`
  [20000], `PAYOUT_CARRY_MONTHS` [6], `PAYOUT_BUILD_DAY` [21], `PAYOUT_BATCH_EXPIRY` [72h],
  `CREATOR_BAN_HOLD_DAYS` [90] (the last is also read by `cmd/api`).
- **Docs**: `docs/events.md` (`user.banned` fields, `user.deleted` planned),
  `ops/kill-switches.md:19` (req. 16), `ops/monitor.md` (rule, view, runbook), `ops/payout.md`
  (new finance runbook: build, approve, export, transfer, record, failed lines), and `AGENTS.md`
  (endpoints, env, `bp.payout`; needs `SDLC_TASK=config`).

## Money and security check
1. Append-only: `creator_earnings` (00014:285-292) and `creator_payout_exports` are append-only by
   trigger. Batches, lines and holds change only by guarded one-way transitions.
2. Never below 0: there is no balance column. Owed(M) ≤ 0 is never paid (req. 3.4). A payout row is
   exactly −`gross_lak` of an approved line, which was ≤ Owed(M) at build. A deduction approved
   after the build can leave the sum negative, and future earnings repay it (Spec:250).
3. Unique key: `payout:<batch>:<user>` (00014:254) and the unique open line per creator. A retried
   record returns the first result. A creator is never on two open lines, so never paid twice.
4. One transaction each for build, approve, expire, export row, record, and hold change, with the
   audit row.
5. Integer LAK (bigint). Lao dates for the build day and for months.
- Two people: approve refuses the requester (`SAME_APPROVER`), and the CHECK refuses it in the
  database too. The payout row needs the batch id as `approval_id` (00014:257).
- Who can act: staff with `bp.payout`. Approval also needs `bp.approve` and step-up (intent 0016).
  Ban holds come from tripbuddy-backend events (HMAC `EVENTS_SECRET`).
- Personal data: no bank numbers or names stored in points, and none in logs or audit rows.
  Export is step-up and audited with the file hash.

## Areas of concern
- Spec:247 says a monthly export is "of approved amounts", while Seq:2273 checks the total at
  export. This spec stores the approved total and compares at export and on the loop. Owner: tech
  lead.
- Decision #16 is open (Dec:65). If finance drops "always" for small batches, req. 5 changes.
  Owner: Finance.
- A cheating-ban hold past day 90 with no decision blocks cash indefinitely (req. 12). Owner:
  product owner + Legal.
- Identity has no `creator_payout` level or payout account today. Per the 0b research,
  tripbuddy-auth `internal/auth/kyc.go:51-212` has only `level_1` and `level_2`. Without req. 15
  no line can be built. Owner: identity lead.
- `ops/report.md:34` says `creator_earnings` lives in tripbuddy-backend. It is in this service
  (00014). The fix belongs to the report doc, outside this intent. Owner: tech lead.
- Tax: paying net with withholding 0 is a placeholder. The 0b go / no-go needs the 11.1 tax answer
  (RM:416). Owner: Legal + Finance.

## Open questions carried from intent.md
1. Permissions `bp.payout` plus `bp.approve` for approval (Finance + tech lead).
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
