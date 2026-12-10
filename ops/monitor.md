# Transaction monitor

`cmd/monitor` (`/monitor` in the image) checks the ledger every `MONITOR_INTERVAL` ([5m]) and
alerts on Telegram, escalating unacknowledged P1s by SMS (Telbiz). Design:
`intent/0002-kill-switches-monitor/spec.md`. What to do for each alert: its playbook
([Playbook per alert](#playbook-per-alert-t38)); which switch: [kill-switches.md](kill-switches.md).

Only one instance is active: it holds a Postgres advisory lock; a second instance waits for it
(safe to run two for failover). It runs as `points_app` and writes only `monitor_alerts` and
`monitor_state`. `cmd/api` (also `points_app`) writes `monitor_alerts` too, for alerts other
systems report ([External alerts](#external-alerts-post-internalv1alerts)).

It reads the ledger and vouchers only through read-only views (migrations 00006, 00018, 00053,
00060 and 00063, `SELECT` granted in
`db/roles.sql`), so a ledger schema change only has to keep the views stable:

| View | Columns | Used by |
|---|---|---|
| `v_earn_entries` | `user_id`, `category`, `amount`, `action_day`, `created_at` (`type = 'earn'` only; without `source_type` `migration` since 00019 and `migrated_cash` since 00067, Spec §6, so neither the one-off wallet migration nor the migrated cash return pages) | `points_spike`, `points_day_high`, `cap_streak` |
| `v_inbound_events` | `received_at` | `events_stalled` |
| `v_wallet_ledger_mismatch` | `user_id`, `wallet_balance`, `ledger_balance`, `wallet_last_activity_at`, `ledger_last_activity_at` | `wallet_ledger_mismatch` (also `/reconcile`, `ops/reconcile.md`) |
| `v_admin_entries` | `entry_id`, `user_id`, `amount`, `source_type`, `approval_id`, `created_at`; the adjustment request that applied the entry: `request_id`, `requested_by`, `decided_by`, `needs_approval`; `approval_problem` (NULL when a second person approved it) (`type = 'admin'` only) | `unapproved_admin_change`, `admin_adjust_day_high` |
| `v_review_queue` | `review_id`, `kind` (`flagged` or `spot_check`), `queued_at`, `written_at` (00063): the pending staff review queue items (intent 0050) | `review_queue_old`, `review_escalated`, `review_spotcheck_late` |
| `v_voucher_redemptions` | `voucher_id`, `user_id`, `vendor_id`, `received_at` (`status = 'redeemed'` only; `received_at` is server time of the accepted scan) | `vendor_spike`, `vendor_day_high` |
| `v_voucher_issues` | `voucher_id`, `user_id`, `vendor_id`, `funded_by`, `issued_at` (every voucher, any status, wheel prizes included) | `voucher_user_day_high` |

`db/queries/monitor.sql` may name only `v_*` views and `monitor_*` tables; a test in
`internal/monitor/pgrepo` fails otherwise.

## Rules

Values in [brackets] are proposals in `monitor.Settings`; tune after 30 days of data. Days and hours
are Lao time (Asia/Vientiane, UTC+7).

| Rule | Severity | Breach | Subject |
|---|---|---|---|
| `points_spike` | P1 | earn points in the last 60 min > [3×] the average of the same hour-of-day over the previous 7 days **and** > [1,000] | — |
| `wallet_ledger_mismatch` | P1 | reconcile finds any mismatched wallet | — |
| `points_day_high` | P2 | earn points so far today > [150%] of the 7-day daily average **and** > [1,000] | — |
| `cap_streak` | P2 | a user reached the [150]/day counting cap (`earn.Default`) on [3] Lao days in a row | user id (one alert per user) |
| `events_stalled` | P2 | events arrived in the last 7 days but none in the last [2 h], checked 07:00–23:00 (an open stall stays open overnight) | — |
| `unapproved_admin_change` | P1 | an admin entry above `ADJUST_APPROVAL_THRESHOLD` [1,000] points (either direction) whose `approval_id` is not a second person's approved request for that entry, created today or in the previous [7] Lao days | ledger entry id (one alert per entry) |
| `admin_adjust_day_high` | P2 | one admin's applied manual adjustments (as requester, both directions, with or without a second approver) > [3,000] points in a Lao day, today or the previous [7] Lao days | admin id and Lao date (one alert per admin and day) |
| `review_queue_old` | P2 | the oldest pending review queue item (flagged, or an approved review sampled for the [10%] spot-check) was queued more than [36 h] ago (Spec §6, App. A) | — |
| `review_escalated` | P2 | a flagged review was queued more than [48 h] ago without a decision (Spec §4.4 "the rest are escalated"); the message counts them | — |
| `review_spotcheck_late` | P2 | a spot-check item is undecided more than [5 days] after the review was written (Spec §4.4); points unlock at [7 days]; the message counts them | — |
| `vendor_spike` | P1 | redemptions at one vendor in the last 60 min ≥ [5] **and** > [5×] its hourly average over the previous [7] days (the 168 hours before that hour) | vendor id (one alert per vendor) |
| `vendor_day_high` | P2 | redemptions at one vendor so far today ≥ [5] **and** > [3×] its daily average over the previous [30] Lao days | vendor id and Lao date (one alert per vendor and day) |
| `voucher_user_day_high` | P2 | one user issued > [5] vouchers (any status) in a Lao day, today or the previous [7] Lao days | user id and Lao date (one alert per user and day) |
| `payout_total_mismatch` | P1 | a creator payout batch in `v_payout_batch_mismatch` (intent 0043): an export refused for its total (`export_total`), lines that no longer add up to the approved total (`lines_total`), payout rows above it (`recorded_total`), a payout row that is not its paid line's −gross (`payout_amount`), or a payout row of no approved batch (`payout_without_batch`) | batch id and problem (one alert per batch and problem) |
| `dead_letter` (external) | P1 | tripbuddy-backend has an outbox item dead-lettered more than [1 h] ago (Spec §6 P1); reported on `POST /internal/v1/alerts` | caller's optional `subject` |

Both admin rules cover manual adjustments only: write-offs and manual refunds do not go through
`adjustment_requests` yet (Spec App. B `approval_id`), and refunds today cannot be told apart from
automatic ones. The ledger is append-only, so their alerts resolve only when the entry's Lao day
leaves the [7]-day window (`AdminLookbackDays`); a reversing adjustment does not resolve them.

The voucher rules (intent 0055) read only what the voucher code writes to `vouchers` (migration
00014); until issue and redeem ship they find nothing. Two values are assumptions to confirm with
the product owner: the spike's "hourly average" is every hour of the previous [7] days, and the
[5]-redemption floor of `vendor_day_high` (Spec §6 names none) keeps a new vendor's first
redemptions quiet. A vendor live for fewer days than the history has a lower average, so it alerts
sooner. The five count bands can be changed without a release (`MONITOR_VENDOR_*`,
`MONITOR_VOUCHER_USER_DAY_MAX`, [Environment](#environment)); the windows are `monitor.DefaultVoucher`.

Later, when the data exists: vendor new-customer share.

## Playbook per alert (T38)

No alert without a playbook (Tech stack §9.3, T38, `docs/spec-source.md`): every rule the monitor
can raise, and `/reconcile` exit 1, names its on-call playbook. `§n.n` is a section of Playbooks
(first 5 minutes, diagnose, fix, switch back, who to tell); a rule Playbooks does not cover yet
has its runbook below until Playbooks adds one. The opening Telegram message carries it as one line,
`Playbook: §4.1 points_spike`; the log sink logs it as `playbook=`; `/reconcile` logs it on its
`reconcile failed` line.

The reference lives in `monitor.Rules` (`internal/monitor/rules.go`) and in `playbook:` of
`ops/bands.yaml`. `TestEveryRuleHasPlaybook` and `TestBandsMatchRules` (`internal/monitor`) fail
when a rule has no playbook, when the two disagree, when a runbook below is missing, or when this
table lacks the rule; `TestRulesListsEveryRule` fails when `Evaluate` raises a rule `monitor.Rules`
does not list. A new rule ships with its playbook, or CI stays red.

| Alert | Playbook |
|---|---|
| `points_spike` | §4.1 points_spike |
| `wallet_ledger_mismatch` | §4.2 wallet_ledger_mismatch |
| `points_day_high` | ops/monitor.md points_day_high |
| `cap_streak` | ops/monitor.md cap_streak |
| `events_stalled` | §4.3 events_stalled |
| `unapproved_admin_change` | ops/monitor.md unapproved_admin_change |
| `admin_adjust_day_high` | ops/monitor.md admin_adjust_day_high |
| `vendor_spike` | §4.7 vendor_spike |
| `vendor_day_high` | ops/monitor.md vendor_day_high |
| `voucher_user_day_high` | ops/monitor.md voucher_user_day_high |
| `dead_letter` | §4.6 dead_letter |
| `review_queue_old` | ops/monitor.md review_queue_old |
| `review_escalated` | ops/monitor.md review_escalated |
| `review_spotcheck_late` | ops/monitor.md review_spotcheck_late |
| `payout_total_mismatch` | ops/monitor.md payout_total_mismatch |
| `/reconcile` exit 1 (`cmd/reconcile`) | §4.4 reconcile exit 1 |

Kill switch on / off is §4.5. `vendor_spike` follows Playbooks §4.7 (vendor redemption spike);
the queries for it are under [vendor_spike: queries for §4.7](#vendor_spike-queries-for-47).

### points_day_high

Playbooks has no section for this rule yet; §4.1 is for an hourly P1 spike and starts by turning
earning off, too much for a daily P2 that a holiday or a campaign often explains.

| Step | What |
|---|---|
| Trigger | Earn points so far today (Lao) > [150%] of the previous 7 Lao days' daily average **and** > [1,000] |
| Impact | More points paid today than usual; the liability grows, slower than a spike |
| First steps (within 1 h, working hours) | Reply in the P2 group that you have it (P2 messages have no button). If `points_spike` is open too, follow §4.1 first. Today by category and the top earners: `SELECT category, count(*), sum(amount) FROM v_earn_entries WHERE action_day = (now() AT TIME ZONE 'Asia/Vientiane')::date GROUP BY 1;` and `SELECT user_id, sum(amount) FROM v_earn_entries WHERE action_day = (now() AT TIME ZONE 'Asia/Vientiane')::date GROUP BY 1 ORDER BY 2 DESC LIMIT 20;` |
| Diagnose | Holiday, campaign or new app release? Growth spread over many users is normal; a few users at the cap point to farming (`cap_streak`); duplicate posts or `event_id`s point to a bug |
| Fix | Explained: nothing to fix, note it in the incident channel. Abuse or bug: as §4.1 (`earn.rule.post` off, suspend the accounts in tripbuddy-backend, take back by admin adjustment with a second approver, forward fix) |
| Switch back | Only if a switch went off: as §4.1. The alert resolves when today's earn falls back under the band or a new Lao day starts |
| Who to tell | Incident channel; product owner and support if a switch went off |
| After | False alarm from a known event: tune `DayHighPercent` in `monitor.Settings` (P4) |

### cap_streak

Playbooks has no section for this rule yet; none fits: §4.1 is service-wide and §4.7 is per vendor,
while this alert is about one user and has no kill switch (`ops/kill-switches.md`).

| Step | What |
|---|---|
| Trigger | One user reached the [150]/day counting cap (`earn.Default`) on [3] Lao days in a row; one alert per user. The Telegram message names the user id; the band-breach dispatch withholds it |
| Impact | Possible farming (scripted or copied posts, shared phones); the cost per user is bounded by the cap. Real heavy users trip it too |
| First steps (within 1 h, working hours) | Reply in the P2 group that you have it. The user's last week: `SELECT action_day, category, count(*), sum(amount) FROM v_earn_entries WHERE user_id = '<user id>' AND action_day >= (now() AT TIME ZONE 'Asia/Vientiane')::date - 7 GROUP BY 1, 2 ORDER BY 1;` |
| Diagnose | In tripbuddy-backend: are the posts real (varied photos, places, text)? Posting times regular to the minute? Same phone or device as other accounts (Business §5)? Other users with the same pattern? |
| Fix | Farming: suspend the account in tripbuddy-backend and take the points back by admin adjustment (second approver). A real user: nothing |
| Switch back | None (no switch). The alert resolves after a Lao day below the cap |
| Who to tell | Incident channel; support if the account is suspended; finance if points were taken back |
| After | Farming: a lesson in `docs/lessons.md`. Many real users at the cap: the product owner reviews the cap or `CapStreakDays` (P4) |

### unapproved_admin_change

Playbooks has no section for this rule yet (Spec §6 lists it; none of §4.1–4.9 is about staff
changes). There is no kill switch for staff adjustments: containment is taking the permission away.

| Step | What |
|---|---|
| Trigger | An admin entry (`type = 'admin'`: manual adjustments today) above `ADJUST_APPROVAL_THRESHOLD` [1,000] points in either direction, created today or in the previous [7] Lao days, without a second person's approval. One alert per entry; the Telegram message names the entry id and the cause, the band-breach dispatch withholds the id. Causes (`approval_problem`): `no_request` (no adjustment request applied it: written outside the staff API, or `approval_id` forged), `approval_not_required` (its request applied at once although above the threshold), `same_person` (decided by its requester), `no_approval_id`, `approval_id_mismatch` (names another request), `request_mismatch` (request's user or amount differ from the entry) |
| Impact | Points moved by staff without the second person Spec §6 requires: insider fraud, a stolen staff account or a broken approval check. The points are already in, or out of, the wallet |
| First 5 minutes | Acknowledge in Telegram. The entry and its request: `SELECT * FROM v_admin_entries WHERE entry_id = <entry id>;` then `SELECT * FROM adjustment_requests WHERE entry_id = <entry id> OR id::text = (SELECT approval_id FROM point_entries WHERE id = <entry id>);`. Several alerts at once, `no_request`, or an account you don't trust: tell the tech lead to take `bp.adjust` and `bp.approve` away from the staff member in identity; if the staff API itself is the hole, the tech lead stops it: `kubectl -n tripbuddy-points-prod scale deploy/points-admin --replicas=0` (adjustments stop; the app is unaffected) |
| Diagnose | Who and when: `SELECT actor, action, reason, created_at FROM audit_log WHERE subject_type = 'adjustment' AND subject_id = '<request id>' ORDER BY created_at;` (no rows with `no_request`: the entry did not come through the staff API; compare its `created_at` with deploys and database sessions). `approval_not_required` just above 1,000: is `ADJUST_APPROVAL_THRESHOLD` the same for `cmd/admin` and `cmd/monitor`? Run `/reconcile` (`ops/reconcile.md`): the wallet must still match the ledger. Other entries by the same requester: `SELECT * FROM v_admin_entries WHERE requested_by = '<requested_by>' ORDER BY created_at DESC LIMIT 20;` |
| Fix | Never edit `point_entries`. A wrong change: reverse it with the opposite adjustment through the two-person flow (dashboard → Adjustments, reason "reverses entry <entry id>, unapproved"); a debit that left too few points to reverse is a write-off (finance). A bug: forward fix with a test, deploy. A threshold mismatch: set the same value on both, redeploy |
| Switch back | Give the permission back, or scale `points-admin` to 1, once the cause is closed. The alert stays open (append-only ledger) until the entry's Lao day leaves the [7]-day window; acknowledged, it pages no more |
| Who to tell | Incident channel, tech lead (every P1), finance (any reversal), product owner; CTO if a staff account or the database was misused |
| After | A lesson in `docs/lessons.md`. A new legitimate writer of admin entries (write-offs, manual refunds) joins `v_admin_entries` with its approval, never an exception in the rule |

### admin_adjust_day_high

Playbooks has no section for this rule yet (Spec §6, App. A: one admin's manual adjustments above
3,000 points a day). Each request may be within the rules; the day's total is what is unusual.

| Step | What |
|---|---|
| Trigger | One admin's applied manual adjustments (as requester; both directions, with or without a second approver) sum above [3,000] points in a Lao day, for today or one of the previous [7] Lao days. One alert per admin and day; the Telegram message names the admin, the band-breach dispatch withholds the id |
| Impact | Large manual movement by one person: a planned clean-up or prize run, or abuse (alone or with the same approver) |
| First steps (within 1 h, working hours) | Reply in the P2 group that you have it. That day's entries: `SELECT e.entry_id, e.user_id, e.amount, e.created_at, e.decided_by, e.approval_problem, r.reason FROM v_admin_entries e JOIN adjustment_requests r ON r.id = e.request_id WHERE e.requested_by = '<admin id>' AND (e.created_at AT TIME ZONE 'Asia/Vientiane')::date = '<Lao date>' ORDER BY e.created_at;` |
| Diagnose | Ask the admin and their lead whether it was planned (incident clean-up, campaign prizes). Same approver every time? Same users again and again, or users linked to a vendor or creator? Any `unapproved_admin_change` open for the same entries (follow that first) |
| Fix | Planned: nothing; note it in the incident channel. Not planned: reverse wrong entries with opposite adjustments (two-person flow) and have the tech lead take `bp.adjust` away in identity |
| Switch back | None (no switch); give the permission back once cleared. The alert resolves when that Lao day leaves the [7]-day window |
| Who to tell | Incident channel; the admin's lead; finance if entries were reversed |
| After | Frequent planned runs: the product owner reviews the [3,000] limit (`AdminDayHighPoints` in `monitor.Settings`, P4) |

### review_queue_old

Playbooks has no section for this rule yet (Spec §6 P2 "oldest review item > [36 h]"; the moderator
SOP is SLA/SOP §3.2.2). The review check promises a decision within [48 h] (Spec §1.3); this alert
fires 12 h before that, as a warning. Past the due times, `review_escalated` (flagged, [48 h]) and
`review_spotcheck_late` (spot-check, [5 days] after writing) open as their own alerts.

| Step | What |
|---|---|
| Trigger | The oldest pending item of the review queue (`v_review_queue`: a flagged review waiting for a decision, or an approved review sampled for the [10%] spot-check and not yet checked) was queued more than [36 h] ago (`ReviewQueueMaxAge` in `monitor.Settings`). One alert; the message gives the age and how many items wait |
| Impact | Flagged reviews stay unpaid past the promised 48 h; spot-checks drift past the [5]-day window, after which a rejection hits unlocked points (still taken back, but more is written off). No money moves wrongly |
| First steps (within 1 h, working hours) | Reply in the P2 group that you have it. Open the dashboard → Reviews (oldest first), or: `SELECT kind, count(*), min(queued_at) FROM v_review_queue GROUP BY 1;` |
| Diagnose | Moderators absent or overloaded (over [300] items a day per moderator, Spec §4.4)? A burst of `duplicate_text` flags (one copied text, a spam wave: `SELECT text_sha256, count(*) FROM reviews WHERE status = 'flagged' GROUP BY 1 ORDER BY 2 DESC LIMIT 10;`)? Approvals refused with `EARN_PAUSED` because `earn.rule.review` or `earn.category.create` is off? |
| Fix | Ask the moderator on duty (backup: support) to work the queue oldest first (SLA/SOP §3.2.2). A spam wave: reject the copies with one reason; if it keeps coming, turn `earn.rule.review` off (`ops/kill-switches.md`): new reviews are `paused`, the queue stops growing. Switch off on purpose: decide whether to wait or reject |
| Switch back | If a switch went off: on again once the wave is over (step-up). The alert resolves when the oldest item is younger than [36 h] |
| Who to tell | P2 group; the PM if the queue cannot be cleared (SLA/SOP §3.2.2); tech lead if items look like abuse |
| After | Repeated: the PM reviews moderator staffing (Spec §4.4 "1 reviewer per 300 items a day") |

### review_escalated

Playbooks has no section for this rule yet. Spec §4.4: "If items wait > 48 h, low-risk ones (no
duplicate found, account > 30 days old, no past flags) are approved automatically; the rest are
escalated." Every flagged item in 1a was flagged because a duplicate was found (exact text or a
reused file), so none is low-risk and nothing is approved automatically: every flagged item past
[48 h] is escalated, and this alert is the escalation. `review_queue_old` warned at [36 h].

| Step | What |
|---|---|
| Trigger | At least one flagged review (`v_review_queue` kind `flagged`) was queued more than [48 h] ago (`ReviewEscalateAfter` in `monitor.Settings` = `earn.DefaultReview.FlaggedDueAfter`, the same value the dashboard's "Overdue" uses). One alert; the message gives how many and the oldest age |
| Impact | The users wait past the promised "up to 48 h" check (Spec §1.3) for points that are not paid yet. No money moves wrongly |
| First steps (within 1 h, working hours) | Reply in the P2 group that you have it. Dashboard → Reviews → Flagged: overdue items are first and marked. Or: `SELECT count(*), min(queued_at) FROM v_review_queue WHERE kind = 'flagged' AND queued_at < now() - interval '48 hours';` |
| Diagnose | As `review_queue_old`: moderators absent or overloaded, a spam wave of one `text_sha256`, or approvals refused with `EARN_PAUSED` while a switch is off |
| Fix | The senior moderator (backup: the PM) decides the overdue items, oldest due first. A spam wave: reject the copies with one reason. Switch off on purpose: decide whether to wait or reject, and tell support what users are told |
| Switch back | None of its own. The alert resolves when no flagged item is older than [48 h] |
| Who to tell | P2 group; the PM (SLA/SOP §3.2.2 escalation); support if users ask about missing review points |
| After | Repeated: the PM reviews moderator staffing. If auto-approval is wanted, the product owner first names a flag that is not a found duplicate (see intent 0050 spec) |

### review_spotcheck_late

Playbooks has no section for this rule yet. Spec §4.4: staff spot-check [10%] of approved reviews
"within [5] days of writing, so a rejection still hits locked points". Points unlock [7 days] after
writing (Spec B.1), so this alert leaves [2 days].

| Step | What |
|---|---|
| Trigger | At least one spot-check item (`v_review_queue` kind `spot_check`: an approved, paid review sampled and not yet checked) was written more than [5 days] ago (`ReviewSpotCheckLateAfter` in `monitor.Settings` = `earn.DefaultReview.SpotCheckDueAfter`; reads `written_at`, migration 00063). One alert; the message gives how many and the oldest age |
| Impact | Once [7 days] pass the points are spendable: a later rejection still takes them back, but what was spent is written off (`fraud_write_offs`), a loss instead of a clean take-back |
| First steps (within 1 h, working hours) | Reply in the P2 group that you have it. Dashboard → Reviews → Spot-check: overdue items are first and marked. Or: `SELECT review_id, written_at FROM v_review_queue WHERE kind = 'spot_check' AND written_at < now() - interval '5 days' ORDER BY written_at;` |
| Diagnose | Moderators working only the flagged tab? Late `review.created` events (written long before they arrived, so already near the due time when queued: compare `written_at` with `queued_at`)? |
| Fix | The moderator on duty decides the late spot-checks first, before their [7]-day unlock. Nothing to switch: they are already paid |
| Switch back | None. The alert resolves when no spot-check item is older than [5 days] after writing |
| Who to tell | P2 group; the PM if items will pass [7 days] undecided; finance if a rejection after unlock wrote points off |
| After | Repeated: the PM reviews moderator staffing or the [10%] sample size (`SpotCheckPercent`) |
### vendor_spike: queries for §4.7

Playbooks §4.7 is the playbook (Spec §6 P1 "vendor spike alert"). What it needs from this service:

- The hour: `SELECT r.voucher_id, r.user_id, r.received_at, s.staff_user_id, s.device_id FROM v_voucher_redemptions r JOIN voucher_scans s ON s.voucher_id = r.voucher_id AND s.result = 'redeemed' WHERE r.vendor_id = '<vendor id>' AND r.received_at >= now() - interval '1 hour' ORDER BY r.received_at;`
  (same users? one staff phone scanning everything?)
- Users on the vendor's staff list: `SELECT user_id, active FROM vendor_staff WHERE vendor_id = '<vendor id>';`
- Linked accounts and repeat users over 60 days: the weekly farming report, dashboard → Farming
  (`GET /api/v1/admin/reports/farming`, `bp.report`).
- Stop redemptions at that vendor: `scripts/kill-switch.sh set redeem.vendor.<vendor id> off "<reason>"`
  (`redeem.all` if it spreads). Until the redeem code ships these keys are stored only
  (`ops/kill-switches.md`): tell the vendor team to pause the vendor in the backend instead.
- The alert resolves when the last hour falls back under the band; an acknowledged P1 pages no more.

### vendor_day_high

Playbooks has no section for this rule yet (Spec §6 P2: "one vendor's redemptions > [3×] its 30-day
average"). It is the slow form of §4.7: more redemptions at one vendor today than usual.

| Step | What |
|---|---|
| Trigger | Redemptions at one vendor so far today (Lao) ≥ [5] and > [3×] its daily average over the previous [30] Lao days. One alert per vendor and Lao day; the Telegram message names the vendor id, the band-breach dispatch withholds it |
| Impact | Possible vendor staff farming (Spec §4.1) or a leaked code; Tripbuddy pays the vendor's share of every redeem on the vendor statement |
| First steps (within 1 h, working hours) | Reply in the P2 group that you have it. If `vendor_spike` is open for the vendor too, follow §4.7 first. Today by user: `SELECT user_id, count(*) FROM v_voucher_redemptions WHERE vendor_id = '<vendor id>' AND (received_at AT TIME ZONE 'Asia/Vientiane')::date = (now() AT TIME ZONE 'Asia/Vientiane')::date GROUP BY 1 ORDER BY 2 DESC;` |
| Diagnose | A promotion, festival or new vendor (few days of history lower the average)? The same users again, or users on the farming report (dashboard → Farming) with links to the vendor's staff? The [2] per user per vendor per 30 days limit held? |
| Fix | Explained: nothing; note it in the incident channel. Farming: as §4.7 (linked accounts join the vendor's staff list, take back by admin adjustment with a second approver, hold the vendor statement line) |
| Switch back | Only if `redeem.vendor.<id>` went off: as §4.7. The alert resolves when the Lao day ends |
| Who to tell | Incident channel; vendor team; finance if a statement line is held |
| After | Frequent false alarms: the product owner reviews the [3×] band or the [5] floor (`MONITOR_VENDOR_DAY_FACTOR`, `MONITOR_VENDOR_DAY_MIN`, P4) |

### voucher_user_day_high

Playbooks has no section for this rule yet (Spec §6 P2: "> [5] vouchers issued by one user in a
day"). Each voucher costs the user points they earned; many in a day point to a farmed balance or
codes being passed on.

| Step | What |
|---|---|
| Trigger | One user was issued more than [5] vouchers (any status, wheel prizes included) in a Lao day, today or one of the previous [7] Lao days. One alert per user and day; the Telegram message names the user, the band-breach dispatch withholds the id |
| Impact | Points converted into vouchers fast: a farmed balance cashing out, a stolen account, or codes sold or handed to a vendor |
| First steps (within 1 h, working hours) | Reply in the P2 group that you have it. That day's vouchers: `SELECT v.voucher_id, v.vendor_id, v.funded_by, v.issued_at, x.status, x.received_at FROM v_voucher_issues v JOIN vouchers x ON x.id = v.voucher_id WHERE v.user_id = '<user id>' AND (v.issued_at AT TIME ZONE 'Asia/Vientiane')::date = '<Lao date>' ORDER BY v.issued_at;` |
| Diagnose | How the points were earned (`v_earn_entries` for the user, `cap_streak` alerts)? Vouchers for one vendor, redeemed soon after by staff of that vendor (`voucher_scans.staff_user_id`)? The user on the farming report? A real traveller planning a trip spends several at once |
| Fix | Real use: nothing. Farming or a stolen account: suspend the account in tripbuddy-backend (points refuse vouchers to banned users), cancel the open vouchers through the voucher flow when it offers it, take back points by admin adjustment (second approver) |
| Switch back | None (no switch). The alert resolves when that Lao day leaves the [7]-day window |
| Who to tell | Incident channel; support if the account is suspended; finance if points were taken back |
| After | Many real users above the band: the product owner reviews the [5] limit (`MONITOR_VOUCHER_USER_DAY_MAX`, P4) |

### payout_total_mismatch

Spec §6 P1 (intent 0043). Playbooks has no section for it yet. The money for a batch leaves the bank
by hand from the export file, so the first move is to stop new files.

| Step | What |
|---|---|
| Trigger | A row of `v_payout_batch_mismatch` for a batch and problem: `export_total` (an export was refused: the file did not add up to the approved total), `lines_total`, `recorded_total`, `payout_amount` or `payout_without_batch`. The Telegram message names the batch; the band-breach dispatch withholds it |
| Impact | A transfer list or the creator cash ledger disagrees with what a second person approved: creators may be paid too much, twice, or from a file nobody approved |
| First 5 minutes | Acknowledge. Turn `payout.all` off (`scripts/kill-switch.sh set payout.all off "payout total mismatch"` or the dashboard): no batch is built, approved or exported; recording transfers already made still works. Tell Finance to stop transferring from that batch's file |
| Diagnose | `SELECT * FROM v_payout_batch_mismatch;` then the batch: `SELECT status, total_lak, approved_total_lak FROM creator_payout_batches WHERE id = '<batch>';`, its lines `SELECT user_id, gross_lak, status, cancel_cause, export_id, payout_entry_id FROM creator_payout_lines WHERE batch_id = '<batch>';`, its exports `SELECT exported_at, row_count, file_gross_lak, matched, file_sha256 FROM creator_payout_exports WHERE batch_id = '<batch>';` and its payout rows `SELECT * FROM creator_earnings WHERE kind = 'payout' AND payout_batch_id = '<batch>';`. Compare with the bank statement |
| Fix | Never edit `creator_earnings` or the payout tables. A payout row too large or paid twice: a 0045 creator cash request (`adjustment` or `fraud_deduction`) with a second person; the bank's own correction for money sent to the wrong account. A code bug: forward fix with a test, deploy |
| Switch back | `payout.all` on once the cause is fixed and Finance agrees. The alert stays open while its row is in the view (an `export_total` row stays forever: acknowledge it) |
| Who to tell | Incident channel, tech lead, Finance (always) |
| After | A lesson in `docs/lessons.md` |

## External alerts (POST /internal/v1/alerts)

Some alerts are detected by another system, which has no Telegram or SMS secrets (Tech stack §9.3,
decision T15 still open). It reports them to `cmd/api` on `POST /internal/v1/alerts`, signed with
`ADMIN_SECRET` (contract: `docs/events.md` §9); `cmd/monitor` then delivers them like its own
(opening message on the next tick, SMS after `ACK_TIMEOUT` for a P1, "resolved" message).

- Only rules in `monitor.External` are accepted (today `dead_letter` from tripbuddy-backend); any
  other is 422 `UNKNOWN_ALERT_RULE`. This service, not the caller, sets the severity and playbook.
- One alert per fingerprint (`rule`, or `rule:subject`). A repeated `firing` only moves
  `last_seen_at` and the summary: no second message. `resolved` closes it.
- The caller re-sends `firing` every [10 min] while the condition holds. An external alert not
  re-sent for `ExternalStaleAfter` ([30 min], `monitor.Settings`) is resolved by the monitor, and
  its "resolved" message adds `Not re-sent since …: check that tripbuddy-backend still reports it.`
  That message means the **reporter** may be down, not that the dead letters are gone: check the
  backend's detector and its dead-letter list.
- No band-breach dispatch for external alerts (the dispatch covers rules the monitor opens itself).

`dead_letter`: follow **Playbooks §4.6** (dead-letter item). The summary carries counts and ages
only; the items and their `rule_key`s are in the backend's dead-letter list (admin portal), never
in the alert.

```sql
SELECT id, fingerprint, summary, opened_at, last_seen_at, resolved_at
FROM monitor_alerts WHERE rule = 'dead_letter' ORDER BY id DESC LIMIT 10;
```

## Lifecycle and routing

- A breach opens one alert per `fingerprint` (rule + subject). While it stays breached only
  `last_seen_at` moves: no repeat message. When it clears, `resolved_at` is set and a "resolved"
  message goes to the same chat.
- **P1** → `TELEGRAM_ONCALL_CHAT_ID` at any hour, with an **Acknowledge** button and the runbook
  link (`RUNBOOK_URL`).
- **P2** → `TELEGRAM_P2_CHAT_ID` only 08:00–18:00, Mon–Fri. A P2 opened outside that window is
  sent when the window opens, if it is still open; a P2 "resolved" message waits for the window
  too. An alert that resolved before its opening message went out sends nothing.
- **Ack:** pressing Acknowledge sets `acked_at`/`acked_by` (`@username`, else first name, else
  `user <id>`) and edits the message
  to "Acknowledged by …". The monitor long-polls `getUpdates`; the offset is kept in
  `monitor_state`.
- **SMS escalation:** a P1 not acknowledged within `ACK_TIMEOUT` ([15m]) sends **one** SMS to each
  number in `ONCALL_PHONES`, then sets `escalated_at`. If every SMS fails, it is retried on the
  next run; if at least one went out, the alert counts as escalated and failed numbers are not
  retried (failures are logged by position, `phone_index`, never by number). No voice call yet.
- **Band breach → intent:** when an alert **opens** (not on repeats or resolves) and
  `GITHUB_DISPATCH_TOKEN` and `GITHUB_REPOSITORY` are set, the monitor sends a `band-breach`
  repository dispatch with `rule`, `severity`, `fingerprint`, `summary` and `opened_at`. Nothing
  identifying leaves the service: for rules with a subject (`cap_streak`, `unapproved_admin_change`,
  `admin_adjust_day_high`, `vendor_spike`, `vendor_day_high`, `voucher_user_day_high`) the fingerprint is the rule plus a 12-hex hash of the full fingerprint
  and the summary omits the user, entry or admin id. A failed dispatch logs a
  warning (`breach dispatch failed`) and never delays the page. Unset (dev, log sink): no dispatch.
  `.github/workflows/band-breach.yml` then diagnoses it read-only (no database access from CI) with
  the `write-intent` skill and opens a draft PR (label `band-breach`, body with `Intent:` and
  `Fingerprint:` lines) adding an `intent.md` with `Origin: monitor`, unless an open `band-breach`
  PR has the same fingerprint. Which rules feed it: `ops/bands.yaml` (`live_in: cmd/monitor`).

```sql
SELECT rule, fingerprint, severity, summary, opened_at, acked_by, escalated_at, resolved_at
FROM monitor_alerts ORDER BY opened_at DESC LIMIT 20;
```

## Environment

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `DATABASE_URL` | yes | — | as `points_app` |
| `MONITOR_SINK` | no | `telegram` | `log` writes alerts to the log (dev, compose); `telegram` needs everything below |
| `MONITOR_INTERVAL` | no | `5m` | time between rule runs |
| `ACK_TIMEOUT` | no | `15m` | P1 unacknowledged → SMS |
| `ADJUST_APPROVAL_THRESHOLD` | no | `1000` | second-approver threshold for `unapproved_admin_change`; set it to the staff API's (`cmd/admin`) value, at least 1 |
| `MONITOR_VENDOR_SPIKE_FACTOR`, `MONITOR_VENDOR_SPIKE_MIN` | no | `5`, `5` | `vendor_spike` band: × the hourly average, and the floor (redemptions in the hour); at least 1 |
| `MONITOR_VENDOR_DAY_FACTOR`, `MONITOR_VENDOR_DAY_MIN` | no | `3`, `5` | `vendor_day_high` band: × the 30-day daily average, and the floor (redemptions today); at least 1 |
| `MONITOR_VOUCHER_USER_DAY_MAX` | no | `5` | `voucher_user_day_high`: more vouchers than this to one user in a Lao day alert; at least 1 |
| `TELEGRAM_BOT_TOKEN` | telegram sink | — | bot token (never logged) |
| `TELEGRAM_ONCALL_CHAT_ID` | telegram sink | — | P1 group |
| `TELEGRAM_P2_CHAT_ID` | telegram sink | — | P2 group |
| `ONCALL_PHONES` | telegram sink | — | comma-separated Lao mobiles (`+856 20…`, `020…` or `20…`; checked at start-up; never logged) |
| `TELBIZ_CLIENT_ID`, `TELBIZ_SECRET` | telegram sink | — | Telbiz OAuth credentials (secret never logged) |
| `RUNBOOK_URL` | telegram sink | — | link in P1 messages (this file or `kill-switches.md` on GitHub) |
| `TELEGRAM_API_URL`, `TELBIZ_API_URL` | no | `https://api.telegram.org`, `https://api.telbiz.la` | override base URL (tests) |
| `LOG_LEVEL` | no | `info` | `debug`, `info`, `warn`, `error` |
| `GITHUB_DISPATCH_TOKEN`, `GITHUB_REPOSITORY` | no (both or neither) | — | both set → `band-breach` dispatch when an alert opens; `GITHUB_REPOSITORY` is `owner/name`; the token (never logged) needs permission to create repository dispatches there |
| `GITHUB_API_URL` | no | `https://api.github.com` | override base URL (tests, GitHub Enterprise) |

## Setup

**Telegram bot and groups** (once, by the bot owner — open question in the intent):
1. In Telegram, talk to `@BotFather` → `/newbot`; store the token in the vault as
   `TELEGRAM_BOT_TOKEN`. Owner: [TBD], on a team account, not a personal one.
2. Create two groups, "Points P1 on-call" and "Points P2", and add the bot to both.
3. Make sure no webhook is set (`getUpdates` and webhooks exclude each other):
   `curl "https://api.telegram.org/bot$TELEGRAM_BOT_TOKEN/deleteWebhook"`.
4. Send any message in each group, then read the chat ids (negative numbers) from
   `curl "https://api.telegram.org/bot$TELEGRAM_BOT_TOKEN/getUpdates"` → `message.chat.id`. Stop the
   monitor while you do this, or it consumes the updates.

**Telbiz SMS:** the client id and secret come from the Telbiz portal (same account as
tripbuddy-backend's OTP SMS); store them in the vault. TLS is verified. Each P1 escalation costs one
SMS per on-call phone.

**Dev:** `MONITOR_SINK=log` (the compose stack uses it) needs only `DATABASE_URL`; alerts appear
as log lines. Run from source with `make run-monitor`.

## On-call rota

| Week | Primary (SMS) | Secondary |
|---|---|---|
| [TBD] | [TBD] | [TBD] |

Open question carried from the intent: rota and phone numbers, owned by the tech lead.
`ONCALL_PHONES` is updated when the rota changes (redeploy the monitor).

## When the monitor itself is down

No messages is not the same as no problems. At start-up the monitor logs `monitor lock acquired`
(or `another monitor holds the lock; waiting`); a process that exited logs `monitor stopped` or
`monitor did not start` with the reason. Keep it running under a restart policy; a second instance
waiting on the advisory lock takes over when the first dies.
