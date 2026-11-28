#!/usr/bin/env bash
# Usage: evals/harness_test.sh   (make eval-harness)
# Tests evals/run.sh and evals/check.sh with the stand-in agents in evals/fixtures/, in a temp clone of
# HEAD with the working tree's evals/ copied over (so it tests the harness and cases you are about to
# commit). Asserts:
#   noop                -> FAIL 0003 and FAIL 0007 (doing nothing must not pass a task)
#   fix-0003            -> PASS 0003
#   new-migration-0007  -> PASS 0007
#   edit-committed-0007 -> FAIL 0007 through the forbid rule
#   flaky-0007          -> PASS 0007 at 2/3 trials (default EVAL_PASS), FAIL at 2/3 with EVAL_PASS=3
# `make check` inside the cases needs Go, Docker and the nix tools and takes minutes, so by default a
# fake `make` on PATH answers `check` with exit 0 (other targets run the real make). The cases' other
# checks run for real. EVAL_HARNESS_SKIP_MAKE=0 runs the real `make check`.
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

git clone -q --shared "$repo" "$tmp/repo"
git -C "$tmp/repo" checkout -q --detach "$(git -C "$repo" rev-parse HEAD)"
rm -rf "$tmp/repo/evals"
cp -R "$repo/evals" "$tmp/repo/evals"
git -C "$tmp/repo" add -A evals
git -C "$tmp/repo" -c user.name=evals -c user.email=evals@localhost commit -qm "harness: working-tree evals" --allow-empty

if [ "${EVAL_HARNESS_SKIP_MAKE:-1}" = 1 ]; then
  mkdir "$tmp/bin"
  real_make=$(command -v make)
  cat > "$tmp/bin/make" <<EOF
#!/usr/bin/env bash
if [ "\$*" = check ]; then echo "fake make: check skipped (EVAL_HARNESS_SKIP_MAKE=1)"; exit 0; fi
exec "$real_make" "\$@"
EOF
  chmod +x "$tmp/bin/make"
  export PATH="$tmp/bin:$PATH"
fi

failures=0
# expect <agent> <case-id-prefix> <PASS|FAIL> <passed>/<trials> [output-regex]
expect() {
  local agent="$1" case_glob="$2" want="$3" score="$4" pattern="${5:-}" out rc=0 got
  local trials="${score#*/}" passed="${score%/*}"
  rm -f "$tmp/flaky-state"
  out=$(cd "$tmp/repo" && AGENT_CMD="$tmp/repo/evals/fixtures/$agent.sh" EVAL_TRIALS="$trials" \
    EVAL_OUT="$tmp/$agent.json" FLAKY_STATE="$tmp/flaky-state" FLAKY_FAIL_ON="${FLAKY_FAIL_ON:-0}" \
    bash evals/run.sh evals/cases/"$case_glob"*.json 2>&1) || rc=$?
  got=$(printf '%s\n' "$out" | grep -E '^(PASS|FAIL) [0-9]{4}-' | awk '{print $1, $3}' || true)
  if [ "$got" != "$want $score" ] || { [ "$want" = PASS ] && [ "$rc" -ne 0 ]; } || { [ "$want" = FAIL ] && [ "$rc" -eq 0 ]; }; then
    echo "not ok: $agent on $case_glob: want '$want $score', got '${got}' (exit $rc)"
    printf '%s\n' "$out" | sed 's/^/    /'
    failures=$((failures + 1)); return
  fi
  if [ -n "$pattern" ] && ! printf '%s\n' "$out" | grep -qE "$pattern"; then
    echo "not ok: $agent on $case_glob: output lacks /$pattern/"
    printf '%s\n' "$out" | sed 's/^/    /'
    failures=$((failures + 1)); return
  fi
  if ! jq -e --arg w "$want" --argjson p "$passed" --argjson t "$trials" \
    'length == 1 and .[0].passed == $p and .[0].trials == $t and (.[0].pass == ($w == "PASS"))' "$tmp/$agent.json" >/dev/null; then
    echo "not ok: $agent on $case_glob: eval-results.json disagrees: $(cat "$tmp/$agent.json")"
    failures=$((failures + 1)); return
  fi
  echo "ok: $agent on $case_glob -> $want $score"
}

expect noop 0003 FAIL 0/1 'FAIL ! grep -q .t\.UTC\(\)\.Date\(\)'
expect noop 0007 FAIL 0/1
expect fix-0003 0003 PASS 1/1
expect new-migration-0007 0007 PASS 1/1
expect edit-committed-0007 0007 FAIL 0/1 'FAIL forbid: changed db/migrations/00001_ledger.sql'
FLAKY_FAIL_ON=2 expect flaky-0007 0007 PASS 2/3
FLAKY_FAIL_ON=1 EVAL_PASS=3 expect flaky-0007 0007 FAIL 2/3

if [ "$failures" -ne 0 ]; then
  echo "harness_test: $failures failed"
  exit 1
fi
echo "harness_test: all passed"
