# Spec: Monthly report (from intent.md 2026-11-24)
Status: accepted. Skills applied: none.

## Requirements
1. Movement lines per D.9a add up: closing − (opening + lines) = `difference`; exit 1 when ≠ 0.
2. Closing split spendable/locked (D.9a), funder estimate (D.9b), cache check and expiry outlook (D.9c),
   value (face, expected cash cost), trend of 3 months, growth alert (> [20%] and > [10 M LAK]).
3. One run per Lao month, never overwritten or changed; a month that has not ended is refused.
4. Staff list and download need `bp.report`; download returns the stored bytes and their sha256.

## Design
`report_runs` (00009, update/delete trigger), role `points_report`, `db/queries/report.sql`,
`internal/report` (Build, Service.Monthly), `internal/report/pgstore`, `cmd/report`,
`GET /api/v1/admin/reports`, `GET /api/v1/admin/reports/{YYYY-MM}.csv`; runbook `ops/report.md`.

## Money and security check
Read-only on the ledger; `points_report` cannot write entries or wallets. CSV is served no-store.

## Areas of concern
A failed month is stored with its difference; removing it needs the schema owner (lead decides).

## Open questions carried from intent.md
Tripbuddy share after 1a.
