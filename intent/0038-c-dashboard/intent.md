# Intent: Points dashboard screens for option C (issue log, accounts, campaigns, statements)
Author: points service (Paper Plane), from the product owner's choice of option C (intent 0028).
Origin: idea (`tripbuddy-point/draft_16/option-c-design.md` §3 "Points dashboard → cmd/admin", §7,
§11 "Not built: … dashboard screens"). Record: none. Status: draft.

## Problem
Option C's staff work now has an API but no screen:
- Issue log (intent 0030, PR #54): `/api/v1/admin/issues` (list, create, approve, reject) and
  `/accounts`. Finance must issue points into the reserve, a budget or a sponsor account, top up
  and reclass budgets, and refund a sponsor, each approved by a second person.
- Slices and campaigns (intent 0030, PR #57): `/campaigns` (list, create, end with refund requests).
  BD creates and ends sponsor campaigns.
- Sponsor statement (intent 0033, PR #56): `/sponsors/{id}/statement?month=` (`bp.report`).
  "Not done: … the dashboard screen and a CSV export" (0033 plan, PR-b).
Their types are already generated into `web/src/lib/api/generated/admin.ts`, but the only way to
use them is a signed staff token and curl. Spec §6 says every admin tool lives in the points
dashboard (T18), and the second-approver and step-up rules (Spec §6, T36) are designed around it:
an approver must see what they approve. A sponsor purchase cannot be approved by Finance without
the screen, so no sponsor point can exist through the intended path.

## Proposed outcome
In the points dashboard (`web/`, same look, English and Lao, light and dark):
- **Issue log**: list by status with a pending count in the sidebar; request an issue, top-up,
  reclass or sponsor refund (LAK shown before sending for sponsor rows); a detail page where a
  second person approves or rejects (the requester withdraws), with the authenticator step-up.
- **Accounts**: the reserve, the seven category budgets and every sponsor account with its balance;
  an account page with its [16] slices and its issue log rows (end accounts too once intent 0036
  lands).
- **Campaigns**: list, create, and end with a reason; the end shows the refund requests it made,
  linked to the issue log where a second person approves them.
- **Sponsor statement**: pick a sponsor and a Lao month; the seven numbers and the line that proves
  they add up (closing = opening + given + returned − redeemed − expired − taken back).
- Buttons appear only for the permission that the server checks; the server stays the only judge.

## Affected users and systems
Finance (issue log, accounts, statements), BD (campaigns, statements), second approvers
(`bp.approve`), auditors (`bp.read`, `bp.report`); `web/`; a few read additions to the staff API
(`cmd/admin`: account slices, one campaign, three `/me` settings). App users, vendors, creators,
sponsors and tripbuddy-backend see nothing.

## Constraints
Dashboard rules (`web/README.md`): no optimistic updates on money; every write through
`ReasonDialog` with the server's minimum reason length; numbers the server enforces come from
`/api/v1/admin/me` `settings`, never from the web; money right-aligned (`MoneyCell`); times shown in
Asia/Vientiane, sent as UTC with an offset; first screen ≤ [150 KB] gzip (`bun run budget`); WCAG AA;
en and lo keys in step (`locales.test.ts`). Staff auth (Spec §6, T36): `bp.*` permissions, 403
`STEP_UP_REQUIRED` when the sign-in is older than `STEP_UP_MAX_AGE` [5 min] on approve/reject.
Money rules are the server's (second person, never below 0); the screens must show its refusals
(`SAME_APPROVER`, `INSUFFICIENT_BALANCE`, `REFUND_PENDING`, `CAMPAIGN_RUNNING`, …) by code, never by
message text. Launch freeze 17 Dec: review after launch.

Depends on #54 (issue log, accounts), #57 (slices, campaigns; stacked on #54) and #56 (statement;
stacked on #53). Not on develop yet.

## Out of scope
Wallet funder breakdown (design §7 `GET /admin/wallets/{id}` "+ funder breakdown": no API yet);
campaign earn totals (intent 0037 adds them; the campaign page shows them when that API exists);
CSV or PDF export of a statement; month close screens (intent 0031); hot-slice or budget-20 %
alerts; editing a campaign (the API has no edit); any app (mobile) screen.

## Open questions
- Product owner: a fourth sidebar group "Funds" (issue log, accounts, campaigns, statements) or
  these pages inside "Points".
- Finance: may a `bp.report`-only person pick a sponsor from a list (needs `bp.read` today; proposed:
  free-text sponsor id for them, the list for `bp.read`).
- Finance: should ending a campaign ask for the authenticator step-up (the server does not; the
  refunds it creates do, at approval).
- Product owner: Lao wording review by a native speaker before the dashboard deploy.
- Carried (defaults as chosen elsewhere): spend rule v1; hard-stop budgets (an issue approval that
  would go below 0 is refused, shown as such); [12] LAK a sponsor point; sponsor take-backs not
  refunded (the statement shows them as taken back).

Acceptance: the product owner merges this PR (intent, spec and plan together, written ahead of the
code so the build can start once #54, #56 and #57 merge).
