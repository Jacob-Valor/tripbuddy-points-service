# Intent: Phone and device ids on ledger entries
Author: zhang (Paper Plane). Origin: spec gap. Record: none. Status: accepted.

## Problem
Spec B.1 (draft 13) lists `phone_id` and `device_id` on every entry; the built table has `user_id`
only, so the 1a anti-fraud checks (one phone or install farming points) have no data.

## Proposed outcome
Entries store the ids the backend sends with `post.created`, starting now, before 1a needs them.

## Affected users and systems
tripbuddy-backend (sends the fields), this service (columns), later the 1a fraud rules.

## Constraints
Expand-only migration; events without the ids still earn (the app ships them later).

## Out of scope
Rules that use the ids (1a), the backend change.

## Open questions
What `phone_id` refers to in the backend (owner: backend lead).
