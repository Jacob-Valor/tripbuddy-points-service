#!/usr/bin/env bash
# PreToolUse (Bash): the agent may act up to the production gate and never past it.
# Blocks, unless the release manager set RELEASE_APPROVAL=<name and ticket> for this session:
#   - production deploys/migrations (prod|production + deploy/migrate/goose/psql/kubectl/helm/…);
#   - release tags (git tag prod-*/uat-*) and pushing tags (--tags, refs/tags, prod-*/uat-*);
#   - pushes to develop/uat/main (incl. HEAD:main, a bare push from those branches) and force pushes;
#   - gh pr merge, gh pr review --approve, gh release create, gh workflow run … prod/production.
# Exit 2 blocks the command; the message on stderr goes to Claude.
set -euo pipefail

input=$(cat)
cmd=$(jq -r '.tool_input.command // empty' <<<"$input")
[ -z "$cmd" ] && exit 0
[ -n "${RELEASE_APPROVAL:-}" ] && exit 0
cwd=$(jq -r '.cwd // empty' <<<"$input")
cwd="${cwd:-${CLAUDE_PROJECT_DIR:-$(pwd)}}"

block() {
  echo "Blocked: $1. This is a human step: the lead merges, approves and promotes (develop → uat → main, tags uat-*/prod-*); production needs the release manager to set RELEASE_APPROVAL=<their name and ticket> for this session. Prepare it (branch, draft PR, release notes) and stop here." >&2
  exit 2
}

lower=$(tr '[:upper:]' '[:lower:]' <<<"$cmd")
if [[ "$lower" =~ (^|[^a-z])(prod|production)([^a-z]|$) ]] &&
   [[ "$lower" =~ (deploy|migrate|goose|psql|kubectl|helm|rollout|docker[[:space:]]+push) ]]; then
  block "production deploy/migration"
fi

protected='^(main|uat|develop)$'

# Checks one `git … push …` command (its words after "push").
check_push() {
  local w refspecs=() dst branch
  branch=$(git -C "$cwd" symbolic-ref --short HEAD 2>/dev/null | tr '[:upper:]' '[:lower:]' || true)
  for w in "$@"; do
    case "$w" in
      --tags|--follow-tags|--mirror|--all) block "git push $w" ;;
      -f|--force|--force-with-lease*|--force-if-includes) block "force push ($w)" ;;
      --*=*|--*|-*) ;;
      *) refspecs+=("$w") ;;
    esac
  done
  # First non-option word is the remote; the rest are refspecs.
  if [ "${#refspecs[@]}" -le 1 ]; then
    [[ "$branch" =~ $protected ]] && block "git push from $branch"
    return 0
  fi
  for w in "${refspecs[@]:1}"; do
    [[ "$w" == +* ]] && block "force push ($w)"
    dst="${w##*:}"
    dst="${dst#refs/heads/}"
    [ "$dst" = head ] && dst="$branch"
    [[ "$dst" =~ $protected ]] && block "git push to $dst"
    [[ "$w" == *refs/tags/* || "$w" =~ (^|[:/])(prod|uat)- ]] && block "git push of tag $w"
  done
  return 0
}

# Split on ; && || | and newlines; check each simple command.
while IFS= read -r seg; do
  read -r -a words <<<"$seg" || true
  [ "${#words[@]}" -eq 0 ] && continue
  joined=" ${words[*]} "
  # Skip leading env assignments (FOO=bar git push …).
  i=0
  while [ "$i" -lt "${#words[@]}" ] && [[ "${words[$i]}" =~ ^[a-z_][a-z0-9_]*= ]]; do i=$((i + 1)); done
  tool="${words[$i]:-}"
  case "$tool" in
    git)
      # Find the git subcommand, skipping global options (-C dir, -c k=v, --git-dir=…).
      j=$((i + 1))
      while [ "$j" -lt "${#words[@]}" ]; do
        case "${words[$j]}" in
          -C|-c) j=$((j + 2)) ;;
          -*) j=$((j + 1)) ;;
          *) break ;;
        esac
      done
      sub="${words[$j]:-}"
      case "$sub" in
        tag) [[ "$joined" =~ [[:space:]](refs/tags/)?(prod|uat)- ]] && block "release tag (git tag prod-*/uat-*)" ;;
        push) check_push "${words[@]:$((j + 1))}" ;;
      esac
      ;;
    gh)
      case "$joined" in
        *" pr merge "*) block "gh pr merge" ;;
        *" pr review "*)
          [[ "$joined" =~ [[:space:]](--approve|-a)[[:space:]] ]] && block "gh pr review --approve" ;;
        *" release create "*) block "gh release create" ;;
        *" workflow run "*)
          [[ "$joined" =~ [^a-z](prod|production)([^a-z]|$) ]] && block "gh workflow run for production" ;;
      esac
      ;;
  esac
done < <(sed -E 's/(&&|\|\||;|\|)/\n/g' <<<"$lower")
exit 0
