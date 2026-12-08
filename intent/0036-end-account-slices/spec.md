# Spec: End-account slices (from intent.md 2026-12-08)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6); intents 0028, 0030, 0033;
`option-c-design.md` §2, §5, §6, §8.

## Requirements
1. Slices: each of `end:redeemed`, `end:expired`, `end:taken_back`, `end:converted` has [16] rows
   in `account_slices` (slice 0–15, balance ≥ 0, the table of migration 00025). An end account's
   balance is the sum of its slices (the `account_balances` view already sums any account).
2. Seed: the migration fills the end slices from what `entry_moves` already holds: for each end
   account, (moves into it − moves out of it), spread like an approved credit (`ledger.Spread`:
   amount / 16 on every slice, the remainder one point each on the lowest slices). Deployed with
   `ledger.funder_shadow` off (req. 10), so no move lands during the migration.
3. Which end account: an entry's moves (intent 0033 req. 2) reach at most one end account: a debit
   ends in `debitEnd(type)` (spend → redeemed, expiry → expired, anything else → taken_back); a
   credit of type spend/refund, take_back or expiry comes from redeemed, taken_back or expired. The
   entry's end change is (sum of its moves into that account) − (sum of its moves out of it). Moves
   touching two end accounts in one entry are a bug: the write fails (rolled back), never guessed.
4. Home slice: the slice of an entry's end change is `HomeSlice(user_id)` (FNV-1a mod [16],
   `ledger.HomeSlice`). A user's end points therefore always sit in one slice; different users
   spread over the 16.
5. Credit (change > 0, e.g. a spend of 500 → `end:redeemed` +500): add it to the home slice.
   Never refused (no upper bound).
6. Debit (change < 0, e.g. a refund of a spend, a lifted take-back): take it from the home slice
   when that slice holds all of it; otherwise lock all 16 slices of the account in slice order and
   take `min(need, sum)` fullest first (`ledger.TakeSlices`); whatever the slices cannot give
   (points that reached the end before the shadow was on) is a gap row (`end_slice_gaps`: entry,
   account, missing). A slice never goes below 0 (M2), and A's amount is never refused or changed
   (intent 0028 req. 10).
7. When: only while `ledger.funder_shadow` is on, after the entry's moves are inserted, in the same
   transaction (one transaction per write). The moves already carry only what the funder accounts
   gave (a short funder debit has no move for the missing part, intent 0033 req. 2), so the end
   slice gets exactly what its moves say. Switch off: no slice read or written.
8. Idempotency: the end change is applied only when A inserted the entry (the shadow's existing
   rule); a retried `rule_key` moves no slice and writes no gap (rule 3). One gap row per entry at
   most (PK `entry_id`).
9. `cmd/reconcile`, on every run: for each end account, sum of its slices = moves into it − moves
   out of it + its gaps; otherwise log `end account mismatch` (account, slices, moves, gaps) and
   exit 1 (Playbooks §4.4), joined with the other checks (#57 runs every check and returns them
   together). Gaps of the last [24 h] are logged, not paged. Holds with the switch off too: nothing
   changes either side.
10. Operations: deploying the migration while the switch is on: off first, migrate and roll out,
    restart SQL, on (as 00023). The shadow restart (`ops/kill-switches.md`) also sets every end
    slice to 0 and clears `end_slice_gaps` in the same transaction that clears `funder_accounts` and
    `entry_moves`, so the identity of req. 9 restarts from zero.
11. The account check of intent 0030 (`v_account_mismatch`: slices = issue log − budget draws)
    keeps covering budgets and sponsor accounts only; end accounts are left out of it (they are not
    filled by the issue log).

## Design
- Migration (expected **00027**, after the open set 00022–00026; renumber if intent 0037's
  migration merges first) `db/migrations/00027_end_account_slices.sql`:
  - `INSERT INTO account_slices` 16 rows per `point_accounts` row of kind `end`, seeded per req. 2
    (`SELECT … FROM entry_moves` net per end account, same spread expression as 00025).
  - `end_slice_gaps (entry_id bigint PK REFERENCES point_entries, account_id text NOT NULL
    REFERENCES point_accounts CHECK (account_id ~ '^end:'), missing integer NOT NULL CHECK
    (missing > 0), created_at timestamptz NOT NULL DEFAULT now())`; index on `created_at`;
    append-only trigger for UPDATE, DELETE, TRUNCATE (same shape as `budget_draws`).
  - `CREATE OR REPLACE VIEW v_account_mismatch`: 00025's body with `WHERE account_id NOT LIKE 'end:%'`
    on the `held` side (req. 11). Whichever of 0036 / 0037 merges second keeps both changes.
  - View `v_end_account_mismatch (account_id, slices, moves_net, gaps)`: rows where
    `slices <> moves_net + gaps` (req. 9).
  - Down: drop the view and the gap table, delete the end slice rows, restore 00025's view.
- Grants (`db/roles.sql`): `points_app` SELECT, INSERT on `end_slice_gaps`, SELECT on
  `v_end_account_mismatch` (it already SELECTs and UPDATEs `account_slices`); `points_admin`
  SELECT, INSERT on `end_slice_gaps` (staff debits go to `end:taken_back` in the adjustment
  transaction; it already updates `account_slices`). No INSERT or DELETE on `account_slices` for a
  runtime role.
- Queries (`db/queries/ledger.sql` → `make sqlc`): `CreditEndSlice` (`UPDATE account_slices SET
  balance = balance + $amount WHERE account_id = $1 AND slice = $2`), `DebitEndSliceIfHeld` (same
  with `- $amount … AND balance >= $amount`, returns whether a row changed), `LockEndSlices`
  (`SELECT slice, balance … FOR UPDATE ORDER BY slice`), `DebitEndSlice`, `InsertEndSliceGap`,
  `EndAccountMismatches`, `EndSliceGaps(since)`.
- Ledger (pure): `EndChange(moves []EntryMove) (Account, int, error)` (req. 3) and
  `TakeEnd(balances [16]int, home, need int) (take [16]int, missing int)` (req. 6: home slice whole,
  else fullest first through `TakeSlices`, clamped). Shadow: `applyEndSlice` called by
  `applyShadow` right after `InsertEntryMoves`. Port: `FunderTx` gains `CreditEndSlice`,
  `DebitEndSliceIfHeld`, `LockEndSlices`, `DebitEndSlice`, `InsertEndSliceGap`; `Reader` gains
  `EndAccountMismatches`, `EndSliceGaps`; `reconcile.go` `EndMismatch`, `ReconcileEndAccounts`.
- Lock order (design §5): wallet → funder accounts → budget slice (TripBuddy earn only, #57) → end
  slice. An entry touches one end slice (or, on a rare short home slice, all 16 of one account in
  slice order), always last, so no cycle with earns, staff moves (which never lock end slices) or
  other users.
- No endpoint, event, env or kill-switch change.

## Money and security check
- 1 Append-only: `point_entries` and `entry_moves` untouched; `end_slice_gaps` append-only by
  trigger; slices are a balance cache of the moves, checked every night (req. 9).
- 2 Never below 0: CHECK ≥ 0 on every slice; debits conditional or clamped under `FOR UPDATE`; the
  remainder is a gap row, never a negative slice (test with random refunds against a seeded slice
  set).
- 3 Unique `rule_key`: slices move only when A inserted the entry; gap PK `entry_id`.
- 4 One transaction: entry, wallet, funder accounts, moves, budget slice, end slice, gap.
- 5 Integers: `integer` moves, `bigint` slices. 6 Lao day: not used (end slices have no day).
- Who triggers it: whoever writes ledger entries (signed events, staff adjustments, `cmd/expire`,
  the old-wallet import). Nobody writes end slices directly; the restart is a schema-owner step.

## Areas of concern
- Short home slice: the fallback locks all 16 slices of one end account until commit; other users'
  writes to that account wait (bounded by the pool's `lock_timeout`, then 503 `SERVICE_BUSY`, the
  relay retries). Only reversals out of an end account hit it, and only when the user's points came
  in before 00027 (seeded spread) or before the shadow went on. Owner: tech lead.
- Pre-shadow refunds and lifted bans produce gaps by design; Finance reads them as "points that
  finished before the shadow existed". Owner: Finance.
- `budget:create` (#53) vs `budget:content` (#57) for the same earn: not blocking here, blocking for
  M5. Owner: tech lead.
- The restart now resets three things; a partial manual restart fails reconcile (loud, not silent).
  Owner: service owner (runbook).

## Open questions carried from intent.md
Slice key (user, assumed); budget key for earns; deleted-post reversal target; end balances per
month; spend rule v1, sponsor take-backs not refunded, hard-stop budgets, 12 LAK (defaults).
