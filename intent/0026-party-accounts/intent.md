# Intent: Party accounts around the central points wallet (vendor payable, sponsor pool)
Author: Jacob Valor (owner, Paper Plane). Origin: idea (owner's "wallet-centralized" concept,
2026-12-03; Business decision #21, draft 16). Record: none. Status: draft.

## Problem
The owner's words: "one central wallet, and each party (A vendor, B sponsor, C … N) has its own
account around it." Today the points service is that centre, but nothing records what each party is
owed or has paid:
- **Vendors.** Business §4.2 / Spec §5.2: each redeemed voucher makes Tripbuddy's share owed to
  the vendor; the statement is ready on the [3rd], mistakes by the [7th], paid by the [10th]. The
  vouchers carry `tripbuddy_share_lak` (Spec B.3, migration 00014), but there is no record of
  "owed · paid · disputed" per vendor, so finance cannot answer "what do we owe vendor X" or prove a
  payment, and the monthly report (Spec D.9) has no vendor payables line.
- **Sponsors.** Spec §2.4: sponsors buy points at [12 LAK] before the event; points not handed out
  are refunded at 12 LAK. Ledger entries carry `funded_by = sponsor:{id}`, but nothing records what
  a sponsor bought, gave and got back. Business §7.4 says the funder split at month end is "an
  estimate in proportion to each funder's net credits" (Spec D.9b), so a sponsor refund can only be
  estimated, not proven.

## Proposed outcome
Points stay in one place: the existing ledger, where only users and creators hold points. Around it,
each party gets a **LAK money account**:
- **Vendor payable** (by Thu 10 Dec): owed from each redeemed voucher, paid by a two-approver
  payment (Spec §6), disputed with a reason; a monthly statement per vendor that finance can send.
- **Sponsor prepaid pool** (by Mon 14 Dec): bought (LAK paid in), given (points handed out from the
  pool), refunded (unused points at 12 LAK, two approvers); the balance can never go below 0.
- A new kind of partner gets an account the same way, with no change to the points ledger.
The monthly finance report gains vendor payables and sponsor pools, each adding up with a
difference of 0, like points outstanding today.

## Affected users and systems
Finance (statements, payments, refunds, the monthly report); Business development (sponsor sales);
vendors (statement); sponsors (refund); staff dashboard (new screens); this service (new tables,
staff API, report); tripbuddy-backend (vendor data, T9). App users and creators see nothing new.

## Constraints
Money rules (AGENTS.md): append-only entries, unique `rule_key`, integers, one transaction per
write, Lao date for monthly cut-offs. Partner accounts are LAK records: nobody outside the centre
holds, transfers or withdraws points (Business §11.1 e-money check; Spec B.3 "points and cash never
share a table"). Every payment and refund has a second approver (Spec §6). Launch Thu 17 Dec with
every step on (T39); build ends Mon 14 Dec.

## Out of scope
Moving money (bank transfers stay manual; `payment` stays parked). Sponsor self-service. Changing
voucher rules, point value or the vendor split. Creator cash (already its own account,
`creator_earnings`).

## Open questions
- **T9:** who owns vendor data (backend `vendors` or a points copy)? Blocks vendor payable.
- **Funder split:** exact per-sponsor pools (this intent) or keep the estimate of Spec D.9b? Owner +
  Finance; blocks sponsor pool.
- Does a disputed amount hold the whole statement or only its own line?
- Statement in LAK only, or also the voucher count per reward?
