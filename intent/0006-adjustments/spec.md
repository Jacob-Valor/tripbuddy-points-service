# Spec: Adjustments (from intent.md 2026-11-24)
Status: accepted. Skills applied: none.

## Requirements
1. Reason ≥ [5] characters on every request and rejection, else `REASON_REQUIRED`.
2. |amount| < [1,000]: the requester's request applies at once. ≥ [1,000]: `pending` until another
   person approves (`SAME_APPROVER` otherwise; also a database CHECK).
3. Approval writes one `type=admin` entry (`rule_key = adjustment:<id>`, `source_type = adjustment`),
   updates the wallet, marks the request approved and writes the audit row, in one transaction.
4. A retried approval returns the approved request and writes nothing; a debit that would take the
   balance below 0 fails with `INSUFFICIENT_BALANCE` and leaves the request pending.
5. `audit_log` is append-only for every role.

## Design
Tables `adjustment_requests` (00007), `audit_log` (00008); role `points_admin`.
`ledger.Service.InAdjustment(fn(tx, apply))`; `adjust.Service` (Request, Approve, Reject, Get, List)
with ports `Ledger`, `TxStore`, `Reader`, `Bind`; adapters `adjust/pgrepo` (+ `Bind` using
`ledger/pgrepo.TxHandle`), `audit/pgrepo.Writer`.

## Money and security check
Balances change only through the ledger (entry + wallet in one transaction). The row lock on the
request and the unique `rule_key` stop double approval. `points_admin` cannot read events or delete
entries. Every action has an actor, reason, before and after.

## Areas of concern
Credits count as wallet activity, debits do not (matches `v_wallet_ledger_mismatch`).

## Open questions carried from intent.md
Threshold value.
