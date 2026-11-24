# Intent: Points dashboard web app
Author: zhang (Paper Plane). Origin: idea. Record: none. Status: accepted.

## Problem
Staff need screens for kill switches, adjustments, wallets, alerts and the monthly report before
Phase 1a (dashboard v1 ~Day 35); until then only `scripts/kill-switch.sh` exists.

## Proposed outcome
A React app in `web/`, embedded in `cmd/dashboard`, using the staff API with per-person tokens.

## Affected users and systems
Staff (support, finance, tech), tripbuddy-backend (sign-in and the T4 staff-token exchange).

## Constraints
AdminDashboard draft 1 §4.4–4.5 (stack, budget, look); pnpm only; Lao first; no optimistic money updates.

## Out of scope
Backend endpoints (`/auth/staff-token` is backend T4 work), payouts, vouchers, venue QR (later phases).

## Open questions
Backend staff-token endpoint name and shape (owner: backend lead, T4).
