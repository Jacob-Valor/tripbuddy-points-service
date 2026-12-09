# Spec: No-points test group (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules, write-intent (repo, as files).

## Requirements
1. Staff API `PUT /api/v1/admin/test-group` (`bp.kill_switch`): `{"running": true, "split":
   "standard"|"small", "reason"}` starts a run (fresh sign-in, 403 `STEP_UP_REQUIRED`; 409
   `TEST_GROUP_RUNNING` if one runs); `{"running": false, "reason"}` ends it (no step-up; 409
   `TEST_GROUP_NOT_RUNNING`). Reason ≥ 5 characters after trimming; split required to start and
   refused to end (422).
2. `GET /api/v1/admin/test-group` (`bp.report`): running, run id, split, started/ended at, current
   split in basis points, `in_test` / `in_control` of the latest run, `min_per_group`, `length_days`.
3. Each change is an append-only row with actor (`sub`) and reason.
4. During a run, the first time an earn rule (post, sponsor campaign action) sees a user whose
   wallet has no balance and no activity, the user is assigned once: bucket = SHA-256(user_id)
   first 8 bytes mod 10,000; in test when bucket < split. Split `standard`: [5000] bp while either
   group of the run is below [1,570], then [500]; `small`: [2000]. Stored append-only.
5. A test member of the running run, within [90] days of assignment, earns nothing: outcome
   `test_group` (last in the refusal order), decided, never paid later. Ending the run releases
   all; a new run does not re-assign old members.
6. Users with points or activity before their first sight in a run are never assigned.

## Design
- Migration `00035_deletion_test_group.sql`: `test_group_changes` (running, split, reason,
  changed_by, changed_at; CHECKs), `test_group_members` (user_id PK, run_id FK, in_test, bucket,
  split_bp, assigned_at; CHECK `in_test = (bucket < split_bp)`), append-only triggers. Grants:
  `points_app` reads changes and inserts members; `points_admin` inserts changes, reads members.
- `earn.TestGroupSettings` (Length 90d, MinPerGroup 1570, FillBP 5000, AfterFullBP 500, SmallBP
  2000), `TestGroupBucket`, `SplitBP`, `InTestGroup`, `Withheld`.
- `ledger.TestGroups` service (`State`, `Change`), staff handler `StaffTestGroup`, routes in
  `internal/server/staff/router.go`, `cmd/admin` wiring; `pgrepo` serialises changes with an
  advisory lock.

## Money and security check
No entry and no wallet change from a refusal. Assignment happens inside the earn transaction after
the wallet lock, so one user is assigned once. Only staff with `bp.kill_switch` (and step-up to
start) change the test; every change is logged with actor and reason.

## Areas of concern
- **Control in its own append-only table, not a kill switch** (a missing switch row means on, which
  would start the test everywhere) — assumed, to confirm (Product).
- **New user = wallet with no balance and no activity; assigned at the first earn attempt during the
  run, not at sign-up** — assumed, to confirm (Product + Data). Users who never try to earn are not
  counted, which may bias the comparison.
- **Group sizes read without a lock**: a group may pass 1,570 by a few users before the split drops
  — assumed acceptable (Data).
- **The split (`standard` / `small`) is chosen by staff** from the monthly users; the service does
  not count monthly users — assumed, to confirm (Product).
- **The app cannot yet read test membership** (to hide points UI): not done; proposal: a field on
  the wallet response or an internal API (owner: backend lead).
- **Test group changes are not in `audit_log`** (ledger may not import audit): own table, listed as
  a departure in `ARCHITECTURE.md` (owner: tech lead).

## Open questions carried from intent.md
See Areas of concern.
