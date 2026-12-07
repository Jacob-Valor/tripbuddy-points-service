# Spec: Old wallet migration (×10) (from intent.md 2026-12-01)
Status: draft. Skills applied: ledger-money-rules.

## Requirements
1. **Input** (Spec B.0 "Where"): a CSV exported on a backend read replica, header exactly
   `user_id,old_balance,creator_points,creator_lak` (old points; creator points = sum of
   `delta_points` of `SCAN_CREATOR_SHARE` and `GO_WITH_BONUS`; creator LAK = sum of their
   `lak_value`). The export SQL ships in `ops/wallet-migration.md`; Spec D.6 runs first; an empty
   `buddy_point_transactions` skips the import (B.0 step 0).
2. **Strict file:** integers only (base 10, int64), `user_id` 1–[128] bytes, no surrounding spaces,
   unique; `old_balance`, `creator_points`, `creator_lak` ≥ 0; `old_balance` and `creator_points` ≤
   int4 max; new points ≤ int4 max (the ledger amount). Any bad row refuses the whole file before
   anything is read from or written to the database; the error lists the lines (first [20]).
3. **Per user** (B.0 steps 2–3): `new_points = (old_balance − creator_points) × 10`; when negative,
   no entry and `shortfall = creator_points − old_balance` (old points); creator cash =
   `creator_lak − shortfall × 100` LAK, one `creator_earnings` row (`kind = 'migration'`, key
   `migration:<user_id>`, `created_by = migration`, a fixed reason) when > 0, none otherwise.
4. **Entry** (B.0 step 2, B.1): `earn`, category `admin`, source `migration`, `source_id` = user,
   `funded_by = tripbuddy`, `rule_key` `migration:{user_id}:earn:{user_id}:1`, reason
   `migration_x10`, `action_day` = Lao day of the run, no `spendable_after` (B.1: locks are for posts,
   reviews and refunds only), not counted toward the daily limit (category `admin` is not in
   `earn.Default.CountingCategories`), activity (`last_activity_at` = run time, B.2).
5. **Record:** `wallet_migrations`, one row per user (inputs, new points, shortfall, cash carried,
   entry id, creator row id, `migrated_at`), in the same transaction as the wallet lock, entry,
   creator row and wallet update. Append-only; `points_app` gets `SELECT, INSERT` only.
6. **Re-run:** a user stored with the same inputs is skipped (already applied); with other inputs,
   or stored but missing from the file, the run is refused before writing. A migration key that
   exists without a record is refused (rule 3: "already applied" only when the record says so).
7. **Checks** (B.0 step 4 (a)(b)(c)) for every user, on the computed values before writing and on
   the database after writing (entry sum by source `migration`, creator rows of kind `migration`,
   recorded shortfall). Dry run is the default; `-apply` writes. Any failure → exit 1, nothing more
   written.
8. **Summary:** users, old points, new points, creator points, creator LAK, cash carried, shortfall
   users and points, users whose cash was used up and that LAK, and `lak_value − 100 × creator
   points` (finance). User ids are logged only on a failing user (as `/reconcile` does).
9. **Monitor** (Spec §6 "excluding source_type `migration`"): `v_earn_entries` leaves out migration
   entries.

## Design
- Command `cmd/import-wallets` (`/import-wallets` in the image), flags `-file <path | ->` and
  `-apply`, env `DATABASE_URL` (role `points_app`), pool profile `pgutil.ImportWallets` (1
  connection). Not `cmd/migrate`: that runs as the schema owner and only applies goose migrations;
  money writes stay on the restricted runtime role.
- `internal/ledger`: `PlanMigration`, `CheckMigration`, `SumMigrations`, `ParseOldWallets`;
  `Migrator.Check` and `Migrator.Apply` over the `MigrationRepo` / `MigrationTx` ports (the
  `AdjustmentTx` writes plus record and creator row).
- `internal/ledger/pgrepo`: `InMigrationTx`, `WalletMigrations`; queries in `db/queries/ledger.sql`.
- Migration `00019_wallet_migration.sql`: table `wallet_migrations` with CHECKs repeating B.0, a
  guard trigger tying `entry_id` / `creator_earning_id` to the user's own migration entry and row,
  append-only triggers; `CREATE OR REPLACE VIEW v_earn_entries` with `source_type <> 'migration'`.
- `v_earn_entries` readers: `MonitorEarnBetween` (`points_spike`, `points_day_high`: must exclude),
  `MonitorCappedUserDays` (`cap_streak`: counting categories only, never `admin`, so no change) and
  the `ops/monitor.md` first-step queries (on-call looking at real earning: exclusion is right). The
  report and reconcile read `point_entries` directly and keep migration rows.
- Grants: `GRANT SELECT, INSERT ON wallet_migrations TO points_app`; entries, wallets and
  `creator_earnings` inserts are already granted.
- No endpoint, event, contract or setting change. The feed carries the entries as `points.earned`
  with `source_type = migration`.

## Money and security check
1. Append-only: entry, creator row and record are inserts; record and creator table reject UPDATE,
   DELETE, TRUNCATE. 2. Never below 0: credits only (`new_points ≥ 0`). 3. `rule_key`
   `migration:{u}:earn:{u}:1` unique; conflict → look up the record (same → already applied, other →
   refuse, none → refuse). 4. One transaction per user. 5. Integers (int64 inputs, int4 cap,
   checked totals). 6. `action_day` = Lao day; created_at UTC. 9. Activity set. Who: an operator with
   the `points_app` URL; the CSV holds internal user ids and balances, kept in the finance share.

## Areas of concern
- Decision #13 open (Finance): the arithmetic is B.0's; finance signs off before `-apply`.
- T6 open (tech lead): CSV import instead of signed events.
- The feed sends one `points.earned` per migrated user; the backend's consumer must not push a
  "you earned" notification for `source_type = migration` (backend lane).
- `creator_earnings` has no owning module yet; the ledger writes only the `migration` rows
  (ARCHITECTURE.md "Joins across modules").

## Open questions carried from intent.md
Decision #13 (finance), T6 (tech lead), D.6 on production (ops), B.0 step 5 and read-only old
tables (backend lane).
