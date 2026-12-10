# Vendor payable (intent 0026)

What TripBuddy owes each vendor, in LAK, from the vouchers redeemed at its till (Spec §5.2,
Decisions #21). Never points: the points stay in the ledger; this is a money record beside it.

- **Owed:** one `owed` line per redeemed voucher (`vendor_payable_entries`, key `owed:<voucher id>`),
  its `tripbuddy_share_lak` copied at issue, in the Lao month of its `received_at`.
- **Paid / refunded:** one `paid` (−) or `refunded` (+) line per approved payment request (key
  `paid:<request id>` / `refunded:<request id>`), in the Lao month of the approval.
- **Disputed:** a mistake the vendor reported (`vendor_disputes`). With a voucher, its line is held
  from payment until the dispute is closed. No money moves.

Lines are append-only (database triggers); a request moves only from `pending` to its decision.

## The monthly calendar (Spec §5.2)

| Day of the next Lao month | What | Who |
|---|---|---|
| [3rd] | Statement ready: dashboard **Funds → Vendor payables → vendor → month**, *Download CSV* (`bp.report`) | Finance sends it to the vendor |
| by the [7th] | Vendor reports mistakes: *Record a mistake* (`bp.adjust`), with the voucher when it is about one line. Later ones are recorded as **late** | Finance |
| by the [10th] | Pay by bank transfer, then *Record a payment* with the bank reference (`bp.adjust`); a second person approves it (`bp.approve`, fresh sign-in) | Finance + a second approver |

The settings are in `GET /api/v1/admin/me` (`vendor_statement_ready_day`, `vendor_disputes_by_day`,
`vendor_pay_by_day`, `vendor_payment_expiry_hours`).

## Paying a statement

1. Open the statement. **Owed at the end** is what is still owed; **May be paid now** is that, for
   this and earlier months, minus lines held by open disputes. It must say *Adds up*. If it says
   *Does not add up*, or *N redeemed vouchers are not on the statement yet* after the 3rd, do not pay:
   see "When it fails".
2. Transfer the money from the bank. Record the payment with the exact amount and the bank's
   reference. Nothing is written yet.
3. A second person checks the bank statement and approves. Approval writes the `paid` line, the
   audit row and the decision in one transaction. The requester can never approve (403
   `SAME_APPROVER`, and a database CHECK); the requester's *Reject* withdraws it.
4. A request left pending [72 h] expires (`decided_by = system`); record it again.

Refusals: `STATEMENT_NOT_READY` (before the 3rd), `MONTH_NOT_FINISHED`, `INSUFFICIENT_BALANCE`
(more than may be paid now; at approval the request stays pending: someone paid meanwhile or a
dispute was opened), `PAYOUT_PAUSED` (the kill switch `payout.all` is off: no payment is recorded
or approved, a pending one stays pending; refunds still go through; `ops/kill-switches.md`).

**A transfer came back** (wrong account, rejected by the bank): record a request of kind
*Payment came back* (`refund`) for the amount; once approved, a `refunded` (+) line makes it owed
again. It may not exceed what was paid minus what already came back.

**Paid too much or to the wrong vendor:** there is no correction line yet (see "Not built"). Record
a dispute with the details and ask the tech lead; never edit rows.

## Disputes

- *Record a mistake* on the statement. With a voucher, the part of its share still unpaid is held:
  no payment can take it. Payments are not tied to lines; they settle the oldest months first, so a
  dispute on a line already paid holds 0 (or only what is left unpaid of its month) and never blocks
  the vendor's other lines. The held amount is fixed when the dispute is recorded. Without a
  voucher, it is a note on the statement (holds 0). One open dispute per voucher (409
  `DISPUTE_OPEN`).
- *Close dispute* with the resolution. One person is enough: nothing moves. The held line may be
  paid again.
- If the vendor is right that a line is wrong (for example the voucher was not used at their till),
  the line still counts as owed: correcting owed is not built (see below). Keep the dispute open so
  the line is never paid, and ask the tech lead.

## How owed lines are written

`cmd/payables` (CronJob `points-payables`, hourly at :15 Lao time, `k8s/{uat,prod}/manifests.yaml`)
posts a line for every redeemed voucher without one, in batches of `PAYABLES_BATCH` [1000]. Safe to run
at any time, twice or at the same time as another run: a line is keyed by its voucher. Every payment
request, approval and dispute also posts the vendor's missing lines first, in its own transaction.
When the voucher redeem (intent 0034) ships it will post the line in the redeem's transaction
(`payable/pgrepo.PostOwedForVoucher`).

```bash
# Deployed image (runtime role points_app)
docker run --rm -e DATABASE_URL="postgres://points_app:<password>@<host>:5432/points?sslmode=require" \
  --entrypoint /payables ghcr.io/paperplanehq/tripbuddy-points-service:<tag>
# From source
go run ./cmd/payables
```

It logs `owed_lines_posted`; exit 1 means the database refused (read the error line, run it again).

## Checks

- `cmd/reconcile` (daily, `ops/reconcile.md`): every owed line matches its redeemed voucher (vendor,
  share, Lao month), every approved request has exactly its line, no vendor balance is below 0, and
  no voucher redeemed more than [2 h] ago is still without its line. Exit 1 `vendor payable
  disagrees with the redeemed vouchers`.
- Monthly report (`ops/report.md`): `vendor_payables` lines (LAK only, points 0) and
  `check,vendor_unposted` (must be 0).

## When it fails

- **Reconcile: stale unposted vouchers.** `cmd/payables` has not run or fails: check the CronJob's
  last runs and its error line, run it by hand. It is safe.
- **Reconcile: owed or payment mismatches, negative vendors.** A line was written outside this code.
  Do not pay any vendor until it is explained. Page the tech lead (money bug, Playbooks §4.4).
- **Statement does not add up.** Same as a mismatch: do not pay, page the tech lead.

## Not built (intent 0026, spec "Areas of concern")

- Correcting what is owed after a dispute (a two-approver `adjusted` line): ask the tech lead.
- Sending statements to vendors (the CSV is downloaded and sent by Finance).
- Monitor alerts for an overdue statement (past the [10th] with something payable).
- The sponsor prepaid pool (Step 3; the sponsor statement and issue log are intents 0030 and 0033).
