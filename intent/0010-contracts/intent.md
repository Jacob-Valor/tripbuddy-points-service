# Intent: Machine-readable contracts and docs/openapi.json
Author: zhang (Paper Plane). Origin: org standard. Record: none. Status: accepted.

## Problem
Routes and events are described only in prose (`docs/events.md`, AGENTS.md). The org check B01 needs
`docs/openapi.json`; consumers must pin a contract (K01/K02); nothing fails when code and docs drift.

## Proposed outcome
`contracts/` holds OpenAPI for both processes, event schemas and vectors; tests fail on drift.

## Affected users and systems
tripbuddy-backend (relay, feed reader), the dashboard (`web/`), this service.

## Constraints
TripBuddy repo-structure draft 1 (producer owns `contracts/`, consumers pin `contracts/upstream/<producer>/`).

## Out of scope
Client code generation; the backend's own `contracts/` folder.

## Open questions
None.
