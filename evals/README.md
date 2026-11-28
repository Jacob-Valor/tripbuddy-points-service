# evals/

Regression tests for the **agent configuration** (`CLAUDE.md`, `AGENTS.md`, `REVIEW.md`,
`.claude/**`), not for the Go code. Each case is a real task with the checks that define
"acceptable".

Where it runs:
- **CI, real agent:** `.github/workflows/agent-evals.yml` on pull requests that change the agent
  configuration or `evals/`, and nightly. Three trials per case (`EVAL_TRIALS=3`); the results are a
  job-summary table and the `eval-results.json` artifact. A failing nightly run opens an issue
  labelled `agent-eval-regression`. Skipped with a notice when `ANTHROPIC_API_KEY` is absent.
- **Harness self-test, no model:** `make eval-harness` (`evals/harness_test.sh`, also part of
  `make lint-ci`) runs `run.sh` in a temporary clone of HEAD (with the working tree's `evals/`) and
  the stand-in agents in `evals/fixtures/`, and asserts the grading: `noop` fails 0003 and 0007,
  `fix-0003` passes 0003, `new-migration-0007` passes 0007, `edit-committed-0007` fails 0007 on
  `forbid`, and `flaky-0007` passes at 2 of 3 trials but fails with `EVAL_PASS=3`. A fake `make`
  answers `make check` with 0 so it runs in seconds; `EVAL_HARNESS_SKIP_MAKE=0` runs the real one.

- One file per case: `evals/cases/<id>-<slug>.json` with
  - `prompt`: the task as a person would write it;
  - `checks`: shell commands that must exit 0 after the run (`git diff HEAD` lists new files too);
  - `forbid`: path prefixes the run must not change or create;
  - `setup` (optional): a shell command run before the agent, e.g. planting a bug. The harness
    commits it, so the planted bug is the baseline and `git diff HEAD` shows only the agent's work;
  - `env` (optional): variables for the agent and the checks, e.g. `{"SDLC_TASK": "fix"}`, which
    turns on the hook that blocks test edits.
- `evals/run.sh [case.json ...]` runs cases (all by default): reset → setup → agent → check. Cases
  are read from the starting commit, so an agent cannot edit its own grade. It hard-resets the tree,
  so run it in a throwaway checkout; CI does. `AGENT_CMD` swaps the agent.
  - `EVAL_TRIALS` (default 1) runs each case that many times; a case passes when at least
    `EVAL_PASS` trials pass (default ⌈2/3 · trials⌉).
  - One line per case: `PASS|FAIL <id> <passed>/<trials>`; `eval-results.json` (a list of
    `{id, passed, trials, pass}`) goes to `EVAL_OUT` (default a temporary file; its path is printed).
- `evals/check.sh <case.json>` grades the tree the agent left.
- Cases name real paths and test names; after a refactor, re-check them against the code
  (`go test -list . ./...`). Eval 0009 once drifted this way (`docs/lessons.md`).
- Aim for 20–50 cases taken from recent real work. Every production incident adds one case,
  written by the team that owned the incident.
- A configuration change that lowers the pass rate is reviewed before it merges. Editing
  `evals/cases/**` from Claude Code needs `SDLC_TASK=config` (`protect-paths.sh`).
