---
name: ledger-money-rules
description: Apply the Buddy Point money rules. Use whenever creating or changing anything that writes points (earn, spend, take-back, refund, expiry, admin adjustment), a migration on ledger tables, a query in db/queries, or reviewing such code.
---
# Ledger money rules

Policy owner: Finance lead + tech lead. Source of truth: Spec Appendix B and §6 (current draft:
`docs/spec-source.md`).

When you write or change code that moves points:
1. **Append only.** Add a `point_entries` row; never UPDATE or DELETE one. Corrections are new
   entries (`take_back`, `refund`, `admin`) that reference the original (`reverses_entry_id`).
2. **Never below 0.** Lock the wallet (`SELECT … FOR UPDATE`) and clamp debits at the current
   balance. Any shortfall goes to `fraud_write_offs`, never to a negative balance.
3. **Unique `rule_key`** on every entry: `{source_type}:{source_id}:{type}:{user_id}:{seq}`.
   A unique violation means "already applied": return the original result, not an error.
4. **One transaction** for event row, wallet lock, entry and wallet update.
5. **Integers only** for points and LAK.
6. **Lao day** (Asia/Vientiane) for daily limits; store UTC.
7. **Locked points:** earn entries from posts and reviews get `spendable_after = occurred_at + 7×24h`.
   Spendable = max(0, balance − locked).
8. **Second approver:** manual changes above [1,000] points (per request, per user per 24 h, per
   admin per day) and every manual refund need a second, different admin with an `approval_id`.
9. **Activity** (for expiry): earn, spend, refund and admin credit set `last_activity_at`;
   take-backs, admin debits and expiry don't.

Before reporting done: run `make check` and include a test that proves rule 2 or 3 for any new
write path.
