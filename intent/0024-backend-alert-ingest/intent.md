# Intent: Alerts reported by tripbuddy-backend (dead letter > 1 h)
Author: backend (Paper Plane). Origin: ticket (build plan draft 16, Tue 1 Dec; Feature Inventory
"Alert: dead letter > 1 h" and "Backend alert path (T15)"). Record: none. Status: draft.

## Problem
Spec §6 lists "any dead-letter item older than [1 h]" as a P1 alert (Appendix A "P1 dead-letter
age 1 h"), with Playbooks §4.6 for on-call. The dead-letter list lives in tripbuddy-backend
(`docs/events.md` §2: "This service keeps no dead-letter"), so the points monitor cannot see it, and
the backend has no Telegram bot, no on-call routing and no SMS. Tech stack §9.3 (T15, proposal)
gives such alerts one path: the backend calls `POST /internal/v1/alerts` on points, signed with
`ADMIN_SECRET`, and points owns the bot, fingerprint dedupe, P1/P2 routing and SMS. That endpoint
does not exist. Today a dead letter waits until someone opens the admin portal; the user is missing
points (or kept points they should lose) until then.

## Proposed outcome
When the backend reports a dead letter older than 1 h, on-call gets the same P1 page as any points
alert: Telegram message with the Playbooks §4.6 line and Acknowledge button, SMS after 15 min
unacknowledged, a "resolved" message when the backend says it cleared. A repeated report never
pages twice; a backend that stops reporting cannot leave the alert open forever, and on-call is
told that the reporter went quiet rather than that the problem is gone.

## Affected users and systems
On-call (Telegram P1 group, SMS); tripbuddy-backend (new caller, backend lane); this service
(`cmd/api` new signed route, `cmd/monitor` lifecycle, `ops/`, contract). App users, vendors,
creators and finance see nothing directly; they benefit from faster dead-letter handling (Spec §6:
handled within 24 h).

## Constraints
No money path: nothing touches the ledger. Signed internal call like the kill switches
(`ADMIN_SECRET`, HMAC with nonce, `docs/events.md` §3). Points, not the caller, decides severity
and playbook; only allowlisted rules. No alert without a playbook (T38). No user ids or phone
numbers in alert text. Prefer no migration: `monitor_alerts` already has fingerprint dedupe.

## Out of scope
The backend side: detecting dead letters older than 1 h, calling this endpoint and re-sending
while it fires (backend-lane task, with the outbox/relay of T6). Other backend-detected alerts named
in Tech stack §9.3 (relay paused, shared venue QR) until their rules are agreed. Replay command for
dead items (Playbooks §4.6 "to build").

## Open questions
- Tech lead: T15 is open (Decisions.md, due at launch 17–23 Dec). This intent builds the proposal
  as written; if T15 lands elsewhere (e.g. Grafana alerting), the route is removed.
- Product owner: "older than [1 h]" is read as "dead-lettered more than 1 h ago" (`dead_at`), since
  an item reaches dead-letter only after a day or more of retries. Confirm.
- Backend lane: the detector, its [10 min] re-send interval and the summary wording (counts and
  ages only).
