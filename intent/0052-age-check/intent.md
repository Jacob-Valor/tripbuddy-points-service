# Intent: Age check for earning and spending (13+ / 18+)
Author: backend (Paper Plane). Origin: ticket (roadmap Step 1a "Age check (13+ / 18+)"). Record: none. Status: draft.

## Problem
Spec §3.3 and FACTS set age limits: Buddy Point and the Lucky Wheel are 13+, sponsor games and
creator cash are 18+. Points has no idea how old a user is: it pays any author whose post meets
the earn rule, and the voucher spend (another 1a branch) has rewards with a `min_age` it cannot
check. The birth date lives in tripbuddy-backend (later identity).

## Proposed outcome
The backend sends `user.age_changed` whenever a user's birth date is set, changed or removed,
carrying only the dates the user turns 13 and 18 (never the birth date itself). Points stores the
latest per user under the per-user version guard (T37). An earn on a Lao day before the 13th
birthday answers `under_age`; a sponsor campaign action before the 18th birthday answers
`under_age`; with no birth date on file the earn answers `age_unknown` (Spec: users without a DOB
are asked once before their first earn), behind a setting. One reusable ledger check serves every
earn rule and the voucher spend.

## Affected users and systems
Users under 13 (no points), under 18 (no sponsor game points), users with no birth date on file;
tripbuddy-backend (producer); this service (event handler, earn refusal, one table); the voucher
spend branch (calls the check with the reward's `min_age`).

## Constraints
Money rules (AGENTS.md): the event writes no entry and moves no wallet. Store the least personal
data that answers the rule. Same dedupe and `occurred_at` window as the other user events. The
refusal is read inside the write transaction after the wallet lock and is never paid later. Lao
date for "today". Phase: before the 1a switch-on.

## Out of scope
The backend producer and the "ask once" screen. Creator cash (18+, not built). Taking back points
earned before an age became known.

## Open questions
- Unknown birth date: refuse (Spec rule) or allow until the backfill is done? Default refuse,
  switchable (`EARN_AGE_UNKNOWN`). Owner: Product + Legal.
