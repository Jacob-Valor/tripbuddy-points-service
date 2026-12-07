# Plan: Funder accounts, step 2 (from spec.md 2026-12-07)
Status: PR A built (pure rules); PR B planned. Accepted by: <product owner>, <tech lead>, <date>.

## Files that change
PR A (`feature/funder-accounts-rules`):
- `intent/0028-funder-accounts/{intent,spec,plan}.md`.
- `internal/ledger/accounts.go` (keys, `Move`, `ValidateMoves`), `spendrule.go` (`RuleVersion`,
  `Order`, `Spend`, `Take`, `DrawMoves`), `slices.go` (`HomeSlice`, `PickSlice`).
- `internal/ledger/accounts_test.go` (table tests).

PR B (`feature/funder-accounts-shadow`, stacked on A):
- `db/migrations/00021_funder_accounts.sql`, `db/roles.sql`, `db/queries/ledger.sql` → `make sqlc`.
- `internal/killswitch/killswitch.go` (key grammar), `db/vocabulary_test.go` (reads the latest
  migration that sets the grammar).
- `internal/ledger/shadow.go` (new): `FunderTx` port, `applyShadow`; `repo.go`, `service.go`
  (`preparePost` reads the switch with the earn switches; `applyPost` calls the shadow),
  `adjust.go`, `reconcile.go`; `internal/ledger/pgrepo/repo.go`.
- `cmd/reconcile/main.go` (switch, funder findings).
- Tests: `internal/ledger/memrepo_test.go`, `internal/ledger/pgrepo/funder_test.go` (new).

## Order of work
1. PR A: pure rules and tests.
2. PR B: migration, grants, queries, sqlc; switch key; port and pgrepo; shadow writer; reconcile;
   integration tests.

## Risks
- Riskiest: the shadow runs inside A's transaction, so a database error there rolls back A's
  write. Mismatches it can foresee never error (gaps); rollback is the switch.
- Migration number 00021 assumes PR #37 (00019) and PR #39 (00020) merge first; renumber if not.
- Not taken: a separate shadow transaction (could commit A without shadow; drift with no record);
  stamping `rule_version` on `point_entries` (step 3); savepoints around the shadow (hides real
  bugs).

## Proof
`make check`; `TestAccountKeysRoundTrip`, `TestMoveValidate`, `TestSpendRuleSponsorFirstSplit`,
`TestSpendRuleOrders`, `TestSpendRuleLockedAndInsufficient`, `TestTakeClampsAtZero`,
`TestPickSlice`.
