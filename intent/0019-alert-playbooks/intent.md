# Intent: No alert without a playbook
Author: backend (Paper Plane). Origin: ticket (draft 16 decision T38). Record: none. Status: draft.

## Problem
Draft 16 adds T38 (Tech stack §9.3, decide before the points deploy): every alert links to its
on-call playbook in Playbooks (`docs/spec-source.md`), and a new alert does not ship until its
playbook is merged. Today the monitor's Telegram message names the rule and a runbook URL, but not
which playbook to follow; `/reconcile` exit 1 logs no playbook either. Nothing stops a new monitor
rule from shipping without one. Two of the five rules (`points_day_high`, `cap_streak`) have no
section in Playbooks draft 16 at all.

## Proposed outcome
The on-call person sees the playbook in the alert itself ("Playbook: §4.1 points_spike") and in the
reconcile failure line. Every rule the monitor can raise has a playbook reference, and CI fails when
a rule lacks one. The two uncovered rules get a short runbook in `ops/monitor.md` until Playbooks
adds a section for them.

## Affected users and systems
On-call (Telegram P1/P2 groups), this service (`internal/monitor`, `cmd/reconcile`, `ops/`). App
users, the backend and the product docs see nothing.

## Constraints
The product docs live in the tripbuddy-point repo and are not edited from here. No new env, table
or endpoint. The band-breach dispatch payload does not change.

## Out of scope
Paging on the reconcile CronJob failure and the phone call after 30 min (Playbooks §7 gaps). Rules
not built yet (dead-letter §4.6, vendor redemption spike §4.7). Identity alerts (no identity
service here).

## Open questions
- Product owner: add Playbooks §4.8 `points_day_high` and §4.9 `cap_streak` (from the runbooks in
  `ops/monitor.md`), then point `monitor.Rules` at them.
