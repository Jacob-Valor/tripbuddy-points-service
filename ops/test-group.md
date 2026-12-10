# Test group (holdout)

The no-points test group (RewardMechanism §8.1, Spec Appendix A "Test group", intent 0054): during
a run, a share of **new** users earns no Buddy Points for [90] days, so the day-90 decision can
compare them with everyone else.

## How a user is assigned

- Only while a run is going. A user is assigned the first time an earn rule sees them during the
  run (a post, a sponsor activity, a review or a streak open), inside the earn transaction after
  the wallet lock. An earn refused by a kill switch (`paused`) assigns nobody.
- New user = a wallet that never held points and never had activity. Users with points or past
  activity are not in the test and get no row.
- Bucket = first 8 bytes of SHA-256(user_id) mod 10,000. In the test when bucket < split.
- Split (`split` of the run): `standard` = [50%] until both groups of this run hold [1,570], then
  [5%]; `small` (below [5,000] monthly users at launch) = [20%] for the whole run.
- The row (`test_group_members`: run, in_test, bucket, split used, assigned_at) is append-only and
  never changes. A test user's earns answer `test_group` (decided, never paid later) until
  `assigned_at` + [90] days or until the run ends, whichever is first.

## Start, read, end (staff API, `cmd/admin`)

| Call | Permission | Effect |
|---|---|---|
| `GET /api/v1/admin/test-group` | `bp.report` | running, run id, split, started/ended at, current split (basis points), group sizes of the latest run |
| `PUT /api/v1/admin/test-group` `{"running": true, "split": "standard", "reason": "1a launch"}` | `bp.kill_switch` + fresh sign-in (step-up) | starts a run; 409 `TEST_GROUP_RUNNING` if one is going |
| `PUT /api/v1/admin/test-group` `{"running": false, "reason": "day 90 decision"}` | `bp.kill_switch` | ends the run: every test user earns again at once; 409 `TEST_GROUP_NOT_RUNNING` if none |

Every change is an append-only `test_group_changes` row with the staff subject and the reason. A
new run after an end is a new test: members of the old run stay out of it.

## When

1. At the 1a launch, choose the split from the monthly users (≥ [5,000]: `standard`, else `small`)
   and start the run.
2. Watch `in_test` / `in_control` weekly; the split drops to 5% by itself once both reach 1,570.
3. At the day-90 decision (product + data), end the run.

Ending the run is **not** an incident action: it gives points back to test users, it never stops
points. Do not end it during a `wallet_ledger_mismatch` playbook.
