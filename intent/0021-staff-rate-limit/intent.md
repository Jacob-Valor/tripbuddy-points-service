# Intent: Per-staff-user rate limit in the staff API
Author: backend (Paper Plane). Origin: ticket (draft 16, T35). Record: none. Status: built (#8, 2026-11-28).
Numbered 0018 until 2026-12-01 (it clashed with 0018-earn-eligibility); PR #8 links the old number.

## Problem
Points has no rate limit in code (TechStack draft 16 §5 "No rate limit in points code"; FACTS
"Limits (T35)"). The staff API (`cmd/admin`) is guarded only by the `points-staff` ingress (5 rps,
IP allow-list still pending D2). A stolen staff token or a stuck script can send writes (adjustments,
approvals, kill switches) as fast as the ingress lets it, and the ingress counts per host, not per
staff user. T35 asks for a staff API limit in code before 1a.

## Proposed outcome
Each staff user (the verified token's `sub`) has a write budget and a separate read budget. Over a
budget the API answers 429 in the backend's envelope (`RATE_LIMIT_EXCEEDED`, `Retry-After`), so the
dashboard shows a clear message and other staff are unaffected.

## Affected users and systems
Staff using the points dashboard; this service (`cmd/admin`, config, contract); ops (dashboard
runbook). App users, tripbuddy-backend and `cmd/api` see nothing.

## Constraints
No Redis in points (T26): the buckets live in process memory, so the limit is per pod. Values are
proposals and become env with these defaults: writes [10] per minute with a burst of [5], reads
[120] per minute. Memory must stay bounded. Unauthenticated calls stay the ingress's job.

## Out of scope
The public wallet API (revisited at Phase 1a vouchers, TechStack §5). An exact limit across pods.
Dashboard handling of 429 beyond showing the server's message.

## Open questions
None.
