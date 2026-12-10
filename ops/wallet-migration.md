# Old wallet migration (one-off)

`/import-wallets` (`cmd/import-wallets`, intent 0025) carries the old backend points
(`buddy_point_wallets` / `buddy_point_transactions`, 1 point = 100 LAK) into this service's ledger
(1 Buddy Point = 10 LAK), as Spec Appendix B.0 describes (`docs/spec-source.md`). The points service
never connects to the backend database: the backend data comes in as a CSV exported on a **read
replica**.

Per user (B.0 steps 2–3):

| What | Value |
|---|---|
| Ledger entry | `(old_balance − creator_points) × 10` points: type `earn`, category `admin`, source `migration`, `source_id` = user, `funded_by = tripbuddy`, `rule_key` `migration:{user_id}:earn:{user_id}:1`, reason `migration_x10`, `action_day` = Lao day of the run. Not locked, not counted toward the daily limit (category `admin`), counts as activity (`last_activity_at` = run time, so the [12]-month expiry starts then) |
| Shortfall | when creator points are above the old balance: no entry (an amount is never 0), `shortfall = creator_points − old_balance` old points recorded |
| Creator cash | `creator_lak − shortfall × 100` LAK as one `creator_earnings` row (`kind = 'migration'`, key `migration:{user_id}`, `created_by = migration`) when above 0; none otherwise (recorded) |
| Record | one `wallet_migrations` row (inputs, new points, shortfall, cash carried, entry and creator row ids, `migrated_at`), append-only |

Each user is one transaction (wallet lock, entry, creator row, record, wallet update). A re-run skips
users already migrated with the same values and refuses the run when any user's values differ.
`v_earn_entries` leaves out `source_type = 'migration'` (Spec §6), so the import never pages
`points_spike` or `points_day_high`.
The creator cash is paid by the creator payout once the creator qualifies (intent 0043), or goes back
to points after the deadline: [migrated-cash.md](migrated-cash.md) (intent 0046).

## Steps

### 0. Run Spec D.6 first

On the backend read replica (never the primary), Spec Appendix D.6 "Old points by reason". If
`buddy_point_transactions` is empty, **stop here**: there is nothing to migrate; the backend only
sets `points_per_lak = 0.1` (B.0 step 0, backend lane). Keep the D.6 output for finance.

### 1. Freeze and back up

- The backend must no longer write `buddy_point_*` (`go_with` and `restaurant_qr` stay parked; the
  old tables go read-only, backend lane). Export only after that, or a later write is lost.
- Back up the points database (Decisions T32) and note the backup id in the release PR.
- `make migrate` + `go run ./cmd/migrate roles` (or `/migrate up` and `/migrate roles`): migration
  00019 and the `wallet_migrations` grant.

### 2. Export (backend read replica)

Columns `user_id,old_balance,creator_points,creator_lak`; one row per wallet with a balance or with
creator points. Column names are from `tripbuddy-backend/app/db/models`; check them before the run.

```bash
psql "$BACKEND_REPLICA_URL" -X -q -v ON_ERROR_STOP=1 > wallets.csv <<'SQL'
COPY (
    SELECT w.user_id::text         AS user_id,
           w.balance               AS old_balance,
           COALESCE(c.points, 0)   AS creator_points,
           COALESCE(c.lak, 0)      AS creator_lak
    FROM buddy_point_wallets w
    LEFT JOIN (
        SELECT user_id, sum(delta_points) AS points, sum(lak_value) AS lak
        FROM buddy_point_transactions
        WHERE reason IN ('SCAN_CREATOR_SHARE', 'GO_WITH_BONUS')
        GROUP BY user_id
    ) c ON c.user_id = w.user_id
    WHERE w.balance <> 0 OR c.user_id IS NOT NULL
    ORDER BY w.user_id
) TO STDOUT WITH (FORMAT csv, HEADER);
SQL
```

Cross-checks on the replica, before going on (any surprise: stop and ask finance, Decision #13):

```sql
-- Must be 0: creator points of a user with no wallet row would be left out.
SELECT count(DISTINCT t.user_id) FROM buddy_point_transactions t
LEFT JOIN buddy_point_wallets w ON w.user_id = t.user_id WHERE w.user_id IS NULL;
-- Must equal the import's old_points total (step 3).
SELECT sum(balance) FROM buddy_point_wallets;
```

The import refuses the whole file on any bad row (wrong header, a value that is not an integer, a
negative value, an empty or repeated `user_id`, an entry above the ledger's integer limit): the
error lists the lines. A fractional `lak_value` sum or a negative balance is a finance question, not
something to edit in the file.

The file holds user ids and balances: keep it in the finance share only, not on a laptop or in a
ticket, and delete local copies after step 5.

### 3. Dry run (the default)

```bash
docker run --rm -i \
  -e DATABASE_URL="postgres://points_app:<password>@<host>:5432/points?sslmode=require" \
  --entrypoint /import-wallets ghcr.io/paperplanehq/tripbuddy-points-service:<tag> -file - < wallets.csv
```

From source: `go run ./cmd/import-wallets -file wallets.csv`. Nothing is written. Log lines (JSON):

- `file totals`: `users`, `old_points`, `new_points`, `creator_points`, `creator_lak`,
  `creator_lak_carried`, `shortfall_users`, `shortfall_old_points`, `no_creator_row_users`,
  `creator_lak_not_carried`, `lak_difference_users`, `lak_difference`.
- `migration check` (`when: before writing`): `migrated`, `to_migrate`, `failed`.
- `migration check failed` per refused user (internal `user_id` and which check), as `/reconcile` logs.

Paste the totals in the release PR and send them to finance (below). Do not apply before finance
has answered.

### 4. Apply

The same command with `-apply` (after the `-file` argument or before it). Users are written one
transaction at a time; the run stops at the first error (exit 1) and the users already written stay
written. Fix the cause and run the same file again: migrated users are skipped (`already_migrated`).
After writing, every user is checked again from the database (`when: after writing`): the entry
sum, the creator rows and the recorded shortfall must satisfy Spec B.0 step 4 (a), (b) and (c).

### 5. Verify

- Exit 0 and `migration check` after writing with `failed: 0`, `to_migrate: 0`, `migrated` = `users`.
- `/reconcile` exits 0 (`ops/reconcile.md`): every wallet equals its entries.
- The monitor stays quiet: no `points_spike` / `points_day_high` (migration rows are not in
  `v_earn_entries`), no `unapproved_admin_change` (migration entries are type `earn`, not `admin`).
- Backend lane, after this: B.0 step 5 (`points_per_lak = 0.1`, `creator_bonus_lak = 0`) and the
  old tables read-only.

## What finance gets

From the `file totals` line (the D.6 output beside it):

| Field | Meaning |
|---|---|
| `old_points` × 100 LAK | today's old point liability (must equal D.6 `sum(balance)` × 100) |
| `new_points` × 10 LAK | the Buddy Point liability carried into the ledger |
| `creator_lak_carried` | opening creator cash written to `creator_earnings` (owed, not paid) |
| `shortfall_users`, `shortfall_old_points` | creator points already gone from the balance (spent, or taken by an admin debit) |
| `no_creator_row_users`, `creator_lak_not_carried` | recorded creator LAK not carried because the shortfall used it up |
| `lak_difference_users`, `lak_difference` | `lak_value` − 100 LAK × creator points: where the recorded LAK differs from the 100 LAK point value (B.0 step 4) |

Check (c) holds per user: old balance × 100 LAK = new points × 10 LAK + 100 LAK × creator points −
shortfall × 100 LAK. Admin adjustments in the old tables have `lak_value = 0`, so (a) and (c) use
balances. In the monthly report the entries show under earned `admin` for the month of the run.

## Rollback

None in the ledger: entries and `wallet_migrations` are append-only. A wrong user is corrected with
a staff adjustment (`cmd/admin`, second approver above the threshold) referencing the migration; a
wrong creator row with a creator-cash adjustment row (two approvers, Spec §6) once that path exists.
If the whole run is wrong before anyone has spent the points, stop, page the tech lead and finance,
and decide from the backup; do not delete rows.

## Exit 1

| Log | Meaning | Action |
|---|---|---|
| `N bad rows, nothing written` | the file was refused | fix the export (step 2), never the file by hand |
| `migration check failed` … `already migrated with other values` | the file differs from an earlier run | find which export is right with finance; never re-run with a new file to "fix" a user |
| `migration check failed` … `migrated, but not in this file` | an earlier run had a user this file lacks | the same |
| `migration check failed` … `stored: (a)/(b)/(c)` | the database disagrees with the record (a stray entry or creator row) | money bug: page (Playbooks §4.4 steps), stop the release (B.0 step 4) |
| `user … already exists without a migration record` | an entry or creator row with the migration key was written by something else | money bug: page, nothing of that user was written |
| `SERVICE_BUSY` / timeouts | the database was busy | run the same file again |
