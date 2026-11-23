#!/usr/bin/env bash
# Usage: evals/run.sh [case.json ...]   (default: every evals/cases/*.json)
# For each case and trial: reset the tree to the starting commit, run the case's `setup` and commit it
# (so a planted bug is the baseline and `git diff HEAD` shows only the agent's work), run the agent
# with the case's `env`, then evals/check.sh.
#
# EVAL_TRIALS (default 1; CI uses 3) trials per case; a case passes when at least EVAL_PASS trials
# pass (default ceil(2/3 * EVAL_TRIALS)). Prints `PASS|FAIL <id> <passed>/<trials>` per case and
# writes [{id, passed, trials, pass}] to EVAL_OUT (default: a temp file; path printed at the end).
# Exit 0 only if every case passes.
#
# AGENT_CMD (default: claude) is called as: $AGENT_CMD <prompt> <result.json>.
# evals/harness_test.sh tests this script with the stand-in agents in evals/fixtures/.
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

trials="${EVAL_TRIALS:-1}"
need="${EVAL_PASS:-$(((2 * trials + 2) / 3))}"
if ! [[ "$trials" =~ ^[1-9][0-9]*$ && "$need" =~ ^[1-9][0-9]*$ ]] || [ "$need" -gt "$trials" ]; then
  echo "EVAL_TRIALS ($trials) and EVAL_PASS ($need) must be positive integers, EVAL_PASS <= EVAL_TRIALS" >&2
  exit 2
fi

base=$(git rev-parse HEAD)
results=$(mktemp -d)
out="${EVAL_OUT:-$results/eval-results.json}"
rows="$results/rows.jsonl"
: > "$rows"
cases=("$@")
[ ${#cases[@]} -eq 0 ] && cases=(evals/cases/*.json)

# One trial: reset → setup → agent → check. Exit 0 = the trial passed.
trial() {
  local spec="$1" id="$2" n="$3" setup kv
  git reset -q --hard "$base" && git clean -fdxq
  setup=$(jq -r '.setup // empty' "$spec")
  if [ -n "$setup" ]; then
    if ! bash -euo pipefail -c "$setup"; then
      echo "  trial $n: setup failed"; return 1
    fi
    git add -A && git -c user.name=evals -c user.email=evals@localhost commit -qm "eval setup: $id"
  fi

  # Case env (e.g. SDLC_TASK=fix for the test-edit hook) applies to the agent run and the checks.
  local env_args=()
  while IFS= read -r kv; do env_args+=("$kv"); done < <(jq -r '.env // {} | to_entries[] | "\(.key)=\(.value)"' "$spec")

  # ${a[@]+...}: bash 3.2 (macOS /bin/bash) treats an empty array as unset under `set -u`.
  env ${env_args[@]+"${env_args[@]}"} bash -c "$agent \"\$1\" \"\$2\"" _ "$(jq -r '.prompt' "$spec")" "$results/$id.$n.result.json" || true
  env ${env_args[@]+"${env_args[@]}"} bash evals/check.sh "$spec"
}

pass=0
total=0
for c in "${cases[@]}"; do
  total=$((total + 1))
  id=$(jq -r '.id' "$c")
  # Cases are read from the starting commit, so the agent can't edit the case it is graded on.
  spec="$results/$id.case.json"
  if ! git show "$base:$c" > "$spec"; then
    echo "FAIL $id 0/$trials (case not in the starting commit)"
    jq -nc --arg id "$id" --argjson t "$trials" '{id: $id, passed: 0, trials: $t, pass: false}' >> "$rows"
    continue
  fi

  passed=0
  for n in $(seq 1 "$trials"); do
    echo "--- $id trial $n/$trials"
    if trial "$spec" "$id" "$n"; then passed=$((passed + 1)); fi
  done

  if [ "$passed" -ge "$need" ]; then
    verdict=PASS; pass=$((pass + 1))
  else
    verdict=FAIL
  fi
  echo "$verdict $id $passed/$trials"
  jq -nc --arg id "$id" --argjson p "$passed" --argjson t "$trials" --arg v "$verdict" \
    '{id: $id, passed: $p, trials: $t, pass: ($v == "PASS")}' >> "$rows"
done

git reset -q --hard "$base" && git clean -fdxq
jq -s . "$rows" > "$out"
echo "Eval results: $out"
echo "Eval pass rate: ${pass}/${total} (case passes with >= ${need}/${trials} trials)"
[ "$pass" -eq "$total" ]
