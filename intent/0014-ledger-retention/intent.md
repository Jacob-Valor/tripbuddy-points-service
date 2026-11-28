# Intent: Inbound payload retention and the history index
Author: backend (Paper Plane). Origin: ticket (database review of draft 16). Record: none. Status: draft.

## Problem
A database review of draft 16, on a throwaway Postgres 17 with 2 M ledger entries, 10k users and
2 M inbound events, found:
- **#1 (High):** TechStack §11 says the raw `inbound_events` payload is nulled after [90 days],
  keeping the id and hash, by a points job. No such job exists, and `inbound_events.payload` is
  `jsonb NOT NULL` (migration 00001), so the job would fail on its first row.
- **#4 (Low):** the history query `UserEntries` (`user_id = $1 AND id < $2 ORDER BY id DESC LIMIT n`)
  reads every row of the user through `point_entries_user_day_idx`, then sorts. A heavy user's
  history page gets slower with every entry.
- **#6 (Medium):** `inbound_events` grows forever (296 MB per 2 M rows), most of it raw bodies.

## Proposed outcome
Raw bodies older than [90 days] are dropped every day; duplicates of old events are still answered
the same way. The history page reads only the rows it returns.

## Affected users and systems
tripbuddy-backend (event relay: duplicate answers must not change), this service (schema, a new
daily job), ops (CronJob, runbook). App users see the history page unchanged, only faster.

## Constraints
Money rules (AGENTS.md): a retry or duplicate never pays twice, so rows and hashes stay; only the
body goes. The job must not hold long locks on `inbound_events` (the event path writes there).

## Out of scope
Deleting old `inbound_events` rows; shrinking the table file (`pg_repack`); the Phase 1a money
tables (review #2, separate work).

## Open questions
None.
