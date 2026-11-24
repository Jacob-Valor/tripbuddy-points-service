# Spec: Adjustments (from intent.md 2026-11-24)
Status: accepted. Skills applied: none.

## Requirements
1. Reason ≥ [5] characters on every request and rejection, else `REASON_REQUIRED`.
2. Spec §6: one admin is enough up to [1,000] points. A request goes `pending` until another person
   approves (`SAME_APPROVER` otherwise; also a database CHECK) when it, or the sum of |amounts| of
   non-rejected requests for the user over a rolling 24 h, or by the requester on the Lao day, goes
   above [1,000]. Threshold checks are serialised per user and requester (advisory locks).
3. Approval writes one `type=admin` entry (`rule_key = adjustment:<id>`, `source_type = adjustment`,
   `approval_id = <id>` when a second person approved), updates the wallet, marks the request
   approved and writes the audit row, in one transaction.
4. A retried approval returns the approved request and writes nothing; a debit that would take the
   balance below 0 fails with `INSUFFICIENT_BALANCE` and leaves the request pending.
5. `audit_log` is append-only for every role.

## Design
Tables `adjustment_requests` (00007), `audit_log` (00008); role `points_admin`.
`ledger.Service.ApplyAdjustment(ctx, tx, a)` posts the entry through the narrow `ledger.AdjustmentTx`
(LockWallet, InsertEntry, ApplyToWallet); `adjust.Service` (Request, Approve, Reject, Get, List) has
ports `adjust.Repo` (reads and `InTx`) and `adjust.Tx` (request rows, audit row, `Totals`, `Post`);
adapters `adjust/pgrepo` (builds `Tx` from one pgx transaction, using `ledger/pgrepo.WithTx` for the
ledger entry) and `audit/pgrepo.Writer`.

## Money and security check
Balances change only through the ledger (entry + wallet in one transaction). The row lock on the
request and the unique `rule_key` stop double approval. `points_admin` cannot read events or delete
entries. Every action has an actor, reason, before and after.

## Areas of concern
Credits count as wallet activity, debits do not (matches `v_wallet_ledger_mismatch`).

## Open questions carried from intent.md
Threshold value.
