# Intent: Staff adjustments with a second approver and an audit log
Author: zhang (Paper Plane). Origin: idea. Record: none. Status: accepted.

## Problem
Support and finance cannot correct a balance (lost points, prizes, fraud) without SQL on production.

## Proposed outcome
Staff request an adjustment with a reason; large ones need a second person; every step is in an
append-only audit log; the ledger stays the only way balances change.

## Affected users and systems
Staff (points dashboard), finance, this service (ledger, new tables).

## Constraints
Money rules in AGENTS.md: append-only entries, balance never below 0, unique `rule_key`. Reward
Mechanism: second approver at [1,000] points.

## Out of scope
HTTP routes and the dashboard (intents 0007, later web work).

## Open questions
Threshold value (owner: finance).
