# Monthly points-outstanding report

`/report` (`cmd/report`) builds the finance report for one Lao month (Business §7.4, Spec Appendix
D.9) and stores it once in `report_runs`: the CSV, its sha256 and the closing balance. Finance
downloads it from the points dashboard (`GET /api/v1/admin/reports/{YYYY-MM}.csv`, permission
`bp.report`); the `X-Content-SHA256` header is the stored hash, so the file signed off is the file
the job made. A stored month is never rebuilt or changed (trigger on `report_runs`).

## Schedule

| What | Value |
|---|---|
| When | the 1st of each month, [02:00] Lao time (19:00 UTC on the last day), for the previous month; due to finance by the [5th] |
| Runs as | `points_report` (`REPORT_DATABASE_URL`): reads `point_entries`, `fraud_write_offs`, `wallets`, and for the vendor payable lines `vendor_payable_entries`, `vendor_disputes`, `vouchers`; appends `report_runs` |
| Month | previous Lao month; `REPORT_MONTH=YYYY-MM` for another finished month. A month that has not ended in Lao time is refused |
| Exit 1 | movement `difference` ≠ 0 (an entry type or category the report does not know), or the job could not run |

## What is in the CSV

`section,line,points,lak` (LAK at face value, [10] LAK a point):

- `movement`: opening, earned by category (daily, create, visit, play, admin credits), refunded,
  spent, taken back, admin debits, expired, closing, `difference` (must be 0).
- `written_off`: shortfalls never in a balance (Spec §3.1), beside the movement, not in it.
- `closing_split`: spendable and locked at the month end.
- `funded_by_estimate`: closing split by each funder's net credits (no batches, so an estimate).
- `value`: face value and expected cash cost (spend share [60%] × voucher mix [80%] × Tripbuddy
  share [100%] while Phase 1a runs; `report.Default`).
- `expiry`: points of users last active 9-12 months ago (as of the run) and points expired this month.
- `trend`: closing of this month and the two before. `growth_alert` (in the run and the list) is on
  when face value grew more than [20%] on the month before and is above [10 M LAK].
- `check`: `cache_difference` (wallet cache minus ledger, as of the run; must be 0).
- `vendor_payables` (intent 0026, LAK only, the points column 0; never added to points): opening,
  owed, paid (negative), refunded, closing, `difference` (must be 0) and `held_in_dispute` (lines held
  by open disputes, as of the run). `check,vendor_unposted`: LAK of vouchers redeemed in or before the
  month with no owed line yet (must be 0; `ops/vendor-payable.md`). Months reported before this
  change keep their stored CSV without these lines.

Creator cash owed is not in this report: it is the sum of `creator_earnings` in this service's
database (migration 00014; closed per month by `cmd/creatorclose`, `ops/creator-close.md`) and goes
on its own line in finance's sign-off sheet, never added to points.

## Ledger picture views

Between reports, Finance reads the ledger in three words (budget → point wallet → spent / expired /
taken back, "paid by") from four read-only views (migration 00020, intent 0027), as `points_report`
(`REPORT_DATABASE_URL`); the staff API's role `points_admin` reads them too. A month is the Lao
month of `created_at`, as in the report, so a closed month gives the CSV's movement lines.

| View | Columns | What it answers |
|---|---|---|
| `v_points_given_monthly` | `lao_month`, `category`, `funded_by`, `points_given`, `entries` | budget used: earns and admin credits per category and funder |
| `v_end_totals_monthly` | `lao_month`, `redeemed`, `refunded`, `expired`, `taken_back`, `admin_debits`, `written_off` | where points went (positive numbers); written off is the shortfall a wallet no longer held |
| `v_sponsor_statement_monthly` | `lao_month`, `funded_by`, `sponsor_id`, `points_given`, `points_taken_back` | points a sponsor paid for and the take-backs of them. No "spent" line: the ledger cannot say whose points a spend used (D.9b) |
| `v_wallet_picture` | `kind`, `place`, `points` | all time, one row per place: `budget` per category, `sponsor`, `wallet`/`users`, `end` lines, `returned`/`refunded`, `loss`/`written_off`. budget + sponsor + returned − end = wallet |

Example: `SELECT * FROM v_points_given_monthly WHERE lao_month = '2026-11-01' ORDER BY category, funded_by;`
If the picture does not add up, the wallet cache disagrees with the ledger: run `/reconcile`.

## Sponsor statements (intent 0033)

`GET /api/v1/admin/sponsors/{id}/statement?month=YYYY-MM` (permission `bp.report`; the points
dashboard's token, role `points_admin`) answers exactly what users did with one sponsor's points in a
finished Lao month: `opening_held`, `given`, `returned` (refunds and lifted take-backs back into
users), `redeemed`, `expired`, `taken_back`, `closing_held`, all integers, with
`closing_held = opening_held + given + returned − redeemed − expired − taken_back`. It reads the
funder-account moves (`entry_moves`, migration 00023), so unlike `v_sponsor_statement_monthly` it
has a redeemed line. A month is refused (`MONTH_NOT_FINISHED`) until 15 minutes after it ended in
Vientiane (1st of the next month, 00:15 Lao time): a move carries its entry's `created_at`, taken
before the commit, so a write in flight at midnight can still land in the month; once served, a
statement does not change. Same grace as the month close.

The moves are written only while `ledger.funder_shadow` is on: a statement is exact from the day it
went on, starts again after a shadow restart (`ops/kill-switches.md`), and is a shadow number until
reads move to option C. Fraud take-backs of sponsor points are not refunded to the sponsor (owner
default, intent 0033). If `/reconcile` reports `funder account moves mismatch` for a sponsor
funder, do not send that sponsor a statement until it is resolved.

## When it fails

1. `difference` ≠ 0: a new entry type or category is not in the movement lines. Do not sign off.
   Find it: `SELECT type, category, count(*), sum(amount) FROM point_entries WHERE created_at >= :t0
   AND created_at < :t1 GROUP BY 1, 2`, add the line to `internal/report` and `db/queries/report.sql`
   (intent + PR), then run the month (a failed month was still stored: ask the lead to decide whether
   to keep that row as the record of the failure or remove it as the schema owner, in writing).
2. `cache_difference` ≠ 0: the wallet cache disagrees with the ledger; run `/reconcile`
   (`ops/reconcile.md`) and page.
3. `growth_alert`: tell finance the same day (Business §7.4); not an incident.

## Commands

```bash
# Deployed image (Kubernetes CronJob in k8s/{uat,prod}/manifests.yaml)
docker run --rm -e REPORT_DATABASE_URL="postgres://points_report:<password>@<host>:5432/points?sslmode=require" \
  --entrypoint /report ghcr.io/paperplanehq/tripbuddy-points-service:<tag>
# Local compose stack
docker compose -f docker/compose.yaml run --rm --no-deps report            # previous month
docker compose -f docker/compose.yaml run --rm --no-deps -e REPORT_MONTH=2026-11 report
```

## Weekly farming report (Spec D.8)

Every Monday staff open dashboard → **Farming** (`GET /api/v1/admin/reports/farming[?week=YYYY-MM-DD]`,
permission `bp.report`, intent 0055) and review the users it lists (Spec §4.1, §6). Nothing is
stored or sent: the staff API (`points_admin`) reads `vouchers`, `vendor_staff` and the
`phone_id` / `device_id` of `point_entries` when the page asks.

| What | Value |
|---|---|
| Week | a Monday (Lao date); default the latest Monday on or before today. A Monday that has not started in Laos is refused (422 `WEEK_NOT_STARTED`), any other day 422 `VALIDATION_ERROR` |
| Window | the [60] Lao days before that Monday, by `received_at` of the redeemed voucher |
| Listed | users with ≥ [4] redeemed vouchers in the window and ≥ [50%] of them at one vendor: one row per such vendor (a 50/50 user appears twice) |
| Each row | redemptions at the vendor, the user's total, share (‰), whether the user is on that vendor's active staff list, and up to 20 linked accounts (same `phone_id` or `device_id` in the ledger), those on the vendor's staff list first |

What to do with a row: confirmed staff or family links are added to the vendor's staff list by
hand in tripbuddy-backend (Spec §4.1, MVP); a linked account already on the vendor's staff list is
the strongest sign. Repeated rows for one vendor, or a `vendor_spike` / `vendor_day_high` alert
for it: follow Playbooks §4.7 (`ops/monitor.md`). Automatic review starts with the vendor split (1b).
Linked accounts only show where tripbuddy-backend sent `phone_id` / `device_id` with its events.
