# Migrated creator cash back to points (one-off)

`/return-migrated-cash` (`cmd/return-migrated-cash`, intent 0046) settles the opening creator cash
that the old wallet migration wrote (`creator_earnings` `kind = 'migration'`,
[wallet-migration.md](wallet-migration.md)). A creator who became payout-ready before the deadline
is paid it by the creator payout ([payout.md](payout.md)); nothing here touches them. Everyone else
gets it back as Buddy Points, once (Business §6.3, Spec §5.1; "never forfeited").

- **Deadline:** `CREATOR_LAUNCH_DAY` + 6 calendar months at 00:00 Lao time (the month's last day when
  the month is shorter), the same `creator.Deadline` the payout uses. Launch day 2026-12-17 gives
  2027-06-17 00:00 Lao (2027-06-16T17:00:00Z).
- **First apply:** deadline + 7 days (the event window of `docs/events.md` §4), so every eligibility
  event that happened before the deadline has arrived. An applied run before then exits 1 and
  writes nothing. A dry run works any day.

Per user (one transaction: `creators` row lock, wallet lock, writes):

| What | Value |
|---|---|
| Returned LAK | min(the `migration` row, the user's whole cash balance). Earned view cash above the migration amount stays cash and waits for the payout |
| Points | returned LAK ÷ 10, rounded up (12,345 LAK → 1,235 points; TripBuddy adds at most 9 LAK) |
| Cash row | `creator_earnings` `kind = 'to_points'`, `amount_lak` = −returned LAK, key `to_points:{user_id}`, `created_by = system`, no approval |
| Ledger entry | type `earn`, category `admin`, source `migrated_cash`, `rule_key` `migrated_cash:{user_id}:earn:{user_id}:1`, reason `migrated_cash_points`, `funded_by = tripbuddy`, not locked, not counted toward the daily limit, counts as activity (the 12-month expiry restarts) |
| Record | one `migrated_cash_returns` row (amounts, launch day, deadline, row ids, `returned_at`), append-only; its guard refuses a record that breaks any line above |

A user is skipped, counted by reason, and due on a later run once the reason is gone:

| Reason | When |
|---|---|
| `already_returned` | a `to_points` row exists (a re-run) |
| `qualified_in_time` | `creators.payout_ready_first_at` is before the deadline: the payout pays the cash |
| `banned` | `user_status.banned` (Spec §3.2: creator cash is held while banned) |
| `deleted` | an account deletion is pending (intent 0053): the cash stays for the payout's deletion rule |
| `held` | an open creator payout hold (fraud review or ban hold, intent 0043) |
| `open_payout_line` | the creator is on an open payout line (a pending or approved batch, transfer not recorded) |
| `nothing_owed` | the cash balance is 0 or below |

A user who may not earn (`earn_eligibility`) still gets the points: it is value they already own.
`v_earn_entries` leaves out `source_type = 'migrated_cash'` (Spec §6), so the run never pages
`points_spike` or `points_day_high`.

## Steps

### 0. Before the deadline

- Finance has confirmed Decision #13 (the rule) and the product owner the Spec B.3 exception.
- Finance confirms `CREATOR_LAUNCH_DAY` (the value of `points-api`). Every record stores the
  deadline it used.
- The production import wrote migration cash: `SELECT count(*), sum(amount_lak) FROM
  creator_earnings WHERE kind = 'migration'`. Zero rows: there is nothing to return; stop here.
- Optional reminder list for the app lane (30 and 7 days before): a dry run (step 2) lists who is
  due if the deadline were now.

### 1. Back up and migrate

- Back up the points database (Decisions T32) and note the backup id in the release ticket.
- Migration 00067 and the `migrated_cash_returns` grants: `/migrate up` and `/migrate roles`.

### 2. Dry run (the default), on or after the deadline + 7 days

```bash
docker run --rm \
  -e DATABASE_URL="postgres://points_app:<password>@<host>:5432/points?sslmode=require" \
  -e CREATOR_LAUNCH_DAY=2026-12-17 \
  --entrypoint /return-migrated-cash ghcr.io/paperplanehq/tripbuddy-points-service:<tag>
```

From source: `go run ./cmd/return-migrated-cash`. Nothing is written. Log lines (JSON):

- `due`, one per due user: `user_id` (internal id), `migration_lak`, `balance_lak`,
  `returned_lak`, `points`.
- `migrated cash return`: `apply`, `launch_day`, `deadline`, `apply_from`, `users`, `returned_lak`,
  `points`, `rounding_lak`, `mismatches`, and `skipped_<reason>` for every reason above.

### 3. Finance signs off

Paste the `migrated cash return` line and the `due` lines in the release ticket. Finance checks the
deadline and the totals and signs off. Do not apply before that.

### 4. Apply

The same command with `-e RETURN_APPLY=true`. Users are written one transaction at a time; each is
decided again under its locks, so a user who became banned, held or deleting since the dry run is
skipped. The log lines are `returned` instead of `due`. The run stops at the first error (exit 1);
users already written stay written, and the same command continues (`already_returned`).

### 5. Verify

- Exit 0, `mismatches: 0`, and `users` equal to the signed-off list minus users skipped since.
- `/reconcile` exits 0 (`ops/reconcile.md`).
- The monitor stays quiet: no `points_spike` or `points_day_high`, no `unapproved_admin_change`
  (the entries are type `earn`).

### 6. Re-runs

Users skipped as `banned`, `deleted`, `held` or `open_payout_line` keep their cash. Run steps 2-5
again after the reason is gone (an unban, a released hold, a recorded transfer, a cancelled
deletion). Returned users are never returned twice.

## What finance gets

| Field | Meaning |
|---|---|
| `returned_lak` | creator cash owed (the sum of `creator_earnings`) falls by this. It is not in the monthly report (`ops/report.md`): it is the creator cash line of finance's sign-off sheet ([creator-close.md](creator-close.md)) |
| `points` × 10 LAK | the points liability rises by this; the entries show under earned `admin` for the Lao month of the run |
| `rounding_lak` | `points` × 10 − `returned_lak`: what rounding up adds, 0 to 9 LAK per user |
| `skipped_*` | users whose migration cash stays cash, by reason |

Finance can read the records any time: `SELECT * FROM migrated_cash_returns` as `points_report`.

## Rollback

None: `creator_earnings`, `point_entries` and `migrated_cash_returns` are append-only. A wrong user
is corrected with a staff points adjustment and a creator cash request (two approvers). If the
whole run is wrong (a wrong `CREATOR_LAUNCH_DAY`), stop, page the tech lead and finance, and decide
from the backup; do not delete rows.

## Exit 1

| Log | Meaning | Action |
|---|---|---|
| `too early to apply: applies from …` | the deadline + 7 days has not come | wait; check `CREATOR_LAUNCH_DAY` |
| `CREATOR_LAUNCH_DAY is required` / `must be a YYYY-MM-DD date` | the setting is missing or wrong | set the value finance confirmed |
| `return check failed` … `to_points row or migrated_cash entry without a record` / `record migration … database …` | a `to_points` row or entry disagrees with its record | money bug: page, stop |
| `user … already exists without a to_points row` / `to_points:… already exists` | a key of the return was written by something else | money bug: page; nothing of that user was written |
| `SERVICE_BUSY` / timeouts | the database was busy | run the same command again |
