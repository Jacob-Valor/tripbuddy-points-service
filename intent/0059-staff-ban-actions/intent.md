# Intent: Staff ban actions on User status
Author: backend (Paper Plane). Origin: ticket (roadmap Step 1a staff dashboard, "Freeze / ban";
follow-up of intent 0057). Record: none. Status: draft.

## Problem
Intent 0057 gave staff a read-only User status screen; banning still means leaving the points
dashboard for the backend admin. The backend's staff ban routes are now being built from
`contracts/http/backend-ban.proposal.md` (tripbuddy-backend `feature/user-ban`), so the dashboard
can offer the actions where staff already look at the user.

## Proposed outcome
Staff whose token carries `bp.ban` see, on `/users/$userId`, the backend's ban (kind, end time,
recent changes) and can ban (timed or for cheating) and unban, with a reason, from the same page.
The points sections update when the backend's `user.banned` / `user.unbanned` event arrives; the
screen says so instead of pretending.

## Affected users and systems
Support and ops staff (dashboard, `web/`); tripbuddy-backend (the three proposal routes);
`cmd/admin` only through the new `bp.ban` value in the token's `bp` list (no route).

## Constraints
Bans stay in the backend (TechStack §2): points holds no ban flag and gains no write. `bp.ban` gives
no points-side power. Clients branch on `error.code`. Times sent as UTC ISO-8601. Lao and English.
First-screen bundle ≤ 150 KB (new code in the lazy route). Must not merge before the backend PR.

## Out of scope
Forfeiting points or cancelling vouchers on a cheating ban (points side, later intent). Extending a
timed ban in place (the proposal answers `ALREADY_BANNED`). An in-page step-up prompt (the dashboard
has none; staff sign in again).

## Open questions
- Permission names `users.ban` / `bp.ban`. Owner: tech lead + backend lead.
- Field name of the GET's change list and how an unban change looks. Owner: backend lead.
