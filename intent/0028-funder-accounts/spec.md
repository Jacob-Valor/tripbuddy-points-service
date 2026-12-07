# Spec: Funder accounts, step 2 (from intent.md 2026-12-07)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6).

## Requirements
1. Account keys: `user:{user_id}:tripbuddy`, `user:{user_id}:sponsor:{sid}`, `budget:{category}`,
   `budget:reserve`, `sponsor:{sid}`, `end:{redeemed|expired|taken_back|converted}`. The funder
   part of a user key is the `funded_by` vocabulary (`tripbuddy`, `sponsor:{sid}`, sid
   `[A-Za-z0-9_-]{1,64}`); a user id never contains `:`. Keys parse back to the same account.
2. A move is `{from, to, amount}`: amount > 0, from ≠ to, never user → user (also not between two
   funder accounts of one user) (M3, M8). One bad move refuses the whole move set.
3. Spend rule (M11): version 1 = sponsor accounts first (oldest Lao day, then sponsor id), then
   TripBuddy oldest day first; version 2 = oldest Lao day first, sponsors before TripBuddy on the
   same day. Example: Noy holds S_cola 20 + TripBuddy 480; a 500 spend is paid 20 / 480 (v1).
4. A spend uses spendable points only (spendable_after ≤ now, M10) and is all or nothing: less
   spendable than the price is refused, never below 0 (M2).
5. Only spends use the spend rule. Reversals, take-backs, expiry and staff debits take from the
   entry's own funder first (a TripBuddy debit takes TripBuddy points first, oldest day first),
   then the other accounts in spend order, locked points included, clamped at what exists; the
   remainder is a `fraud_write_offs` row (design §6 flows).
6. Slice picker: start at FNV-1a(key) mod [16], take the first slice holding the whole amount,
   skip empty or short slices; none → refused (hard stop at 0).
7. (PR B) Tables `point_accounts` (non-user accounts; the four end accounts seeded) and
   `funder_accounts` (user_id, funder, lao_day, balance ≥ 0, spendable_after), PK (user, funder,
   day).
8. (PR B) Kill switch `ledger.funder_shadow`, seeded **off**. While off nothing is written to the
   funder tables and A behaves exactly as today. While on, every ledger entry the service writes
   (post earn, staff adjustment; later spend, take-back, expiry, refund) also moves the user's
   funder accounts in the same transaction, after A's entry and wallet update. The switch is read
   inside that transaction after the wallet lock (never through the pool), so all writes of one
   user agree on it.
9. (PR B) First shadow write for a user with no funder accounts opens one with the wallet balance
   before the entry (funder `tripbuddy`, Lao day [2000-01-01], a day no earn uses, spendable):
   every point A holds today is
   TripBuddy-funded (no sponsor earn exists yet).
10. (PR B) A shadow debit that the funder accounts cannot cover (shadow behind A) takes what exists
    and records the shortfall in `funder_shadow_gaps`; it never fails or changes A's write.
11. (PR B) `cmd/reconcile`, while the switch is on: every user with funder accounts has
    sum(balance) = `wallets.balance` and no negative account; otherwise exit 1 (Playbooks §4.4).
    Gaps of the last [24 h] are logged (a short gap always comes with such a mismatch).

12. (PR B) `PostEntry` is idempotent per `rule_key` under the wallet lock: a retry returns the
    first result (entry, amount, write-off) with Duplicate; a take-back clamped to nothing has no
    entry and is recognised by its write-off (source = rule_key).

## Design
- Pure (PR A): `internal/ledger/accounts.go` (`Account`, `ParseAccount`, `UserAccount`, `Move`,
  `ValidateMoves`), `spendrule.go` (`RuleVersion` `SponsorFirst`/`OldestDayFirst`, `Order`, `Spend`,
  `Take`, `DrawMoves`), `slices.go` (`HomeSlice`, `PickSlice`). No storage.
- Migration 00021 (PR B): `point_accounts`, `funder_accounts`, `funder_shadow_gaps`, kill switch
  key grammar + seeded row. Grants: `points_app` and `points_admin` read/write the funder tables
  (both post ledger entries), `point_accounts` read-only.
- Port (PR B): `FunderTx` in `ledger.AdjustmentTx` (lock funder accounts, add to one, record a
  gap); `ledger/pgrepo` implements it with sqlc queries in `db/queries/ledger.sql`.
- Lock order: wallet row (A) → that user's funder accounts by funder, then day (`FOR UPDATE`).
- No endpoint, event or contract change; no new env.

## Money and security check
- Rule 1 append-only: `point_entries` untouched; funder accounts are a cache of moves (as wallets
  are), checked nightly. 2 never below 0: CHECK ≥ 0, debits clamp, shortfall recorded. 3 unique
  `rule_key`: the shadow runs only when A inserted the entry, so a retry moves nothing twice.
  4 one transaction: same transaction as A's entry. 5 integers. 6 Lao day: `lao_day` is the entry's
  `action_day`. 7 locks: `spendable_after` copied from the entry.
- Who triggers it: whoever writes ledger entries today (signed events, staff adjustments). The
  switch is changed through the existing kill-switch routes, audited.

## Areas of concern
- One `spendable_after` per (user, funder, day): earns of one day keep the latest lock (shadow is
  stricter than A by less than a day). Owner: tech lead.
- Opening balance on first touch is all TripBuddy and spendable; correct for today's data, an
  estimate if sponsor earns existed before the switch (none do). Owner: Finance.
- Switch off then on again: the funder accounts miss what happened while off; reconcile flags it.
  Runbook: the schema owner clears `funder_accounts` before it is turned on again (shadow only, no money). Owner:
  service owner.
- 0026 LAK pool vs `sponsor:{sid}`: not resolved here. Owner: Finance + tech lead.

## Open questions carried from intent.md
Settlement model; spend-rule default; sponsor take-back refunds; relation to 0026; R16 and T13.
