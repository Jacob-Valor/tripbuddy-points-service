# Intent: Consume user.banned / user.unbanned and freeze a banned user's earning
Author: backend (Paper Plane). Origin: ticket (draft 16 decisions T4 and T37). Record: none. Status: draft.

## Problem
Points has no idea a user is banned. App tokens live 120 min and points checks no ban or session
(Tech stack draft 16 §5.1, "Points check"), so a banned user keeps earning post points, and from 1a
could spend them, until the token expires. Draft 16 T4 requires the points `user.banned` consumer
**before 1a** ("money paths refuse at once via `user.banned`", FACTS "Revocation worst case").
Ordering is not guaranteed (`docs/events.md` §2), so a late `user.unbanned` could undo a newer
`user.banned` unless user events are ordered: T37 adds a per-user `version` that only goes up, and
consumers ignore an older one.

## Proposed outcome
The backend sends `user.banned` and `user.unbanned` with `event_id` and a per-user `version`. Points
stores the latest status per user under the version guard. While a user is banned, their posts earn
nothing (outcome `user_banned`), and the refusal is stored like every other outcome so the monitor
and the report can count it. After an unban later posts earn again; posts refused while banned are
never paid, the same rule as a kill switch. The 1a voucher redeem is written to check the same
status.

## Affected users and systems
Banned users (no post points while banned); tripbuddy-backend `events` module (T6: produces both
events with `version`); this service (event handler, ledger, one table); the 1a voucher work (must
read the status); payments, the other consumer of T37 (not this repo).

## Constraints
Money rules (AGENTS.md): no ledger entry, no wallet change, no feed item from these events. Same
dedupe as `post.created` (`event_id` + payload hash). Any delivery order. Runtime role gets only
the grants it needs. Phase: before the 1a switch-on (Decisions draft 16 line 25).

## Out of scope
The backend producer (tripbuddy-backend PR, T6). Spending and voucher redeem (1a, not built). Taking
back points earned before the ban. `user.deleted` (anonymisation, Tech stack §11). Staff tokens of
banned staff (identity ID18).

## Open questions
None.
