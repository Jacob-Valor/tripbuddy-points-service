# Intent: Ledger picture views (ledger study option E, step 1)
Author: owner and finance, through the ledger study (Paper Plane). Origin: idea
(`tripbuddy-point/draft_16/Scenario-option.html`, option E "Lean ledger", step 1). Record: none.
Status: draft.

## Problem
The ledger study says outsiders should see points "in three words: budget → point wallet → spent /
expired / taken back", plus "paid by", and that "step 1 is read-only views over A's rows; each later
step ships behind a kill switch". Today (option A) Finance and the owner only get the monthly CSV
(Spec D.9, `ops/report.md`): one month at a time, after the month closes, and stored once. To answer
"how much of each category budget did we hand out this month", "how much was redeemed, expired or
taken back" or "what did sponsor X pay for" they need a developer to write SQL against the ledger.
Sponsor statements matter first: the study's risk R02 is a sponsor running on estimated statements
before E is ready, with the stop rule "start step 1 right after launch".

## Proposed outcome
Finance (the `points_report` role) and the points dashboard (`points_admin`) can read, at any time
and for any Lao month:
- points handed out per category and per funder (the budgets used);
- the end totals: redeemed, expired, taken back, admin debits, refunded, written off;
- a sponsor statement: points a sponsor paid for and the take-backs of those points;
- the whole picture now, one row per place (each budget, each sponsor, all user wallets, each end),
  which adds up: given + refunded − ends = wallets.

A closed month gives the same numbers as that month's report (the study's cutover check S9).

## Affected users and systems
Finance, the owner, sponsors (through statements Finance sends), the points dashboard (later
screens), this service (one migration with views, `db/roles.sql`). App users, vendors, creators and
tripbuddy-backend see nothing; no event or endpoint changes.

## Constraints
- Read-only: no table, column, trigger or write-path change; the money rules stay as they are
  (AGENTS.md). A committed migration is never edited.
- The month is the Lao month (Asia/Vientiane) of `created_at`, the report's bounds.
- Who paid for a spend is not in A's rows (Spec D.9b: "no batches", Business §7.4): a sponsor's
  "spent" share is an estimate at best and must not look exact.
- The monitor reads only its listed views; these views are not for it, and `points_app` gets no grant.

## Out of scope
Everything after step 1 in the study: budget slices, issue log, `paid_by` / `paid_split` columns,
sponsor counters, reserve, month close (step 2 and 3, each its own intent). Dashboard screens and
staff API routes that show the views. Changing the monthly report to read the views.

## Open questions
- Product owner: is a sponsor statement without a "spent" figure acceptable until `paid_split`
  (step 2)? This intent leaves it out rather than show the D.9b estimate as a number.
- Finance: write-offs are shown beside the ends, not in the "adds up" sum (a write-off is a
  shortfall that was never in a wallet, Spec §3.1). Confirm that reading.
