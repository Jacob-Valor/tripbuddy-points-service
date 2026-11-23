#!/usr/bin/env bash
# Usage: evals/run.sh [case.json ...]   (default: every evals/cases/*.json)
# For each case: reset the tree to the starting commit, run the case's `setup` and commit it (so a
# planted bug is the baseline and `git diff HEAD` shows only the agent's work), run the agent with
# the case's `env`, then evals/check.sh. Prints the pass rate; exit 0 only if every case passes.
#
# AGENT_CMD (default: claude) is called as: $AGENT_CMD <prompt> <result.json>. Tests use a stand-in.
# Destructive: hard-resets the working tree. Run it in a throwaway checkout (CI) only.
set -uo pipefail

cd "$(dirname "$0")/.." || exit 2
if [ -n "$(git status --porcelain)" ] && [ -z "${EVALS_ALLOW_DIRTY:-}" ]; then
  echo "evals/run.sh resets the tree; commit or stash first (EVALS_ALLOW_DIRTY=1 to override)" >&2
  exit 2
fi

claude_agent() {
  claude -p "$1" \
    --allowedTools "Read,Edit,Write,Grep,Glob,Bash(make *),Bash(go *),Bash(git diff *)" \
    --output-format json > "$2"
}
export -f claude_agent
agent="${AGENT_CMD:-claude_agent}"

base=$(git rev-parse HEAD)
results=$(mktemp -d)
cases=("$@")
[ ${#cases[@]} -eq 0 ] && cases=(evals/cases/*.json)

pass=0
total=0
for c in "${cases[@]}"; do
  total=$((total + 1))
  id=$(jq -r '.id' "$c")
  # Cases are read from the starting commit, so the agent can't edit the case it is graded on.
  spec="$results/$id.case.json"
  git show "$base:$c" > "$spec"

  git reset -q --hard "$base" && git clean -fdxq
  setup=$(jq -r '.setup // empty' "$spec")
  if [ -n "$setup" ]; then
    if ! bash -euo pipefail -c "$setup"; then
      echo "FAIL $id: setup failed"; continue
    fi
    git add -A && git -c user.name=evals -c user.email=evals@localhost commit -qm "eval setup: $id"
  fi

  # Case env (e.g. SDLC_TASK=fix for the test-edit hook) applies to the agent run and the checks.
  env_args=()
  while IFS= read -r kv; do env_args+=("$kv"); done < <(jq -r '.env // {} | to_entries[] | "\(.key)=\(.value)"' "$spec")

  env "${env_args[@]}" bash -c "$agent \"\$1\" \"\$2\"" _ "$(jq -r '.prompt' "$spec")" "$results/$id.result.json" || true
  if env "${env_args[@]}" bash evals/check.sh "$spec"; then
    echo "PASS $id"; pass=$((pass + 1))
  else
    echo "FAIL $id"
  fi
done

git reset -q --hard "$base" && git clean -fdxq
echo "Eval pass rate: ${pass}/${total}"
[ "$pass" -eq "$total" ]
