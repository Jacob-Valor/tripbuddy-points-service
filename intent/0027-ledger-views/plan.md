# Plan: Ledger picture views (from spec.md 2026-12-04)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `db/migrations/00020_ledger_picture_views.sql` (new): the four views, down drops them.
- `db/roles.sql`: `SELECT` on the views to `points_report` and `points_admin`.
- `internal/ledger/pgrepo/e2e_test.go`: the views in `noAccessTables` (no `points_app` grant).
- `internal/report/pgrepo/views_test.go` (new, integration).
- Docs: `ops/report.md` (what Finance can read), `ARCHITECTURE.md` (report module owns the views),
  `docs/must-test.md`.

## Order of work
1. Migration and grants.
2. Integration tests on a known ledger, as `points_report` and `points_admin`.
3. Docs.

## Risks
- Migration number: 00019 is used by the open PR #37 (wallet migration). If #37 merges after this
  one, goose sees 00019 below an applied 00020; renumber #37 (or this one) before the second merge.
- The views and the report each define "given" and the debit lines in their own SQL;
  `TestLedgerPictureMatchesTheReport` ties them, so a new type or category breaks the test, not the
  numbers.
- Not taken: views granted to `points_app` (the monitor has no use for them and AGENTS.md limits it
  to its listed views); a spent estimate per sponsor (looks exact, is not); one row per user in the
  picture (the dashboard wants totals; per-user balances are the staff wallet route).

## Proof
- `internal/report/pgrepo`: `TestLedgerPictureViews` (every view's numbers on a known ledger of
  earns in four categories and one sponsor, a spend, a refund, an expiry, admin credit and debit, a
  take-back clamped with a write-off; 16:59 UTC vs 23:30 UTC on 30 Nov for the Lao month; the
  picture adds up; `points_admin` reads it), `TestLedgerPictureMatchesTheReport` (November and
  December equal `ReportMovement`).
- `internal/ledger/pgrepo`: `TestEveryTableHasRuntimeGrants` (no `points_app` grant on the views).
- `make check`.
