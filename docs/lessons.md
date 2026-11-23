# Lessons

One entry per incident or near miss, newest first. Agents read this file when diagnosing; each
entry also adds an eval case (`evals/cases/`) and, if an agent caused it, a line in AGENTS.md
"Things agents get wrong".

## Template

### YYYY-MM-DD — <title>
- What happened:
- Detected by: band / P1 alert / user report
- Kill switch used:
- Root cause:
- Fix: <PR link>
- Eval added: evals/cases/<id>.json
- Intent: intent/<id>-<slug>/ (if follow-up work)

## Entries

### 2026-11-23 — Code for intent 0001 written before spec.md and plan.md
- What happened: the ledger, earn rule and endpoints were coded straight from intent.md; spec.md
  and plan.md did not exist, and the docs promised Make targets that were not there. Review scored
  the repo 5/10.
- Detected by: repo review (no production impact; not deployed).
- Kill switch used: none.
- Root cause: the Design and Build stages were skipped under time pressure; nothing blocks code
  without a spec.
- Fix: spec.md and plan.md written retroactively to describe the code (status "accepted
  retroactively"); docs and Makefile reconciled. Process exception, not a precedent.
- Eval added: none (process, not agent behavior).
- Intent: none.
