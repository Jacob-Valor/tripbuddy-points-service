# Spec: Daily streak, Day 7 bonus and free freeze (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §1.1, Appendix A), write-intent.

## Requirements
1. `POST /internal/v1/events` accepts type `app.opened` (schema
   `contracts/events/app.opened.v1.schema.json`): `data.user_id` (required, non-empty),
   `data.foreground_seconds` (required integer ≥ 0), `data.phone_verified` (required boolean),
   optional `phone_id`, `device_id` (1–128 bytes). Envelope, HMAC (`EVENTS_SECRET`), `occurred_at`
   window [5 min] / [7 days], `event_id` dedupe as `post.created`. Bad data → 422
   `VALIDATION_ERROR`, nothing stored.
2. Counted open (Spec §1.1, Appendix A): `foreground_seconds` ≥ [3]. Otherwise outcome
   `not_counted`, nothing decided.
3. The streak day is the Lao date (Asia/Vientiane) of `occurred_at`, the time the backend received
   the session. Each user's Lao day is decided at most once (`streak_days`, unique (user, day)); a
   later open that day → `already_processed`; an open for a day before the latest decided day →
   `stale_day`; neither moves anything.
4. Refusals, in the post order: kill switch `earn.rule.streak` or `earn.category.daily` off →
   `paused`; then `user_banned`; then `not_eligible`; then `phone_unverified`. A banned or
   not-eligible user's day is stored as `refused` (not a streak day, never paid later); an
   unverified phone stores nothing; a paused day of a verified, unbanned, eligible user is a counted
   streak day with 0 points and no Day 7 bonus (never paid later).
5. Streak: the first counted day is Day 1; the next Lao day continues the run (Day n+1). Missed days
   since the last streak day are walked oldest first: each is saved by the free freeze of its ISO
   week (Monday–Sunday on Lao dates) when that week's is unused, else by a bought freeze (held,
   max [2]); a saved day is a streak day (`kind = saved`) with 0 points. If any missed day cannot be
   saved, no freeze is used and the open is Day 1. The free freeze does not carry over. A refused
   day (banned or not eligible) is a missed day no freeze can save, as it is decided already: a
   refused day since the last streak day breaks the run, with no freeze used **[proposal]**.
6. Points: a counted day pays [5]; a run reaching a multiple of [7] (Day 7, 14, …) pays [20] more
   and sets the Day 7 mark (`streak_days.day7`, the wheel's extra spin, Phase 2). A saved day pays
   nothing, also when it is the 7th. Both count toward the daily cap [150] (category `daily`): the
   +5 first, the bonus from what room is left; 0 left → `daily_cap_reached` (the day still counts).
7. Entries: `earn`, category `daily`, `funded_by` `tripbuddy`, not locked, source `streak` /
   `{lao date}`, `rule_key` `streak:{lao date}:earn:{user_id}:1` (reason `Streak`) and `…:2`
   (reason `StreakDay7`), written by `Service.PostEntry` (wallet, activity, funder shadow and the
   `habit` budget draw when the shadow is on).
8. `EventResult` for `app.opened`: outcome, `amount` (5, 25 or less under the cap), `rule_key` and
   `entry_id` of the +5 entry, `action_day`, `streak_day`, `freezes_used`, `day7`.
9. `GET /api/v1/buddy-points/streak` (Bearer user token) returns for today's Lao date: `today`,
   `streak_days` (the live run; missed days the next open would save count; a run no freeze can save
   is 0), `cycle_day`, `counted_today`, `free_freeze_available` (this week's, after pending saves),
   `bought_freezes`, `next_open_is_day7`, `reminder_due`.
10. `GET /internal/v1/streak-reminders?after=&limit=` (HMAC `EVENTS_SECRET`) lists, in `user_id`
    order, the users with a live run of [2]+ days and nothing decided today: `{day, items: [{user_id,
    streak_days}], next_after, more}`; `more` is true when the page was full (the next page may
    have users even when this one's items are empty), false at the end; limit 1–500, default 100,
    else 422. The backend sends the push at
    8 PM Lao and applies the user's push setting.

## Design
- Pure rules `internal/earn/streak.go`: `StreakSettings` (in `earn.Default.Streak`), `Advance`,
  `Status`, `StreakPoints`, `StreakRuleKey`, `WeekStart`, outcomes `not_counted`, `stale_day`.
- `internal/ledger/streak.go`: `prepareAppOpened` (validation, switches before the transaction),
  `applyAppOpened` (wallet lock → state → refusals → saved rows → `PostEntry` ×1–2 → day row →
  result), `Streak`, `StreakReminders`. Ports: `StreakTx` (`StreakState`, `InsertStreakDay`), `Repo`
  (`StreakState`, `StreakCandidates`).
- Migration `00053_streak_days.sql`: append-only `streak_days` (PK (user_id, version), unique
  (user_id, lao_day), `kind` counted/saved/refused, `outcome`, `streak_day`, `freeze_used`,
  `bought_freezes` 0..2, `day7`, `points`, `entry_id`, `bonus_entry_id`, `event_id`; CHECKs tie
  kind, outcome, freeze, points and entries); index (lao_day, user_id); triggers refuse UPDATE,
  DELETE, TRUNCATE. `db/roles.sql`: `points_app` SELECT, INSERT.
- Queries (`db/queries/ledger.sql`): `StreakState`, `InsertStreakDay`, `StreakReminderCandidates`.
- Routes: `internal/ledger/handler/streak.go`; `public/router.go` mounts the user route behind
  `RequireUser` and the reminders in the `signed` table.
- Contracts: event schema + 5 vectors; `contracts/http/api.openapi.json` (two paths, `Streak`,
  `StreakReminderPage`, `EventResult` fields and outcomes, request `oneOf`); `make openapi`.
- No new kill-switch key (both match the key grammar). Migration 00064 seeds `earn.rule.streak`
  **off** (a missing key counts as on; precedent `earn.rule.sponsor_activity`, 00028): nothing pays
  until a person turns it on after acceptance **[proposal]**. `earn.category.daily` is not seeded:
  it is the existing category switch (on develop no rule writes `daily` yet; it covers every future
  daily rule), so it stays an incident switch, not one rule's launch gate.

## Money and security check
- Rule 1 append-only: entries via `PostEntry`; `streak_days` has its own triggers.
- Rule 2 never below 0: credits only.
- Rule 3 unique `rule_key`: `event_id` dedupe, then one `streak_days` row per (user, Lao day) read
  under the wallet lock, then `PostEntry`'s prior-posting check and the `rule_key` UNIQUE.
- Rule 4 one transaction: event row, wallet lock, saved rows, entries, wallet, shadow, day row,
  stored result.
- Rule 5 integers; rule 6 Lao day of `occurred_at`, times UTC. Rule 7: not locked (Spec B.1).
  Rule 9: an earn sets `last_activity_at`; an open without an earn does not.
- Who: events only from the relay with `EVENTS_SECRET`; the reminder list with the same secret; a
  user reads only their own streak (`sub`).

## Areas of concern
- Paused day keeps the streak with 0 points — assumed, to confirm (product owner).
- A saved 7th day pays no Day 7 bonus and sets no Day 7 mark; the next counted day starts cycle day
  1 — assumed, to confirm (product owner).
- A gap the freezes cannot fully save uses no freeze — assumed, to confirm (product owner).
- Week = ISO week Monday–Sunday on Lao dates; the free freeze belongs to the missed day's week —
  assumed, to confirm (product owner).
- Day = Lao date of `occurred_at`, set by the backend when it receives the session; a late delivery
  for a day before a decided one is `stale_day` and cannot save a streak afterwards — assumed, to
  confirm (product owner + backend).
- A day refused by the account lifecycle (`deletion_pending`, `under_age`, `age_unknown`,
  `test_group`, intents 0052-0054) is stored as refused like a ban: no points, not a streak day, a
  missed day for the streak, also while paused — assumed, to confirm (Product).
- Banned / not-eligible days are stored as refused and count as missed days no freeze can save
  (the day already has its row): the next open is Day 1 — **[proposal]**, the conservative option
  (no freeze spent on a day the user could not earn); to confirm (product owner).
- The 8 PM list counts as "not opened today" only opens the service decided (counted, refused);
  a short or unverified open does not stop the push — assumed, to confirm (product owner).
- Bought freezes (max [2]) are modelled, never bought (Phase 1b) (product owner + Finance).

## Open questions carried from intent.md
See intent.md "Open questions" (paused day, saved 7th day, broken gap, day source, session report).
