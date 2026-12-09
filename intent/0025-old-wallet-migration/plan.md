# Plan: Old wallet migration (×10) (from spec.md 2026-12-01)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `db/migrations/00019_wallet_migration.sql` (new): `wallet_migrations` (CHECKs repeat B.0; guard
  trigger checks the entry and creator row it names; append-only via `money_append_only`),
  `v_earn_entries` without `source_type = 'migration'`; down restores the 00006 view.
- `db/queries/ledger.sql`: `GetWalletMigrationInputs`, `InsertMigrationCreatorEarning`,
  `InsertWalletMigration`, `WalletMigrationStates` → `make sqlc` (every package's `models.go` gains
  the table's struct).
- `db/roles.sql`: `SELECT, INSERT ON wallet_migrations TO points_app`.
- `internal/ledger/migration.go` (new): constants, `OldWallet`, `WalletMigration`,
  `MigrationRuleKey`, `PlanMigration`, `CheckMigration`, `MigrationTotals` / `SumMigrations`, ports
  `MigrationRepo` / `MigrationTx`, `MigrationRecord`, `MigrationState`, `Migrator` (`Check`,
  `Apply`), `ErrMigrationMismatch`. `migration_csv.go` (new): `ParseOldWallets`.
- `internal/ledger/pgrepo/migration.go` (new): `InMigrationTx`, `WalletMigrations`, the three
  `txRepo` methods.
- `internal/platform/config/migrate.go` (`LoadImportWallets`), `internal/platform/pgutil/pgutil.go`
  (`ImportWallets` profile).
- `cmd/import-wallets/main.go` (new); `Dockerfile` (eighth binary, `/import-wallets`).
- Tests: `internal/ledger/migration_test.go` (unit, `memMigrations` fake),
  `internal/ledger/pgrepo/migration_test.go` (Postgres), `db/wallet_migration_test.go`,
  `cmd/import-wallets/main_test.go`, `internal/platform/pgutil/pgutil_test.go` (profile list).
- Docs: `ops/wallet-migration.md` (new runbook), `ops/monitor.md` (view row), `docs/must-test.md`,
  `README.md`, `ARCHITECTURE.md`; this folder.

## Order of work
1. Migration, queries, `make sqlc`, grants.
2. Pure rules: plan, checks, totals, CSV; then `Migrator` on the ports.
3. Adapter; config and pool profile; command.
4. Tests (unit, schema, Postgres, command as `points_app`).
5. Runbook and docs.

## Risks
- Riskiest step: `Migrator.Apply`'s conflict handling. Order in the transaction: wallet lock (only
  when there are points), record lookup, entry, creator row, record, wallet update. A unique conflict
  re-reads the record: same values → roll back and report already applied; other values → refuse;
  no record → refuse. `TestWalletMigrationConcurrentRuns` runs 8 at once per user.
- The after-writing check runs once over all users, not per user: the record's CHECKs and guard make
  a wrong record impossible to commit, so a per-user re-read would only repeat them.
- No Makefile target: other one-off and job binaries (`reconcile`, `retention`) have none.
- No `wallet_migrations` grant to `points_report` or `points_admin` (not needed; finance gets the log
  totals). Add one when a report reads it.
- Not taken: signed `migration` events (needs the backend outbox, T6, and an endpoint that could pay
  anyone); `cmd/migrate` step (schema-owner role writing money); reading the backend database
  directly (forbidden).
- Values above int4 in the file are refused, not split into several entries.
- Follow-up fix (intent 0028 landed after this plan): `Migrator.Apply` now moves the user's funder
  accounts with `applyShadow` after the wallet update, in the same transaction. Before, an import
  run with `ledger.funder_shadow` on left users who already had funder accounts short by the
  migrated points, so `cmd/reconcile` paged a money bug. With the switch off nothing changes.
- Follow-up fix: `Migrator.Check` takes a user off the stored list before the computed check, so a
  user in the file that fails it is reported once, not also as "migrated, but not in this file".

## Proof
- `internal/ledger`: `TestPlanMigration`, `TestCheckMigrationCatchesWrongValues`,
  `TestParseOldWallets`, `TestSumMigrations`, `TestMigratorApply`, `TestMigratorApplyNothingToCarry`,
  `TestMigratorApplyRollsBack`, `TestMigratorApplyExistingKeys`, `TestMigratorCheck`,
  `TestMigratorApplyMovesFunderAccounts`.
- `internal/ledger/pgrepo` (Postgres): `TestWalletMigrationApply`,
  `TestWalletMigrationFailureRollsBackUser`, `TestWalletMigrationConcurrentRuns`,
  `TestWalletMigrationRuleKeyTaken`, plus `TestEveryTableHasRuntimeGrants`,
  `TestMigrationsDownAndUpAgain`.
- `db`: `TestWalletMigrationRules`, `TestWalletMigrationGrants`.
- `cmd/import-wallets`: `TestImportWallets`, `TestUsageErrors`.
- `make sqlc`, `go build ./...`, `go vet ./...`, `make lint`, scoped `go test -count=1`.
