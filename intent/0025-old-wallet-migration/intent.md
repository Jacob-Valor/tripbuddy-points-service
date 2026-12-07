# Intent: Old wallet migration (×10)
Author: backend (Paper Plane). Origin: ticket (build plan draft 16, Wed 2 Dec; Points lane P0 "Old
wallet migration (×10)"). Record: none. Status: draft.

## Problem
The parked backend points code kept balances in `buddy_point_wallets` / `buddy_point_transactions`
at 1 point = 100 LAK, and paid creators in points (`SCAN_CREATOR_SHARE`, `GO_WITH_BONUS`). Buddy
Point keeps points in this service's ledger at 1 point = 10 LAK and pays creators in cash
(Business §12.2, Spec B.0, B.3). Until the old balances are carried over, any user who had points
loses them at launch, creators lose what they were credited, and finance has no opening liability.
How many rows exist is unknown: Spec D.6 has only run on the development database (33 users).

## Proposed outcome
Every old wallet keeps its LAK value: its non-creator points × 10 land in the ledger as one entry
the user sees as "Points converted to the new Buddy Point value", and its creator points become
opening creator cash. Finance gets totals before anything is written and a per-user check (Spec
B.0 step 4) after; any mismatch stops the release. A second run never pays twice.

## Affected users and systems
App users with old balances (History, wallet, expiry clock); creators with old creator points
(`creator_earnings`); finance (liability, creator cash owed, the `lak_value` vs 100 LAK difference);
on-call (the import must not page the spike rules); tripbuddy-backend (export from a read replica,
then B.0 step 5 and read-only tables: backend lane); this service (migration, import command,
runbook).

## Constraints
Money rules (AGENTS.md): append-only ledger, unique `rule_key`, one transaction per user, integers,
Lao day. The points service never connects to the backend database. Spec §6: points_spike excludes
source_type `migration`. Phase 0a, one release, before the 17–23 Dec launch (T39).

## Out of scope
B.0 step 5 (`points_per_lak = 0.1`, `creator_bonus_lak = 0`) and making the old tables read-only
(backend lane); the creator cash module and its payout (0b); a History text for `migration_x10`
(app/backend).

## Open questions
- Finance: Decision #13 is open ("Converting old points, if D.6 finds any"). This builds B.0 as
  written; finance confirms before `-apply` runs on production.
- Tech lead: B.0's mechanism is a [proposal] decided with T6 ("signed `migration` events or a
  `cmd/migrate` import step"). This picks a CSV import command; T6 is open.
- Ops: D.6 has not run on production data; if `buddy_point_transactions` is empty the import is
  skipped.
