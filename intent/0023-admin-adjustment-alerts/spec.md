# Spec: Alerts on staff point changes (from intent.md 2026-12-01)
Status: draft. Skills applied: write-intent, ledger-money-rules.

## Requirements
1. **`unapproved_admin_change` (P1, Spec §6).** An admin-initiated ledger entry (`type = 'admin'`)
   whose |amount| is above the second-approver threshold (`ADJUST_APPROVAL_THRESHOLD`, [1,000],
   the staff API's value) breaches unless a second person approved it: an `adjustment_requests` row
   that applied the entry (`entry_id`), whose `id` is the entry's `approval_id`, with
   `status = 'approved'`, `needs_approval = true`, `decided_by <> requested_by`, and the same user
   and amount as the entry. Exactly the threshold does not breach; threshold + 1 does, in either
   direction.
2. A request with `needs_approval = false` that applied an entry above the threshold breaches too
   (the staff API should never have applied it alone).
3. One alert per entry: fingerprint `unapproved_admin_change:<entry id>`. The on-call summary
   names the entry id and the cause; the public summary (band-breach dispatch) carries neither the
   entry id nor any user or staff id.
4. **`admin_adjust_day_high` (P2, Spec §6, App. A: above 3,000 points).** Per requesting admin
   (`adjustment_requests.requested_by`) and Lao day of the applied entry, the sum of |amount| of
   the entries their requests applied (with or without a second approver) above [3,000] breaches;
   exactly 3,000 does not. A Lao day starts at 17:00 UTC. Entries no request applied belong to no
   admin (requirement 1 covers them).
5. One alert per admin and Lao day: fingerprint `admin_adjust_day_high:<admin id>:<YYYY-MM-DD>`.
   The public summary withholds the admin id.
6. Both rules read entries created since 00:00 Lao [7] days before today (`AdminLookbackDays`).
   The ledger is append-only, so this window is what lets an alert resolve; an open P1 still pages
   until acknowledged, and a P2 opened on a Friday evening is still open on Monday at 08:00.
7. Each rule has a playbook reference (`ops/monitor.md <rule>`, T38) with first steps, diagnose
   queries, fix (reverse adjustment, taking the staff permission away; no kill switch exists for
   staff adjustments), switch back and who to tell; `ops/bands.yaml` names each rule.
8. `cmd/monitor` reads `ADJUST_APPROVAL_THRESHOLD` with the staff API's default (1000) and check
   (at least 1).

## Design
- Migration `00018_admin_adjustment_views.sql`: view `v_admin_entries` (one row per `type = 'admin'`
  entry: `entry_id`, `user_id`, `amount`, `source_type`, `approval_id`, `created_at`, the applying
  request's `request_id`, `requested_by`, `decided_by`, `needs_approval`, and `approval_problem`,
  NULL only when requirement 1's approval holds; otherwise `no_request`, `approval_not_required`,
  `same_person`, `no_approval_id`, `approval_id_mismatch` or `request_mismatch`). The applying request
  is picked by `entry_id`, the one named by `approval_id` first. Partial index on
  `point_entries (created_at) WHERE type = 'admin'` and on `adjustment_requests (entry_id)`.
  `db/roles.sql`: `SELECT` on the view for `points_app`.
- `db/queries/monitor.sql` `MonitorAdminEntriesSince`: entries since a time, with requester and
  problem as text ('' for none).
- `internal/monitor`: `Settings.ApprovalThreshold` [1000], `AdminDayHighPoints` [3000],
  `AdminLookbackDays` [7]; `Settings.AdminSince`; `Metrics.AdminEntries`; both rules in
  `Evaluate` (the threshold, |amount| and Lao-day grouping are in Go, so the table tests cover
  them); `Rules` entries.
- `internal/platform/config` `Monitor.ApprovalThreshold` (`ADJUST_APPROVAL_THRESHOLD`), validated
  like `LoadAdmin`; `Settings()` passes it on. `AdminDayHighPoints` and `AdminLookbackDays` are
  `monitor.Default` values only, like every other band.
- No endpoint, event, table or contract change.

## Money and security check
No write path: the monitor reads, and the view is read-only (`points_app` gets `SELECT` on the
view only, never on `adjustment_requests`). The rule enforces the second-approver rule after the
fact (REVIEW.md Money pass). Telegram goes to staff-only groups, which may see entry and admin ids;
the band-breach dispatch hashes the fingerprint and its summary has no ids (`Breach.Event`).
`approval_id` is checked against the request that applied the entry, its user and amount, so an
`approval_id` copied from another approved request does not hide an entry.

## Areas of concern
- Write-offs and manual refunds are not covered (no approval request today): the view is the place
  to add them (product owner / tech lead when those flows ship).
- The monitor and the staff API must run with the same `ADJUST_APPROVAL_THRESHOLD`; a lower
  monitor value pages on legitimate entries, a higher one misses some (ops/monitor.md, `.env.example`).
- An entry that broke the cumulative limits (per user per 24 h, per admin per day) while each
  request stayed at or below the threshold is not an `unapproved_admin_change` (intent open question).

## Open questions carried from intent.md
- Playbooks sections for both rules (product owner).
- Cumulative-limit breaches as P1 (product owner / tech lead).
- Alert lifetime of [7] Lao days (tech lead).
