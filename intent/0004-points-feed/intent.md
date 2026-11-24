# Intent: Pull feed of ledger entries for the backend
Author: zhang (Paper Plane). Origin: idea. Record: none. Status: accepted.

## Problem
The backend cannot tell a user "you earned 10 points" or show points history without asking this
service per user. Option A (TechStack draft 13, T20) chose a pull feed so this service never calls
the backend.

## Proposed outcome
The backend polls one signed endpoint and gets every ledger change in order, exactly once per id.

## Affected users and systems
tripbuddy-backend (reader, notifications), this service (read-only endpoint).

## Constraints
Read-only; no new table; same HMAC as the event relay; no money movement.

## Out of scope
Push delivery, consumer-side storage (backend PR), staff adjustments' content (intent 0006).

## Open questions
None.
