# Intent: Kill switches and transaction monitor
Author: zhang (TripBuddy). Origin: idea. Record: BuddyPoint draft 11 Spec §6, Business §5 "Something goes wrong". Status: draft.

## Problem
Points can now be earned, but nobody can stop a broken or abused rule without a code release, and
nobody is told when points flow wrongly. A bug at night (e.g. a post paying +100) would run until
someone notices by hand. Draft 11 puts both in Phase 0a (live at Day 5).

## Proposed outcome
- An admin can switch off one earn rule or one earn category at once, with a reason, with no app
  release; every change is logged with who and why. While off, the action still works but earns 0,
  and the points are not paid back later.
- A monitor checks the ledger every [5] minutes. Urgent (P1) breaches go 24/7 to a Telegram on-call
  group with an Acknowledge button; if nobody acknowledges within [15] minutes, the on-call phone
  gets an SMS (Telbiz). Warnings (P2) go to a second Telegram channel in working hours.

## Affected users and systems
On-call engineers, admins (through tripbuddy-backend / admin portal), finance (ledger mismatches),
this service, Telegram, Telbiz SMS.

## Constraints
Money rules in AGENTS.md. Admin roles live in tripbuddy-backend, so admin actions arrive as signed
internal calls, not user JWTs. Detection is deterministic (no model). One monitor instance at a time.

## Out of scope
Rules that need vouchers, admin adjustments or payouts (none exist yet); the admin portal screen;
voice-call fallback (decision #17).

## Open questions
- Who is on the first on-call rota, and which phones get the SMS?
- Telegram bot and group: who creates them and holds the token?
