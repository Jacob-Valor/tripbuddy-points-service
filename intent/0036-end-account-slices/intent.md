# Intent: End-account slices (ledger option C, step 3)
Author: points service (Paper Plane), from the product owner's choice of option C (intent 0028).
Origin: idea (`tripbuddy-point/draft_16/option-c-design.md` §2, §5, §6, §11 "Not built: end-account
slices"). Record: none. Status: draft.

## Problem
Design §2 says the four end accounts (`end:redeemed`, `end:expired`, `end:taken_back`,
`end:converted`) are where points finish and are held in 16 slices. Today they exist only as keys:
intent 0033 (PR #53) writes one zero-sum `entry_moves` row per funder account per entry, e.g.
`user:noy:tripbuddy → end:redeemed 480`, but no table holds what an end account contains. So:
- Design M5 ("all accounts add up to the total issued") cannot be checked from stored balances: the
  budgets and sponsor accounts are stored (`account_slices`, intent 0030, PR #57), the users' funder
  accounts are stored (`funder_accounts`, intent 0028), the end of the chain is not.
- Finance cannot read "how many points were redeemed / expired / taken back so far" without
  replaying every move (month close, intent 0031 PR #55, replays the earn trail once a month).
- One balance row per end account would be the simplest store and the worst one: every spend
  (voucher spend, intent 0034), every expiry (`cmd/expire`, intent 0035 PR #60, all inactive users
  in one run) and every take-back (`post.deleted`, intent 0032 PR #52; staff debits) of every user
  would wait on the same row lock. Design §2 and §5 ("Lock order: … → budget slice → end slice")
  slice them for that reason.

## Proposed outcome
- Each end account is held in 16 slices in `account_slices` (the table #57 created for budgets and
  sponsor accounts); its balance is the sum of its slices. Up to [16] writers per end account at a
  time never wait on each other.
- While `ledger.funder_shadow` is on, every ledger entry whose moves reach an end account adds to
  one slice of it (the user's home slice), in the same transaction as the entry and its moves. A
  move out of an end account (a refund of a spend, a lifted take-back) takes from that slice first,
  never below 0; points that reached the end before the shadow was on cannot be taken and are
  recorded as a gap, never refusing or changing A's write.
- `cmd/reconcile` checks, for each end account: sum of its slices = moves into it − moves out of it
  + recorded gaps. A difference exits 1 (P1, Playbooks §4.4), like the other C checks.
- With the switch off nothing changes: no slice is read or written.

## Affected users and systems
This service only: ledger shadow (`internal/ledger`, `ledger/pgrepo`), `cmd/reconcile`, one
migration (expected 00027), `ops/kill-switches.md` (restart and deploy steps), `ops/reconcile.md`.
On-call gets one new reconcile finding. Finance sees end balances later on the dashboard (intent
0038). App users, vendors, creators, sponsors and tripbuddy-backend see nothing; no API or event
change.

## Constraints
Money rules (AGENTS.md, skill `ledger-money-rules`) and design M1–M11: never below 0 (every slice,
CHECK ≥ 0), one transaction per write, unique `rule_key` (a retry moves no slice twice), integers.
Shadow rules of intent 0028: never fail or change A's write for a mismatch it can foresee; the
switch is the rollback. Lock order (design §5): wallet → that user's funder accounts → budget
slice → end slice. No new kill-switch key. Launch freeze 17 Dec: review after launch. Money code
needs tech-lead review.

Depends on: #53 (intent 0033, migration 00023 `entry_moves`) and #57 (intent 0030, migration
00025 `account_slices`, stacked on #54 / 00024). Not on develop yet: both must merge first.

## Out of scope
- The global M5 check (all accounts = total issued): needs the opening balances (`budget:opening`,
  intent 0033) and the budget key question below settled first; a later intent.
- Month close reading the slices (#55 keeps closing end accounts from the earn trail).
- A producer for `end:converted` (no conversion exists; its slices stay at 0).
- Reversals back to the budget slice that paid (design §6 "Reversal (post deleted)"): #52 sends a
  deleted post's points to `end:taken_back`; changing that is a product decision, not this intent.
- Staff API and dashboard screens for end balances (intent 0038), hot-slice monitor alerts.

## Open questions
- Tech lead: slice chosen by user id (a user's end points always sit in one slice, so a later
  refund finds them; assumed) or by entry (spreads one heavy user, loses that property).
- Tech lead: #53 credits a TripBuddy earn from `budget:{category}` (`budget:create`) while #57 draws
  the budget `budget:content` for the same earn (`ledger.CategoryBudget`). Harmless for end slices,
  but the M5 check needs one key; which one wins.
- Product owner: a deleted post's points go to `end:taken_back` (#52) or back to the budget (design
  §6).
- Finance: are end balances needed per month from the slices, or is the month close's trail enough.
- Carried (defaults as chosen elsewhere): spend rule v1 sponsor first; sponsor take-backs are not
  refunded (they stay in `end:taken_back`); hard-stop budgets; [12] LAK a sponsor point.

Acceptance: the product owner merges this PR (intent, spec and plan together, written ahead of the
code so the build can start once #53 and #57 merge). Money changes need tech-lead review.
