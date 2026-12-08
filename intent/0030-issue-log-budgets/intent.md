# Intent: Issue log, budgets, reserve, campaigns and reclass (ledger option C, step 3)
Author: points service (Paper Plane), from the product owner's choice of option C (intent 0028).
Origin: idea (draft 16 scenario study, `tripbuddy-point/draft_16/option-c-design.md` §2, §5, §6,
§7, §11). Record: none. Status: draft.

## Problem
Intent 0028 gave every user one account per funder, written in shadow. Nothing yet says where those
points come from. Today nobody records how many points Finance planned for an activity, so a
category can pay out without limit and the monthly report can only show what was earned, never
what was left of a plan. A sponsor's purchase (1,000 points for 12,000 LAK) and the refund of what
was not used at the end of a campaign live in spreadsheets; there is no second approver for
creating that value and no record a sponsor statement can be built from. Design §2 and §6 put
these in an issue log with category budgets, a reserve and sponsor accounts.

## Proposed outcome
- Finance issues points into the reserve, a category budget or a sponsor account through the
  points dashboard; a second person approves every request before anything moves. A sponsor
  purchase records the LAK paid (points × [12]); a refund of unused sponsor points records the LAK
  given back.
- Finance moves points from the reserve into a category budget (top-up) or from one budget to
  another (reclass) the same way. Users never see a change.
- Each budget is split into 16 slices so earns of different users rarely wait on one row; while the
  funder shadow is on, every TripBuddy-funded earn draws one slice of its category budget. An empty
  budget is a hard stop in C; in shadow the earn still pays (A decides) and the miss is recorded.
- BD creates a sponsor campaign (activity, quota per user per Lao day, dates) and ends it; ending
  asks for the refund of exactly the points the sponsor account still holds, approved by a second
  person.
- `cmd/reconcile` checks that every budget and sponsor account holds what the approved issue log
  put in minus what earns drew out.

Delivered in two stacked PRs: PR a (issue log, account balances, staff API) and PR b (16 slices,
earn draws in shadow, campaigns, reconcile).

## Affected users and systems
Finance and BD (dashboard staff API: issue log, accounts, campaigns), on-call (new reconcile
finding), this service (new module `internal/issue`, ledger shadow, migrations 00023 and 00024).
App users, vendors and creators see nothing. tripbuddy-backend: no contract change.

## Constraints
Money rules (AGENTS.md, skill `ledger-money-rules`) and design M1–M11: append-only issue log,
never below 0 (every account and slice), one transaction per write, integers (points and LAK), Lao
day for quotas, second approver for every staff move that creates or moves value. With the switch
`ledger.funder_shadow` off, A's behaviour must not change; a shadow draw never refuses or changes
A's earn. No new kill-switch key (the key CHECK is redefined per migration). Launch freeze 17 Dec:
review after launch. Money code needs tech-lead review.

Related work: intent 0028 (funder accounts, `point_accounts`, `PickSlice`), intent 0026 (LAK
sponsor pool; `sponsor:{sid}` here is the points side of the same money), intent 0029 (entry moves,
not on develop: this intent records its own budget draws).

## Out of scope
End-account slices (they fill from spends; spend producers are not built), campaign earns (the
producer that pays a user from a sponsor account), staff adjustments drawn from `budget:system`,
budget alerts at 20 %, month close, sponsor statements, dashboard screens, switching reads to C.

## Open questions
- Product owner: the seven category budgets and how earn categories map to them (assumed:
  welcome, habit, content, visits, social, games, system; daily → habit, create → content,
  visit → visits, play → games; admin is not drawn yet).
- Finance: empty budget: hard stop, or overflow from the reserve up to a share (design §10 q4).
  Assumed: hard stop, no automatic overflow; top-up through an approved request.
- Finance: LAK per sponsor point [12] and whether a refund pays back at the purchase price.
- Product owner: spend rule default (v1 sponsor first assumed, intent 0028).
- Finance: fraud take-backs of sponsor points are not refunded to the sponsor (assumed; shown as
  taken back on the statement).
- BD: one running campaign per sponsor account (assumed), or several sharing one account.

Acceptance: the product owner accepts intent, spec and plan together with the code in PR a (as
intent 0028 did), not through a separate intent PR. Money changes need tech-lead review.
