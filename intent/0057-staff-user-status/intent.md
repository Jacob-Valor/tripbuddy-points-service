# Intent: Staff user status (freeze / ban view)
Author: backend (Paper Plane). Origin: ticket (roadmap Step 1a staff dashboard, "Freeze / ban"). Record: none. Status: draft.

## Problem
Spec §6 "Admin tools" puts "freeze or ban" in the points dashboard. When a user asks support "why
don't I get points?" or "why can't I use my voucher?", staff have no screen that answers it: the
reasons are spread over five tables (ban, earn eligibility, deletion, age, test group) plus the
wallet, and only a database query shows them. Bans themselves are owned by tripbuddy-backend
(TechStack §2: source of truth for users and ban / delete status); points only learns them from the
signed `user.banned` / `user.unbanned` events (T4, T37). The backend repo is not available here, so
its ban endpoint cannot be seen or tested.

## Proposed outcome
Staff with `bp.read` open "User status" in the points dashboard, type a user id and see, in one
view: banned or not (and since when points knows), earn eligibility, a pending deletion and the day
its points are forfeited, the user's 13+ / 18+ status on today's Lao date (never a birth date),
test group membership and until when, and the wallet. Each section says "no record" when points
holds none. The screen links to the user's wallet. Banning and unbanning stay in the backend
admin; this repo writes the contract the backend must offer so the dashboard can call it later.

## Affected users and systems
Support and ops staff (dashboard); `cmd/admin` (new read route); tripbuddy-backend (proposal for a
staff ban endpoint); this service's dashboard (`web/`).

## Constraints
Read only: no route here changes a ban (points is not the source of truth). AGENTS.md "Real and
complete": no call to a guessed backend endpoint. No birth date leaves the service. Ages on the Lao
date. First-screen bundle budget 150 KB (the new screen is lazy). Phase: 1a.

## Out of scope
Ban, timed ban and unban actions (backend; proposal in `contracts/http/backend-ban.proposal.md`).
Forfeiting points or cancelling vouchers on a cheating ban (Spec §3.2; needs the ban kind from the
backend). A staff voucher list (on the voucher-staff branch, not this base).

## Open questions
- Ban / unban endpoint, permission and step-up in the backend. Owner: tech lead + backend lead.
- Is "points holds no row at all" a 404 or an empty 200? Assumed 404. Owner: tech lead.
