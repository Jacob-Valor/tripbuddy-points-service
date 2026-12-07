# Spec: Ledger picture views (from intent.md 2026-12-04)
Status: draft. Skills applied: ledger-money-rules (read only: no write path).

## Requirements
1. One goose migration that creates four views and nothing else (no table, column, index or trigger).
2. Lao month = `date_trunc('month', created_at AT TIME ZONE 'Asia/Vientiane')::date`, the bounds of
   `earn.LaoMonthBounds` and the monthly report. 16:59 UTC on 30 Nov is November; 23:30 UTC on
   30 Nov is December.
3. Points given = `type = 'earn'` or `type = 'admin' AND amount > 0`: the report's `earned_*` lines
   (D.9a). Debits are shown positive.
4. `v_points_given_monthly`: `lao_month`, `category`, `funded_by`, `points_given`, `entries`.
5. `v_end_totals_monthly`: `lao_month`, `redeemed` (spend), `refunded`, `expired`, `taken_back`,
   `admin_debits`, `written_off` (`fraud_write_offs`); one row per month with any of them.
6. `v_sponsor_statement_monthly`: `lao_month`, `funded_by` (`sponsor:<id>`), `sponsor_id`,
   `points_given`, `points_taken_back` (take-backs whose reversed entry the sponsor paid, in the
   take-back's month). No spent column: not exact in A (D.9b).
7. `v_wallet_picture`: `kind`, `place`, `points`, all time: `budget` per category (not sponsor
   paid), `sponsor` per `funded_by`, `wallet`/`users` (sum of `wallets.balance`), `end`
   (`redeemed`, `expired`, `taken_back`, `admin_debits`), `returned`/`refunded`,
   `loss`/`written_off`. budget + sponsor + returned − end = wallet while `/reconcile` passes.
8. For any closed month, the views equal the report's movement for that month (study check S9).
9. `SELECT` on the four views for `points_report` and `points_admin`; none for `points_app`.

## Design
- Migration `db/migrations/00020_ledger_picture_views.sql` (00019 is taken by the open wallet
  migration PR #37). `v_sponsor_statement_monthly` and `v_wallet_picture` build on
  `v_points_given_monthly` and `v_end_totals_monthly`, so the given/end rules live in one place.
- Grants in `db/roles.sql`; `noAccessTables` lists the views for `TestEveryTableHasRuntimeGrants`.
- No endpoint, event, job or setting.

## Money and security check
No money rule is touched: nothing writes. Views run with the owner's rights, like 00006 and 00018;
the roles get `SELECT` on the views only. `points_app` (public API, monitor) cannot read them. The
views are aggregates and hold no user ids.

## Areas of concern
- Sponsor "spent" share (product owner): left out until `paid_split` (step 2).
- Cost: each view sums all rows on every read. Fine at launch volumes; step 2's month close is the
  fix the study names (S104).

## Open questions carried from intent.md
Both open questions of intent.md stand; the views follow the reading written there.
