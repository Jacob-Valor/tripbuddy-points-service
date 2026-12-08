# Spec: Month close and earn trail (from intent.md 2026-12-08)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6).

## Requirements
1. Table `period_closes` (`month` first day of the Lao month, `account`, `closing` bigint, `sha256`
   lower-case hex, `closed_at`); PK (month, account); append-only (trigger refuses UPDATE, DELETE,
   TRUNCATE); `closing ≥ 0` except `entries:*` lines.
2. `cmd/close` closes the previous Lao month (`CLOSE_MONTH=YYYY-MM` for another). A month is refused
   until [15 min] after it ends in Lao time (an entry's `created_at` is taken before its commit).
3. Lines, all from entries with `created_at` before the month end (recomputable forever):
   `entries:<type>` = sum of amount per type since the start; `wallets:total` = their sum;
   `users:<funder>` = what every user's credits still hold per funder after the earn trail replay
   (rule v1). The `users:*` lines must add up to `wallets:total`, else exit 1 and nothing is stored.
4. Chain: rows ordered by month, then account by bytes; row hash = sha256 hex of
   `<prev> <YYYY-MM> <account> <closing>\n`, prev = the row before (64 zeros for the first ever).
   Months close in order with no gap: once any month is stored, only the month after the last
   closed one may be closed (else `ErrCloseOrder`, naming the next month); before appending, every
   stored row is re-chained and any break is `ErrCloseMismatch`. A missed month is closed by hand
   (`CLOSE_MONTH`), then the ones after it.
5. Idempotent: a month already closed is verified (chain + recomputed lines), never rewritten.
   `CLOSE_VERIFY=true` only verifies (a month not closed is an error). Any difference: exit 1 (P1).
6. Earn trail: `RuleVersion.EarnTrail(entries)` takes one user's entries in write order (id, type,
   amount, funded_by, Lao day, spendable_after, created_at) and returns, per debit, the credit
   entries that paid it and how much; what each credit still holds; and any part no credit held
   (`Short`). Order = the shadow's (intent 0028): a spend takes spendable points in v's order (v1
   sponsor first, v2 oldest day first), all points in v's order when the spendable ones fall short;
   other debits take their own funder first (`TakeFirst`); within one funder and day the oldest
   entry first. A positive entry (earn, refund, admin credit) is a new credit of its own funder and
   day. No endpoint.

## Design
- Pure, `internal/ledger`: `trail.go` (`TrailEntry`, `TrailLink`, `TrailLot`, `Trail`, `EarnTrail`),
  `close.go` (`Closer`, `Close`, `Verify`, `Lines`, `ChainHash`, `GenesisHash`, `CloseGrace`;
  ports `CloseStore`, `CloseSource`, `CloseTx`). `spendrule.go`: `Order`'s comparison and
  `TakeFirst`'s order become `compare` / `takeOrder`, shared with the trail (same behaviour).
- Adapter: `internal/ledger/pgrepo/close.go` on `Repo` (`InCloseSnapshot`: one read-only REPEATABLE
  READ transaction; `InCloseTx`: transaction-scoped advisory lock, so two runs never chain from the
  same tail). Queries in `db/queries/ledger.sql`: `CloseEntryTotals`, `CloseUsersAfter` (users by
  `wallets`, pages of [500]), `CloseTrailEntries`, `LockPeriodCloses`, `PeriodCloses`,
  `InsertPeriodClose`.
- Migration 00026 `period_closes`. Role: `points_report` (already Finance's read role on
  `point_entries`, `wallets`) gets SELECT, INSERT on `period_closes`; no other role is granted
  (`noAccessTables` for points_app). No new role: a new login secret for one table buys nothing.
- `cmd/close` (wiring), `config.LoadClose` (`REPORT_DATABASE_URL`, `CLOSE_MONTH`, `CLOSE_VERIFY`,
  `LOG_LEVEL`), pool profile `pgutil.Report`. Image `/close`; CronJob `points-close` 02:30 Lao time
  on the 1st (uat; the lead adds it to prod after UAT runs a close); compose `close` (profile tools). Runbook `ops/close.md`.
- No endpoint, event, contract or kill switch (read-only on the ledger).

## Money and security check
- Rule 1 append-only: `period_closes` trigger; `points_report` has no UPDATE/DELETE. The ledger is
  only read. 2 never below 0: CHECK on every account line; the trail never takes more than a credit
  holds (`Short` instead). 3 unique key: PK (month, account); a re-run verifies. 4 one transaction:
  all rows of a month in one transaction under the close lock. 5 integers: bigint. 6 Lao month:
  `earn.LaoMonthBounds`, stored UTC.
- Who triggers it: the CronJob or an operator with the `points_report` secret. Logged: month, rows,
  last hash, already closed; on exit 1 the error names each differing row.

## Areas of concern
- The `users:*` lines are the replay of A's entries with the shadow's rules, not a read of
  `funder_accounts` (which holds today, not the month end). They match the shadow while every
  pre-shadow point is TripBuddy-funded (true today); the shadow keeps one lock per day, the trail one
  per entry (the trail is exact). Owner: tech lead.
- Whole-ledger replay every month; memory is one page of users. Owner: tech lead.
- An entry inserted later with a `created_at` inside a closed month fails verify (by design: it is a
  back-dated write). Owner: service owner.

## Open questions carried from intent.md
Spend-rule default; empty budget; sponsor take-back refunds; who keeps the signed-off hash; replay
cost.
