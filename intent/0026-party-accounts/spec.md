# Spec: Vendor payable account (from intent.md 2026-12-03)
Status: draft. Skills applied: ledger-money-rules (Spec §5.2, §6, Appendix B.3, D.9), write-intent.

Scope: the **vendor payable** half of the intent only. The **sponsor prepaid pool** is Step 3 of
the roadmap and is partly built already: sponsor accounts, purchases and refunds with a second
approver are the issue log (intent 0030), the sponsor statement is intent 0033, campaigns intent
0037. It stays out of this branch; what is left of it (exact versus estimated funder split, Business
§7.4) waits for the owner + Finance decision carried below.

## Requirements
1. **A LAK account per vendor, never points.** `point_accounts` gets kind `vendor`, unit `lak`, id
   `vendor:{vendor_id}` (vendor id grammar `^[A-Za-z0-9_-]{1,64}$`, as the spend schema). A CHECK
   ties kind `vendor` to unit `lak` and every other kind to points. The account is added by the
   vendor's first owed line.
2. **Owed.** Each voucher with status `redeemed` makes one `owed` line: its `tripbuddy_share_lak`
   (copied at issue, Spec B.3), in the Lao month of its `received_at`, key `owed:{voucher id}`
   (UNIQUE: a voucher is owed once). Lines are integers (bigint LAK).
3. **Paid / refunded.** A payment request (`kind` `payment`: TripBuddy paid the vendor, with the
   bank reference) or a refund request (`kind` `refund`: a payment came back, so it is owed again)
   for a statement month. Nothing is written until a **second person** approves (Spec §6 "every
   vendor statement payment or refund"): approval writes one `paid` (−amount, key `paid:{request}`)
   or `refunded` (+amount, key `refunded:{request}`) line in the Lao month of the approval, with the
   decision and an audit row, in one transaction.
4. **Two-approver rules, as the issue log (intent 0030) and adjustments (intents 0007, 0022):**
   requester ≠ approver (403 `SAME_APPROVER`, plus a database CHECK); approve and reject need
   `bp.approve` and a fresh sign-in (`STEP_UP_MAX_AGE`); reject by the requester is a withdrawal;
   a request pending [72 h] expires (`decided_by = system`, 409 `VENDOR_PAYMENT_EXPIRED`), applied on
   reads and decisions; a retried approval returns the approved request and writes nothing again.
5. **Never pay more than is owed.** A payment for month M may take at most: owed lines up to M −
   everything paid + everything refunded − lines held by open disputes up to M (422
   `INSUFFICIENT_BALANCE`). A refund may give back at most paid − refunded. Checked when requested
   and again at approval under the vendor's lock (the request stays pending when refused).
   Amount 1 to [10,000,000,000] LAK; bank reference 1 to 128 characters; reason ≥ [5].
   **Kill switch `payout.all` [proposal]:** while it is off a payment is neither recorded nor
   approved (409 `PAYOUT_PAUSED`; a pending one stays pending and may expire); a retried approval of
   an approved payment and refunds still go through. Read before the transaction, like the ledger's
   switches. Not seeded: no row = on, so nothing changes until someone turns it off.
6. **Calendar (Spec §5.2):** a statement is for a finished Lao month (`MONTH_NOT_FINISHED`, served
   from 15 min after the month end); it is ready on the [3rd] of the next Lao month, mistakes by the
   [7th], paid by the [10th]. A payment request waits for the [3rd] (`STATEMENT_NOT_READY`); a
   refund only needs a finished month.
7. **Disputes:** a mistake the vendor reported, with a reason, for a finished month. With a
   `voucher_id` (an owed line of that vendor and month) the dispute **holds that line only**: the
   part of its share still unpaid when the dispute is opened (`held_lak`) is excluded from what may
   be paid until the dispute is closed. Payments are not tied to lines; they settle the oldest
   months first, so `held_lak` = min(share, what may still be paid up to the line's month, other
   holds excluded), never below 0. A dispute opened after its line was paid holds 0 (part paid:
   only the rest) and never blocks the vendor's other lines **[proposal]**; `held_lak` is fixed at
   opening (a later refund does not raise it). One open dispute per voucher
   (409 `DISPUTE_OPEN`). A dispute opened after the [7th] is recorded with `late = true`. Closing it
   needs a resolution and one person (no money moves).
8. **Statement** per vendor and Lao month: opening, owed (with the count of lines), paid, refunded,
   closing, difference (must be 0), held, payable now, unposted vouchers, the calendar dates and
   whether it is ready; its voucher lines (reward, received at, bill, face value, share, open
   dispute), its disputes and payments. JSON and CSV (`section,line,detail,lak`), like the monthly
   report.
9. **Posting owed lines** is idempotent and happens in three places: the hourly job `cmd/payables`
   (batches of `PAYABLES_BATCH` [1000]); every payment request, approval and dispute (the vendor's
   missing lines first, in the same transaction); and, once the redeem ships (intent 0034),
   `pgrepo.PostOwedForVoucher` inside the redeem's own transaction.
10. **Reconcile** (`cmd/reconcile`, every run): sum of owed lines = sum of redeemed vouchers' share,
    less those redeemed within the [2 h] posting window; each owed line equals its voucher (vendor,
    share, month); each approved request has exactly its line and no other request has one; no
    vendor balance below 0. Any failure exits 1.
11. **Monthly report (D.9):** `vendor_payables` lines (opening, owed, paid, refunded, closing,
    difference, held_in_dispute) and `check,vendor_unposted`, LAK only with points 0, using the
    existing columns: no breaking CSV change.
12. **Dashboard:** Funds → Vendor payables: vendor list, payments waiting for a second person,
    statement per month with CSV download, record a payment, approve / reject / withdraw, record and
    close disputes; English and Lao.

## Design
**Tables** (migrations 00058, 00059):
- `point_accounts`: CHECKs widened for `vendor:…` / kind `vendor`; new `point_accounts_vendor_lak`.
- `vendor_payment_requests` (uuid, kind, account_id, month (day 1), amount_lak, bank_reference,
  reason, requested_by, created_at, status, decided_by/at, decision_reason). CHECKs: second
  person, withdrawn by the requester, expired by `system`, decided ⇔ not pending. Guard trigger:
  only a pending row may change, and only its decision columns; no DELETE or TRUNCATE.
- `vendor_payable_entries` (bigserial, account_id, kind owed/paid/refunded, amount_lak, lao_month,
  idempotency_key UNIQUE, voucher_id UNIQUE → vouchers, request_id UNIQUE → requests, created_at).
  A shape CHECK fixes sign, reference and key per kind. Append-only (`money_append_only()`).
- `vendor_disputes` (uuid, account_id, month, voucher_id null → vouchers, held_lak ≥ 0, reason,
  opened_by/at, status open/closed, closed_by/at, resolution); one open dispute per voucher (partial
  unique index); guard trigger: only open → closed.

**Staff API** (`cmd/admin`, `contracts/http/admin.openapi.json`; every route also 401, 403, 429):

| Method and path | Permission | Answers |
|---|---|---|
| `GET /api/v1/admin/vendors` | `bp.read` | `Vendor[]` (balance, owed, paid, refunded, held, open disputes, pending payments) |
| `GET /api/v1/admin/vendors/{id}/statement?month=YYYY-MM` | `bp.read` | `VendorStatement`; 404 `NOT_FOUND`, 422 `VALIDATION_ERROR`, `MONTH_NOT_FINISHED` |
| `GET /api/v1/admin/vendors/{id}/statement.csv?month=` | `bp.report` | `text/csv` attachment |
| `GET /api/v1/admin/vendor-payments[?status&vendor_id&month&limit]`, `GET …/{id}` | `bp.read` | `VendorPaymentRequest[]` / one |
| `POST /api/v1/admin/vendor-payments` | `bp.adjust` | 201 pending request; 404, 409 `PAYOUT_PAUSED`, 422 `REASON_REQUIRED`, `VALIDATION_ERROR`, `MONTH_NOT_FINISHED`, `STATEMENT_NOT_READY`, `INSUFFICIENT_BALANCE` |
| `POST /api/v1/admin/vendor-payments/{id}/approve` (`{}`) | `bp.approve` + step-up | 200; 403 `SAME_APPROVER`, 409 `ALREADY_DECIDED`, `VENDOR_PAYMENT_EXPIRED`, `PAYOUT_PAUSED`, 422 `INSUFFICIENT_BALANCE` |
| `POST /api/v1/admin/vendor-payments/{id}/reject` (`{reason}`) | `bp.approve` + step-up | 200 rejected / withdrawn |
| `GET /api/v1/admin/vendor-disputes[?status&vendor_id&month&limit]` | `bp.read` | `VendorDispute[]` |
| `POST /api/v1/admin/vendor-disputes` (`{vendor_id, month, voucher_id?, reason}`) | `bp.adjust` | 201; 409 `DISPUTE_OPEN` |
| `POST /api/v1/admin/vendor-disputes/{id}/close` (`{reason}`) | `bp.adjust` | 200; 409 `DISPUTE_CLOSED` |

`/me` settings gain `vendor_statement_ready_day` [3], `vendor_disputes_by_day` [7],
`vendor_pay_by_day` [10], `vendor_payment_expiry_hours` [72].

**Jobs:** `cmd/payables` (CronJob `points-payables`, hourly at :15 Asia/Vientiane, role
`points_app`, env `DATABASE_URL`, `PAYABLES_BATCH`). `cmd/reconcile` gains the vendor check.
`cmd/report` gains the vendor lines.

**Hook for the redeem branch:** `payable/pgrepo.PostOwedForVoucher(ctx context.Context, tx pgx.Tx,
voucherID int64, now time.Time) (bool, error)`, called in the redeem transaction after the voucher
is set to `redeemed`; false when nothing was posted (already posted, not redeemed).

## Money and security check
- **Append-only:** entries refuse UPDATE/DELETE/TRUNCATE for every role, the owner included; a
  request or dispute row changes only from pending/open to its decision (guard triggers).
- **Never below 0:** a payment never exceeds what is owed less held lines; checked under a
  transaction-scoped advisory lock per vendor (`pg_advisory_xact_lock`), so concurrent approvals pay
  at most what is owed (integration test: four approvals of 8,000 against 20,000 pay two). Reconcile
  also fails on a negative vendor.
- **Unique key:** owed `owed:{voucher}`, paid/refunded `{kind}:{request}`, UNIQUE, plus UNIQUE
  voucher_id and request_id; a re-run of the job, a retried approval or the redeem hook writes
  nothing twice (`ON CONFLICT DO NOTHING` for owed lines; the status guard for requests).
- **One transaction per write:** request + audit; decision + line + audit; dispute + audit.
- **Integers:** bigint LAK only; no floats in Go, SQL or the dashboard (`formatLAK` refuses
  non-integers).
- **Lao time:** months are Lao months (`Asia/Vientiane`) in SQL and `earn.Lao` in Go.
- **Who:** `bp.adjust` requests payments and opens/closes disputes; `bp.approve` + fresh sign-in
  decides; the actor is always the token subject; every write has an audit row (`vendor_payment.*`,
  `vendor_dispute.*`). Grants: `points_admin` SELECT/INSERT/UPDATE on requests and disputes,
  SELECT/INSERT on entries; `points_app` SELECT/INSERT on entries and `point_accounts`, SELECT on
  requests (job, reconcile, redeem hook); `points_report` SELECT only.
- **E-money (Business §11.1):** the account is a LAK record of a debt; no one holds or moves points.

## Areas of concern
- **T9, vendor data owner — assumed, to confirm (tech lead + product, named person [to name]).**
  The docs' default: the backend owns vendors, points owns vouchers. This branch keeps no vendor
  master data: a vendor is the `vendor_id` copied onto its vouchers. Names, bank accounts and
  contacts stay in the backend.
- **A dispute holds only its own line — assumed, to confirm (Finance + owner).** The intent's open
  question; holding the whole statement would stop payment of undisputed lines.
- **Correcting what is owed is not built — assumed, to confirm (Finance + tech lead).** A dispute
  that ends with "the line was wrong" needs a two-approver `adjusted` line; until then the dispute
  stays open (the line is never paid) and the tech lead is asked (runbook).
- **Payment waits for the [3rd]; refund = a payment that came back; posting window [2 h];
  `PAYABLES_BATCH` [1000] — assumed, to confirm (Finance + tech lead).**
- **Paid lines count in the month of approval**, not the statement month they pay (a cash view,
  like the bank statement). Assumed, to confirm (Finance).
- **Late disputes are accepted** and marked `late`, not refused. Assumed, to confirm (Finance).
- **[proposal] A dispute holds only what is still unpaid of its line** (requirement 7, review of
  PR #88): payments settle the oldest months first. The conservative reading within a month: when
  part of a month is unpaid the disputed line counts as unpaid first. To confirm (Finance + owner).
- **[proposal] `payout.all` stops payments, not refunds** (requirement 5, review of PR #88): a refund
  records money that came back and pays nobody. It does not stop the bank transfer, which staff
  make by hand. To confirm (tech lead).
- The owed line is posted after the redeem, by a job, until the redeem branch (intent 0034) calls
  the hook; statements read after the [3rd] are whole as long as the job runs (reconcile pages
  otherwise).

## Open questions carried from intent.md
- T9 (vendor data owner): built on the default above; still open.
- Funder split for the sponsor pool: out of this branch (Step 3).
- Dispute holds the whole statement or its line: built as its line; to confirm.
- Statement in LAK only or with the voucher count per reward: LAK, with the voucher count and each
  voucher's reward id on its lines; a per-reward summary is not built.
