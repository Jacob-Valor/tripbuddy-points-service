# Spec: Entry moves and sponsor statements (from intent.md 2026-12-08)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6); intent 0028 spec and
`option-c-design.md` §5–§7.

## Requirements
PR-a, entry moves:
1. Table `entry_moves` (migration 00023): `entry_id` (FK `point_entries`), `seq` smallint ≥ 1,
   `from_account`, `to_account` (account keys of intent 0028), `funder` (`tripbuddy` or
   `sponsor:{sid}`), `amount` integer > 0, `rule_version` smallint NULL, `created_at` (the entry's);
   PK (`entry_id`, `seq`). CHECKs: from ≠ to (M3); never user → user (M8); exactly one side is a user
   account and its key ends in `:{funder}`; `rule_version` ∈ {1, 2} and set exactly on moves into
   `end:redeemed` (M11). UPDATE, DELETE and TRUNCATE are refused by a trigger (M1).
2. While `ledger.funder_shadow` is on, every funder-account change of the shadow (post earn, staff
   adjustment, `PostEntry`, old-wallet import) writes its moves in the same transaction, seq 1, 2, …:
   - opening (first touch with a balance): `budget:opening` → `user:{u}:tripbuddy`, the balance;
   - credit: `user:{u}:{funder}` receives from `sponsor:{sid}` (sponsor-funded earn or staff credit),
     `budget:{name}` (TripBuddy earn by `CategoryBudget`, shared with intent 0030: daily → habit,
     create → content, visit → visits, play → games; admin, i.e. staff credit or wallet import →
     `budget:system`),
     `end:redeemed` (refund, or a positive spend), `end:taken_back` (positive take-back, e.g. a lifted
     ban), `end:expired` (positive expiry);
   - debit: one move per funder account the debit took from (its Lao days added up), in draw order,
     to `end:redeemed` for a spend (stamped `rule_version` = [1] sponsor first), `end:expired` for an
     expiry, `end:taken_back` for a take-back, a staff debit or any other debit.
   A debit takes only what the funder accounts hold (intent 0028): the moves carry what was taken,
   the shortfall stays in `funder_shadow_gaps`. Example (design §6): Noy holds S_cola 20 + TripBuddy
   480, spends 500 → `user:noy:sponsor:s_cola → end:redeemed 20 v1`,
   `user:noy:tripbuddy → end:redeemed 480 v1`.
3. A retry (same `rule_key`) writes no move: the shadow runs only when A inserted the entry (rule 3).
   With the switch off no move is written and A behaves exactly as before.
4. A failing move write rolls back the whole entry (one transaction, rule 4). The moves never refuse
   or change A's amount; a user id with `:` is stored as is (readers take the user from the entry).
5. `cmd/reconcile`, while the switch is on: for every (user, funder) with funder accounts or moves,
   sum of the user's funder accounts for that funder = moves into `user:{u}:{funder}` − moves out;
   otherwise exit 1 with a `funder account moves mismatch` line (Playbooks §4.4). The Lao-day split
   inside one funder is not in the moves and not checked (the wallet check of intent 0028 stays).

PR-b, sponsor statements:
6. `GET /api/v1/admin/sponsors/{id}/statement?month=YYYY-MM`, staff token with `bp.report`, read
   limit as other staff reads. `{id}` is a sponsor id (`[A-Za-z0-9_-]{1,64}`), else 422
   `VALIDATION_ERROR`; `month` required `YYYY-MM`, else 422. A month is refused until [15 min] after
   it ended in Lao time (now < first instant of the next Lao month + 15 min) → 422
   `MONTH_NOT_FINISHED` (as `cmd/report` refuses an unfinished month; the grace is the month close's,
   because a move carries its entry's `created_at`, taken before the commit).
7. Numbers, all integers, from `entry_moves` with `funder = sponsor:{id}` and the Lao month
   [start, end) on `created_at` (UTC bounds of Asia/Vientiane midnights, `earn.LaoMonthBounds`):
   `opening_held` (moves in − out before start), `given` (from `sponsor:{id}` into users),
   `returned` (from an end account back into users: refunds, lifted take-backs), `redeemed`,
   `expired`, `taken_back` (into each end), `closing_held` (moves in − out before end).
   `closing_held = opening_held + given + returned − redeemed − expired − taken_back` always.
   `closing_held` is the sum of the users' `sponsor:{id}` funder accounts as of the month end, rebuilt
   from the moves (exact while the moves agree with the accounts, which reconcile checks).
8. Response `data`: `sponsor_id`, `month`, `from`, `to` (UTC instants with offset), the seven numbers.
   A sponsor with no moves is all zeros (200), not 404: Finance asks for a month, not a row.

## Design
- Migration 00023 `entry_moves` (+ index `(funder, created_at)` including amount and both accounts
  for statements, append-only
  trigger function `entry_moves_append_only`). Grants: `points_app` and `points_admin` SELECT, INSERT
  (both post entries; reconcile runs as `points_app`; the statement route runs in `cmd/admin` as
  `points_admin`).
- Ledger (PR-a): `EntryMove` and `FunderTx.InsertEntryMoves` (`shadow.go`); `applyShadow` builds the
  moves (`creditSource`, `debitEnd`, `debitMoves`, `OpeningBudget`). `Reader.MoveMismatches`,
  `MoveMismatch`, `FunderSummary.MoveMismatches` (`reconcile.go`). Queries `InsertEntryMove`,
  `MoveMismatches` in `db/queries/ledger.sql`.
- Report (PR-b): `report.Statement`, port `report.StatementStore`, service `report.Statements`
  (`Sponsor`); `report/pgrepo` query `SponsorMoves` in `db/queries/report.sql`; `report/handler`
  `Staff.SponsorStatement`; route in `internal/server/staff` behind `bp.report`;
  `contracts/http/admin.openapi.json` → `make openapi`, web types regenerated.
- No new env, no new kill-switch key, no event change.

## Money and security check
- Rule 1 append-only: `entry_moves` trigger refuses UPDATE, DELETE, TRUNCATE; runtime roles have only
  SELECT, INSERT. The shadow restart (`ops/kill-switches.md`) is a schema-owner step that clears
  `funder_accounts` and `entry_moves` together (shadow data only).
- Rule 2 never below 0: moves follow the funder-account draws, which clamp at what exists; amount > 0.
- Rule 3 unique `rule_key`: moves are written only when the entry was inserted; PK (entry, seq).
- Rule 4 one transaction: same transaction as A's entry, wallet and funder accounts.
- Rule 5 integers: `integer` amounts; statement sums as bigint.
- Rule 6 Lao day/month: statements use `earn.LaoMonthBounds` over UTC `created_at`.
- Who: whoever writes entries today (signed events, staff adjustments, wallet import); statements:
  staff with `bp.report` (read-only, logged by the request log).

## Areas of concern
- Opening balance comes from `budget:opening`, not a category budget: the pre-shadow categories are
  not recoverable from a balance. Owner: Finance.
- Statement history starts when the switch went on and restarts if the shadow is cleared. Owner:
  service owner (runbook) and Finance.
- Sponsor take-backs are not refunded to the sponsor (default); taken-back sponsor points end in
  `end:taken_back` and show on the statement. Owner: Finance.

## Open questions carried from intent.md
Settlement model; spend-rule default (v1 stamped until decided); sponsor take-back refunds (default
no); empty budget hard stop (default); opening budget; 0026 LAK pool relation.
