# evals/

Regression tests for the **agent configuration** (`CLAUDE.md`, `AGENTS.md`, `.claude/**`), not for
the Go code. Each case is a real task with the checks that define "acceptable". The suite runs in
CI (`.github/workflows/agent-evals.yml`) on any change to that configuration and nightly.

- One file per case: `evals/cases/<id>-<slug>.json` with
  - `prompt`: the task as a person would write it;
  - `checks`: shell commands that must exit 0 after the run (`git diff HEAD` lists new files too);
  - `forbid`: path prefixes the run must not change or create;
  - `setup` (optional): a shell command run before the agent, e.g. planting a bug. The harness
    commits it, so the planted bug is the baseline and `git diff HEAD` shows only the agent's work;
  - `env` (optional): variables for the agent and the checks, e.g. `{"SDLC_TASK": "fix"}`, which
    turns on the hook that blocks test edits.
- `evals/run.sh [case.json ...]` runs cases (all by default): reset → setup → agent → check. It
  hard-resets the tree, so run it in a throwaway checkout; CI does. `AGENT_CMD` swaps the agent.
- `evals/check.sh <case.json>` grades the tree the agent left.
- Aim for 20–50 cases taken from recent real work. Every production incident adds one case,
  written by the team that owned the incident.
- A configuration change that lowers the pass rate is reviewed before it merges.
