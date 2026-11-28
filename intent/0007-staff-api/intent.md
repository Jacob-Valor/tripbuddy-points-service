# Intent: Staff API for the points dashboard
Author: zhang (Paper Plane). Origin: idea. Record: none. Status: accepted.

## Problem
Adjustments (intent 0006), kill switches and wallet lookups have no staff surface; the existing
kill-switch routes are signed with a shared secret and carry the actor in the body.

## Proposed outcome
A separate process (`cmd/admin`) with per-person staff tokens and per-route permissions, used by the
points dashboard (AdminDashboard draft 1).

## Affected users and systems
Staff (support, finance, tech), tripbuddy-backend (issues staff tokens with `aud` and `bp`), this service.

## Constraints
TechStack draft 13 T4 (EdDSA, JWKS); its own DB role (`points_admin`); the public API stays unchanged.

## Out of scope
The dashboard UI, reports (intent 0008), retiring the HMAC kill-switch routes (after the dashboard ships).

## Open questions
Staff permission names in the backend (owner: backend lead).
