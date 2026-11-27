# Intent: Only users and creators earn Buddy Points (consume user.earning_changed)
Author: backend (Paper Plane). Origin: ticket (owner rule 2026-11-27). Record: none. Status: draft.

## Problem
The owner ruled on 2026-11-27 that **only users and creators earn Buddy Points**. Admins (staff
accounts) never earn, and anyone who is an active member (owner, admin or staff) of a vendor or
sponsor earns no Buddy Points at all while the membership is active, even though they also have a
normal app account. Points today pays every author whose post meets the earn rule: it has no idea
who is staff or a vendor/sponsor member. Identity owns roles and memberships, so points cannot
work this out itself.

## Proposed outcome
Identity sends `user.earning_changed` (`user_id`, `can_earn`, `reason`, `version`) whenever a
user's eligibility changes. Points stores the latest value per user under the same per-user version
guard as `user.banned` (T37; identity's `accounts.status_version` is shared by both). While
`can_earn` is false, the user's posts earn nothing (outcome `not_eligible`), stored like every
other outcome so the monitor and the report can count it, and never paid later, the same rule as a
kill switch or a ban. A user with no row can earn. The 1a voucher spend must check the same value.

## Affected users and systems
Staff accounts and vendor/sponsor members (no post points while not eligible); identity (produces
the event with `version`); this service (event handler, ledger, one table); the 1a voucher work
(must read the eligibility).

## Constraints
Money rules (AGENTS.md): no ledger entry, no wallet change, no feed item from the event. Same
dedupe as `post.created` (`event_id` + payload hash). Any delivery order. Runtime role gets only
the grants it needs. A ban wins over `not_eligible` when both apply. Phase: before the 1a
switch-on.

## Out of scope
The identity producer. Spending and voucher redeem (1a, not built): only recorded as a requirement.
Taking back points earned before the change.

## Open questions
None.
