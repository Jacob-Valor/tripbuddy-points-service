# Intent: Daily streak, Day 7 bonus and free freeze (1a core loop)
Author: points service (Paper Plane), from the 1a roadmap item "Streak / Day 7" (Business §10.1
"1a — Small core loop: Streak + Day 7 bonus + free freeze …"). Origin: idea. Record: none.
Status: draft.

## Problem
Spec §1.1: "Opens the app → 'Day 3 streak · +5 points' · First counted open today → +5 … 1 free
freeze per week, used automatically on the first missed day … Missed a day, no freeze → 'Day 1' …
8:00 PM push: 'Your {N}-day streak ends at midnight' (streaks of 2+ days, app not opened today) …
Day 7 → +20 + extra spin, new 7-day cycle." Business §3: the streak is the casual user's main reason
to come back, and the first reward depends on it (a daily user reaches the first voucher around day
33: 165 streak + 80 Day 7 points). TechStack §3.10 lists "Daily streak (+5) and Day 7 (+20) —
counted open [proposal] — daily — 1a, not built". Today the service has no streak: no event carries
an app open, `earn.rule.streak` / `earn.category.daily` stop nothing, the app has nothing to show,
and the backend has no list for the 8 PM push.

## Proposed outcome
The backend tells the service about each app session (a signed event, like posts). The first
counted open of a user's Lao day pays +5, consecutive days build a streak, every 7th streak day pays
+20 more and records the Day 7 mark the Lucky Wheel will use, one free freeze per week saves the
first missed day automatically, and a missed day with no freeze starts again at Day 1. The app reads
the user's streak (day count, today counted, freeze left); the backend reads who is due the 8 PM
push. A retry or a second open the same day never pays twice.

## Affected users and systems
App users (streak screen, +5/+20 in History, push at 8 PM); Finance (daily points are in the
monthly report as category `daily`, TripBuddy-funded, the `habit` budget in shadow); on-call (two
switches become live); tripbuddy-backend (new outbox event `app.opened`, a signed read for the 8 PM
push, push sending itself); this service (ledger module, earn rules, one migration, contracts,
docs). Staff API and dashboard unchanged.

## Constraints
Money rules (AGENTS.md, skill `ledger-money-rules`): append-only, unique `rule_key` per Spec B.1
(`streak:2026-12-01:earn:42:1`), one transaction under the wallet lock, integers, Lao day. Streak and
Day 7 points are not locked and count toward the [150]/day cap (category `daily`). Refusal order as
posts: kill switch → `user_banned` → `not_eligible`. Migration number 00033 only. Launch freeze 17
Dec.

## Out of scope
Buying freezes (Phase 1b: the held count is modelled, never increased), the Lucky Wheel spin
(Phase 2: only the Day 7 mark is stored), sending the push and the user's push setting (backend),
the app's session timer (app), streak analytics events (Appendix C `streak_counted / frozen /
broken`, backend from the event results).

## Open questions
- Product owner: does a day paused by a kill switch keep the streak (built: yes, 0 points)?
- Product owner: a saved (frozen) 7th day pays no Day 7 bonus (built), or should the next counted
  day pay it?
- Product owner: a missed run of days the freezes cannot all save uses no freeze (built).
- Product owner + backend: "the server receives on that Lao date" — the day is the Lao day of
  `occurred_at` = when the backend received the session (built).
- Backend: when the app reports a session (after [3 s] in the foreground, once per session).
