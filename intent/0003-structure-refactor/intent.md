# Intent: Package per area before vouchers and adjustments
Author: zhang (TripBuddy). Origin: idea (architecture review 2026-11-23, 8/10). Record: none. Status: draft; code written after plan (2026-11-23).

## Problem
The review found the structure will strain when vouchers and admin adjustments arrive: one
`ledger.Service` holds posting, wallet and kill switches (13 `Tx` methods); the monitor queries ledger
tables directly; reconcile logic sits in `cmd/migrate`; one flat sqlc package serves every area; the
architecture test misses several import directions; monitor config lives in `cmd/`; `make check`
differs from CI; 11 references point at draft 11 although draft 12 is current.

## Proposed outcome
Same behaviour, new shape: one package per area (ledger, killswitch, monitor; later adjustment,
voucher) with its own port, Postgres adapter and sqlc package; the monitor reads only views owned by
the ledger; `cmd/*` only wire; the forbidden imports are a table in the architecture test.

## Constraints
No change to any API, event, outcome, error code or money rule. Every existing test keeps passing
(moved or renamed is fine). Migrations 00001–00005 are not edited; new ones are added.

## Out of scope
Trimming AGENTS.md team sections (org standard requires them). New features.
