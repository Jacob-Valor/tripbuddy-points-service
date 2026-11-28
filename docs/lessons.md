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

### 2026-11-23 — Eval 0009 drifted after refactor 0003
- What happened: case `0009-bounded-transactions` grepped `internal/ledger/pgrepo/repo.go` for
  `lock_timeout`. Refactor 0003 moved the pool settings to `internal/platform/pgutil/pgutil.go`, so
  the case failed even for a correct agent. Nothing noticed: the harness had no test of its own,
  and the plans of 0001 and 0002 kept naming deleted paths (`internal/store/`).
- Detected by: AI-SDLC audit (read-only review), not by CI.
- Kill switch used: none.
- Root cause: eval cases and plans cite paths and test names as plain strings. The 0003 docs pass
  updated the cases' `forbid` lists but not their `checks` commands, and nothing ran the cases.
- Fix: case 0009 points at `internal/platform/pgutil/pgutil.go`; every case re-checked against
  `go test -list . ./...`; `evals/harness_test.sh` (`make eval-harness`, in `make lint-ci`) proves
  the grading with stand-in agents; CI `plan-sync` makes `plan.md` move with the code; the 0001 and
  0002 plans were updated (paths only).
- Eval added: none; the harness test covers the grader itself.
- Intent: none.

### 2026-11-23 — Code for intent 0001 written before spec.md and plan.md
- What happened: the ledger, earn rule and endpoints were coded straight from intent.md; spec.md
  and plan.md did not exist, and the docs promised Make targets that were not there. Review scored
  the repo 5/10.
- Detected by: repo review (no production impact; not deployed).
- Kill switch used: none.
- Root cause: the Design and Build stages were skipped under time pressure; nothing blocks code
  without a spec.
- Fix: spec.md and plan.md written afterwards to describe the code; docs and Makefile reconciled.
  Process exception, not a precedent. Their first status line said "accepted retroactively by the
  author", which is not acceptance: the author cannot approve. They stay pending until the product
  owner and tech lead merge them.
- Eval added: none (process, not agent behavior).
- Intent: none.
