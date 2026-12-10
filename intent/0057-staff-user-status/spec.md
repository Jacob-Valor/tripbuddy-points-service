# Spec: Staff user status (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules, write-intent (repo, as files).

## Requirements
1. `GET /api/v1/admin/users/{user_id}/status` on `cmd/admin`, `bp.read`, behind the staff guard and
   the per-user read limit like every staff route.
2. One read of everything that stops the user earning or spending, in one snapshot (REPEATABLE
   READ, read only): `ban` (`user_status`: banned, version, recorded_at), `earn_eligibility`
   (`earn_eligibility`: can_earn, reason, version, recorded_at), `deletion` (`account_deletions`:
   pending, requested_at, forfeit_due_at, grace_days, version, recorded_at), `age` (`user_ages`:
   known, turns_13_on, turns_18_on, is_13_plus, is_18_plus, version, recorded_at), `test_group`
   (`test_group_members` + the latest `test_group_changes` row: run_id, in_test, assigned_at,
   withheld_until, run_running, withheld_now), `wallet` (balance, locked, spendable,
   last_activity_at, as the staff wallet). Plus `user_id`, `as_of`, `lao_date`.
3. A section with no row is `null` ("no record"). When **no** section has a row → 404 `NOT_FOUND`.
4. Age flags are for the Lao date of `as_of` (Asia/Vientiane): 13+ from `turns_13_on` itself, as
   `earn.Settings.DecideAge`. `known: false` (null dates) → flags null. No birth date is returned.
5. `forfeit_due_at` = `requested_at` + `DELETION_GRACE_DAYS` [30] (same env and range 1..365 as
   `cmd/deletion`); null unless pending. `cmd/deletion` forfeits at its first daily run after it.
6. `withheld_now` exactly as the earn rule (`ledger.Service.inTestGroup`) for an assigned user: in
   test, the user's run is the latest change and running, and now < assigned_at + [90 days].
   `withheld_until` = assigned_at + [90 days] for a test user, null for control.
7. Dashboard: lazy routes `/users` and `/users/$userId` ("User status", Lao + English), search by
   user id, the sections above, a summary of what stops the user, a link to the wallet; the ban
   section is read only with a note that ban / unban is done in the backend admin.
8. Contract: `contracts/http/admin.openapi.json` (route, `UserStatus*`, `EligibilityReason`),
   `docs/openapi.json`, `web/src/lib/api/generated/admin.ts`.
9. Backend ban contract written as a proposal: `contracts/http/backend-ban.proposal.md`.

## Design
- No migration. `db/roles.sql`: `points_admin` needs SELECT on `user_status`, `earn_eligibility`,
  `user_ages`, `account_deletions`; it already has them (review queue, intent 0050; flagged-review
  approval, intents 0052-0054), as it has the test group tables and wallets.
- Query `StaffUserState` (`db/queries/ledger.sql`): one row, LEFT JOINs from the user id to the four
  event tables. Reuses `TestGroupMember`, `TestGroupRun`, `WalletWithLocked`.
- `ledger.UserStatuses` (service, `internal/ledger/userstatus.go`) with port `UserStatusRepo`;
  `pgrepo.Repo.UserRecord`; handler `ledgerhttp.StaffUserStatus`; route in
  `internal/server/staff/router.go`; `cmd/admin` wires it with `earn.Default.TestGroup` and
  `DELETION_GRACE_DAYS`. No new import edge.
- Response envelope as every staff route; times UTC ISO-8601; `lao_date` and threshold dates as
  `YYYY-MM-DD`.

## Money and security check
Read only: no entry, no wallet change, no state change. `points_admin` gets SELECT only on the four
event tables, so the staff API cannot set a ban even by mistake; only `points_app` writes them from
signed events. Who reads: `bp.read` staff, rate limited, request logged. No birth date is stored
or returned.

## Areas of concern
- **Ban / timed ban / unban are not in this repo** — assumed, to confirm (tech lead + backend
  lead). The backend owns bans (TechStack §2) and its repo is not available here, so the dashboard
  shows the ban read only with a note; the contract the backend must provide is in
  `contracts/http/backend-ban.proposal.md` (routes, `users.ban` / `bp.ban` permission names,
  step-up, audit, `user.banned` / `user.unbanned` with `version`, T37).
- **404 when points holds no row of the user** (an unknown id and a user who never touched points
  look the same) — assumed, to confirm (tech lead).
- **`DELETION_GRACE_DAYS` read by `cmd/admin` too**, only to show the due date; the two must be set
  to the same value — assumed, to confirm (tech lead). UAT sets both to 30.
- **"Age unknown" listed as "maybe stops"** in the dashboard summary: refusing it is `cmd/api`'s
  `EARN_AGE_UNKNOWN`, which `cmd/admin` does not read — assumed, to confirm (Product).
- **`recorded_at` is when points stored the event**, not when the backend banned (the events carry
  no ban time beyond `occurred_at`, which points does not keep per user) — assumed acceptable
  (support lead).
- **No vouchers link**: the staff voucher route is on the voucher-staff branch, not this base
  (owner: voucher branch engineer; add the link when both are merged).

## Open questions carried from intent.md
See Areas of concern.
