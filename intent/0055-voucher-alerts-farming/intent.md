# Intent: Voucher fraud alerts and the weekly farming report
Author: backend (Paper Plane). Origin: ticket — build plan draft 16, Step 1a "Core loop", Feature Inventory items "Vendor spike alert", "Alert: > 5 vouchers / user / day" and "Weekly farming report". Record: none. Status: draft.

## Problem
Vouchers go live at the 17–23 Dec launch (1a, Tripbuddy-paid; 1b vendor split, both on, FACTS
"Spending"). The voucher tables exist (migration 00014) and another branch writes them, but nothing
watches them, and the fraud controls the docs rely on for vendor farming are missing:

- Spec §6 P1: "redemptions at one vendor in an hour > **[5×]** its hourly average **and** ≥ **[5]**
  redemptions" ("vendor spike alert", Spec §4.1). Playbooks §4.7 already exists and says "Not a
  points monitor rule today [to build: monitor rule, from 1a when vouchers exist]".
- Spec §6 P2: "one vendor's redemptions > **[3×]** its 30-day average" and "> **[5]** vouchers
  issued by one user in a day" (App. A: "P2: … vouchers per user per day 5", "vendor 3×").
- Spec §6 and App. D.8: "every Monday staff run Appendix D.8 and review the users it lists;
  confirmed links join the vendor's staff list (§4.1)". D.8 is a SQL query to run by hand on a
  replica; staff have no access to one, so the review would not happen (SLA/SOP: "Weekly farming
  report (from 1a) — Every Monday").

Without these, vendor staff redeeming vouchers they farmed (Tripbuddy pays the full face value in
1a, its share in 1b), a leaked code, or a farmed balance cashed out as many vouchers in a day go
unnoticed until the vendor statement.

## Proposed outcome
- On-call is paged (P1) within one monitor interval when one vendor's redemptions in an hour jump
  above its usual rate; the P2 group hears in working hours when one vendor's day runs well above
  its month, or one user is issued more than 5 vouchers in a Lao day. Each alert has a playbook
  (T38) and withholds vendor and user ids from the band-breach dispatch.
- Staff with `bp.report` open the weekly farming report in the points dashboard (Lao and English):
  the D.8 users, their vendor, counts and share, whether they are on that vendor's staff list, and
  accounts linked to them by the same phone or device where the data exists.

## Affected users and systems
On-call (Telegram P1/P2, SMS), staff using the dashboard (`bp.report`), vendor team and finance
(vendor statements), this service (`cmd/monitor`, `cmd/admin`, `web/`, a migration with views).
App users, vendors and tripbuddy-backend see nothing new; no event or app change.

## Constraints
The monitor reads only `v_*` views (ARCHITECTURE.md); this branch only reads the 00014 voucher
tables, never writes them (the issue/redeem branch owns the writes). Lao days (Asia/Vientiane).
Integers only. Bands are App. A values; they can change without an app release. No new permission:
the report uses `bp.report`. No product doc is edited from here.

## Out of scope
Writing or changing vouchers; the `redeem.*` kill switches going live (redeem branch); the 1b
automatic vendor-link review (Spec §4.1, ≥ 5 / 2 months / 50%) and bank matching; "a vendor's
new-customer share below 20%" (needs the 12-month new-customer data); storing or e-mailing the
farming report; editing the vendor staff list from the dashboard.

## Open questions
- Product owner: "its hourly average" for the vendor spike has no window in the docs. Proposal: the
  vendor's average over every hour of the previous [7] days.
- Product owner: `vendor_day_high` has no floor in Spec §6. Proposal: [5] redemptions, like the P1
  floor, so a new vendor's first redemptions do not alert.
- Product owner: do wheel-prize vouchers count towards "> 5 vouchers issued by one user in a day"?
  Proposal: yes (every voucher issued; spins are limited anyway).
