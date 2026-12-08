# Intent: Month close and earn trail (ledger option C, step 3)
Author: points service (Paper Plane), from the owner's choice of option C (intent 0028). Origin:
idea (`tripbuddy-point/draft_16/option-c-design.md` §5 `period_closes`, §6 "Month close", §8 "Month
close hash matches", §9 step 3 "earn trail, period close"). Record: none. Status: draft.

## Problem
Nothing freezes the ledger at a month end. The monthly report (intent 0008) stores a CSV and its
sha256, but it is one file per month: nothing links one month to the next, and nothing says what each
funder's points were at the end of a month. Once a sponsor pays on redemption (intent 0028), Finance
must be able to show an auditor "on 30 Nov users held 10 of S_cola's points" and prove the number was
not changed after sign-off. The design also lists an earn trail, "which earns paid this spend", that
sponsor statements need; today the shadow (intent 0028) keeps one balance per funder and day, not per
entry.

## Proposed outcome
On the 1st of each month a job writes the closing balance of every account for the previous Lao month
once: A's totals per entry type, every wallet together, and every user's funder accounts per funder.
Each row is hashed into a chain with every row before it, so a changed row or a rewritten chain is
found by re-running the job (it verifies a closed month instead of rewriting it). An auditor can
recompute the hashes with a shell one-liner (`ops/close.md`). The earn trail answers, for each spend
of a user, which earn entries paid it, in the same order the shadow uses.

## Affected users and systems
Finance (sign-off of the month, auditor), on-call (exit 1 = P1), this service (ledger module, new
`cmd/close`, migration, `points_report` grants, k8s CronJob). App users, vendors, sponsors,
tripbuddy-backend: nothing changes; no endpoint, event or contract change.

## Constraints
Money rules (AGENTS.md, `ledger-money-rules`) and design M1-M11: a close is append-only (trigger),
never below 0 for an account (CHECK), unique per month and account (idempotent re-run), integers,
Lao month bounds stored as UTC. Least privilege: no role may update a close. Reads only: the close
never writes the ledger, so it needs no kill switch and cannot change A. Launch freeze 17 Dec: review
after launch. Money code needs tech-lead review.

Related: intent 0028 (funder accounts, shadow; this replays its rules), intent 0008 (monthly report;
the close runs after it and does not change it), intent 0027 (views).

## Out of scope
Account slices, budgets, reserve, sponsor accounts and their closing lines (design step 3, later
PRs; the account CHECK already allows their keys); stamping `rule_version` / `from_account` on
`point_entries`; a staff or sponsor API for the trail or the close (sponsor statements come later);
dashboard screens; a PDF or signed export.

## Open questions
- Product owner: spend-rule default. The close replays with v1 (sponsor first), the shadow's rule,
  until the owner decides; a per-contract v2 needs `rule_version` on each entry (step 3).
- Finance: empty budget = hard stop (no automatic reserve overflow) is assumed; budgets have no
  balances yet, so the close has no budget lines.
- Finance: fraud take-backs of sponsor points are not refunded to the sponsor; in the close they
  leave that sponsor's `users:` line (the take-back takes its own funder first).
- Finance: who signs off the month's last hash, and where it is kept outside this database.
- Tech lead: the close replays the whole ledger each month (paged by user); fine for launch volumes,
  revisit when entries pass [10 M] (a closed month could seed the next replay).

Acceptance: the product owner accepts intent, spec and plan together with the code in the PR (as
for 0027 and 0028), not through a separate intent PR. Money changes need tech-lead review.
