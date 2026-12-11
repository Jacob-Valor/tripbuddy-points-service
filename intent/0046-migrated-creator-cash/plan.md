# Plan: Migrated creator cash returned to points (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

## Data shapes
- `ledger.ReturnFacts`: one user's facts, read by one query (`MigratedCashFacts`) for every user
  with a `migration` row (unlocked, the list) or for one user under the `creators` lock (the
  write): migration LAK, cash balance (sum of every `creator_earnings` row), `payout_ready_first_at`,
  and five flags (to_points row, banned, deletion pending, open hold, open payout line).
- `ledger.returnSkips`: the ordered table of skip reasons, each a predicate on the facts:
  `already_returned`, `qualified_in_time`, `banned`, `deleted`, `held`, `open_payout_line`,
  `nothing_owed`. `DecideReturn(facts, deadline)` walks it; the first match is the reason. No
  match: a `CashReturn` (migration LAK, balance, returned LAK, points; rounding = points × 10 −
  returned). `PlanReturn(migrationLAK, balanceLAK)` is req. 6: min of the two, `ceil(/10)` points.
- `ledger.CashReturnRecord`: the return plus launch day, deadline, row ids and `returned_at`, the
  `migrated_cash_returns` row.
- `ledger.ReturnRun`: deadline, apply-from (deadline + 7 days), the due (dry run) or returned
  (apply) list, skip counts by reason, and the record check's mismatches.
- `ledger.CreatorLock`: the port for intent 0041's `creators` row lock (`EnsureLocked`: insert the
  row when missing, then `FOR UPDATE`), wired in the command with `creator/pgrepo`, as the
  ledger's other creator ports (`CreatorEvents`, `CreatorCashEvents`, `BanHolds`) are.

## Files that change
- `db/migrations/00067_migrated_cash_returns.sql` (new): table, CHECKs, guard trigger,
  append-only triggers, `v_earn_entries` without `migrated_cash`. `db/roles.sql` grants.
- `db/queries/ledger.sql`: `MigratedCashFacts`, `InsertToPoints`, `InsertCashReturn`,
  `CashReturnStates`; `make sqlc`.
- `internal/ledger/migrated_cash.go` (new): the shapes above, `Returner.Run`.
  `internal/ledger/pgrepo/migrated_cash.go` (new): the adapter and `Repo.WithCreatorLock`;
  `internal/ledger/pgrepo/repo.go` (the factory field).
- `internal/creator/pgrepo/repo.go`: `Tx.EnsureLocked` (ensure, then lock);
  `internal/adjust/pgrepo/dispute.go` calls it instead of its own copy of the two steps.
- `cmd/return-migrated-cash/main.go` (new); `internal/platform/config/migrate.go`
  (`LoadReturnMigratedCash`); `internal/platform/pgutil/pgutil.go` (`ReturnMigratedCash`).
- Deploy: `Dockerfile` (binary), `.github/workflows/ci.yml` (step name), `docker/compose.yaml`
  (`return-migrated-cash` tool), `.env.example` (`RETURN_APPLY`). No k8s object: the spec makes it
  a hand-run one-off like `/import-wallets`, never scheduled.
- Docs: `ops/migrated-cash.md` (new runbook), `ops/monitor.md` and `ops/wallet-migration.md`
  (the view), `README.md`, `ARCHITECTURE.md` (ledger row, cross-module read), `docs/must-test.md`.
- Tests: `internal/ledger/migrated_cash_test.go` (`TestDecideReturn`, table; `TestReturnerRun`,
  `TestReturnerRefusesStrayRows` over the in-memory repo, for the ledger's own coverage floor),
  `cmd/return-migrated-cash/main_test.go` (`TestReturnMigratedCash`, Postgres as `points_app`
  through the job's `run`), `db/migrated_cash_test.go` (guard, CHECKs, grants),
  `internal/platform/pgutil/pgutil_test.go` (profile).

## Order of work
1. Migration, grants, queries, sqlc. 2. Pure rules and the table test. 3. Returner and adapter.
4. Command, config, pool profile, and the Postgres test through `run`. 5. Deploy files and docs.

## Decisions taken while building
- **[proposal] Deleted = `account_deletions.pending`** (intent 0053), not `user_status.deleted_at`:
  0043 built no such column (0043 plan, proposal 6). A user whose deletion is pending, inside the
  grace or after it, is skipped; a cancelled deletion makes them due on a re-run. The spec's
  intent is the same (the cash stays for 0043's deletion rule).
- **[proposal] Dry run any day; apply only from deadline + 7 days.** The spec writes nothing
  before deadline + 7 days; the dry run before it is the reminder list of open question 10
  (backend lane). The log names `apply_from`.
- **Held = 0043's open hold** (`creator_payout_holds.outcome IS NULL`, every kind), not
  `released_at IS NULL`: the two are the same by 0043's CHECK; this is the column 0043's builder
  reads. **Open payout line = `creator_payout_lines.status = 'open'`**, 0043's one-open-line index.
- **An entry key with no `to_points` row is an error, not a skip.** Spec req. 9 says a key that
  already exists means "already returned". The `to_points` row and the entry commit together, and
  the to_points check runs under the `creators` lock, so a lone entry or row was written by
  something else: the run stops (exit 1) for that user, as `/import-wallets` does.
- **The guard repeats req. 6 in SQL.** Besides the spec's relations, the record is refused unless
  `returned_lak = least(migration_lak, balance before the row)` and the cash balance after it is
  ≥ 0, and unless `deadline` is `launch_day` + 6 months at 00:00 Lao (Postgres clamps the month
  end as `creator.Deadline` does).
- **[proposal] Build gate (req. 1).** The assignment builds it now, before the production import;
  with no `migration` rows the command finds nobody and writes nothing.
- **No `ledger → creator` module edge** (the spec's module table adds one). With it,
  `TestForbiddenEdges` fails: `issue` and `server/public` import the ledger and would reach
  `creator`, which their rows forbid. The command computes the deadline with `creator.Deadline`
  and passes it with the launch day; the `creators` lock is the `CreatorLock` port above. The
  record's CHECK ties the deadline to the launch day, so the two cannot disagree.
- No reconcile before the run (unlike `/expire` and `/deletion`): the spec does not ask for one and
  the runbook runs `/reconcile` before and after.

## Risks
- A `user.banned` or deletion event that commits after the user's facts are read: the ban event
  takes the `creators` lock after its `user_status` write, so a ban that has not committed when
  this run locks the row is too late for this run (the points are already back). Same for a
  deletion request (it takes no creator lock).
- `CREATOR_LAUNCH_DAY` wrong: every record holds the deadline it used; finance checks the date in
  the dry run before apply (runbook).
- Departed from the spec: the decisions above.

## Proof
`GOFLAGS=-p=2 make check`; `make lint-ci` (Dockerfile, workflow); `go test ./cmd/return-migrated-cash/`
(`TestReturnMigratedCash`: too-early apply refused, dry run writes nothing, apply returns only the
due users with ceil rounding and min(migration, balance), every skip reason, shadow on, both
reconciles clean, `v_earn_entries` unchanged, a re-run writes nothing). Named tests:
`docs/must-test.md` "Migrated creator cash (intent 0046)".

## Review fixes (Verdict116, 2026-12-10)
- The after-run check (`CashReturnStates`) also reads users with a `migrated_cash` entry, so a
  stray entry with no record and no `to_points` row fails the run (`TestReturnMigratedCash`).
- `ops/migrated-cash.md`: creator cash owed is the creator cash line of finance's sign-off sheet
  (`ops/creator-close.md`), not a line of the monthly report.
