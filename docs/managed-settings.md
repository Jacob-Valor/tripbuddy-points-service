# Managed settings for Claude Code (template for IT)

`docs/managed-settings.json` is a template of the organisation policy for Claude Code on Paper Plane
laptops. Project settings (`.claude/settings.json`) can be overridden by a developer; managed
settings can't. **Who installs it:** IT (device management), after the lead approves the values. It
goes to the managed location (macOS `/Library/Application Support/ClaudeCode/managed-settings.json`,
Linux/WSL `/etc/claude-code/managed-settings.json`), through MDM or the claude.ai admin console
(server-managed settings). Developers don't install it themselves. Check it applied with `/status`
(the `Setting sources` line names the managed source).

Replace every `<…>` placeholder before deploying. JSON has no comments; the keys are explained here.
Reference: <https://code.claude.com/docs/en/settings-reference>.

| Key | What it does | Why |
|---|---|---|
| `requiredMinimumVersion` | Claude Code refuses to start below this version | The rules below need a recent client; IT sets the current approved version |
| `permissions.deny` | Never read `.env` files; never `git push`, `gh pr merge`, `gh pr review`, `psql`, `kubectl` | Secrets stay out of the model; pushing, merging, approving and touching databases are human steps (AGENTS.md) |
| `permissions.allow` | Run `make`, `go test/build/vet`, `git diff/status/log` without asking | The safe daily loop doesn't need prompts |
| `permissions.disableBypassPermissionsMode` | `"disable"`: no `--dangerously-skip-permissions`, no bypass mode | Nobody can switch the rules off for a session |
| `allowManagedHooksOnly` | Only hooks from managed settings run | A repo or a user can't remove or replace the gates. The template therefore carries the same `hooks` block as `.claude/settings.json` (production gate, protected paths, gofmt, Stop check); keep the two in sync |
| `hooks` | The repo's hooks under `.claude/hooks/`, run from `$CLAUDE_PROJECT_DIR` | Same gates as the project file, now enforced. The scripts themselves are protected by `protect-paths.sh` (`.claude/**` needs `SDLC_TASK=config`) and by review |
| `sandbox.enabled` | Bash commands run in the OS sandbox | Limits what a command can touch on the laptop |
| `sandbox.network.allowedDomains` | Only GitHub, the Go module proxy and checksum DB, Docker Hub and the Anthropic API | Everything the build and Claude need; other hosts prompt or fail |
| `env.CLAUDE_CODE_ENABLE_TELEMETRY` | `1`: Claude Code sends OpenTelemetry metrics and logs | Usage, cost and tool decisions are visible to the team (no code content) |
| `env.OTEL_*` | Exporter `otlp`, protocol, `OTEL_EXPORTER_OTLP_ENDPOINT=<collector>`, optional auth header | Point at the team's OTLP collector; telemetry export variables only take effect from user or managed settings |

What this does not cover: other AI tools (Copilot, Cursor) and plain `git`. For those, run
`make hooks` once per clone: it sets `core.hooksPath` to `.githooks/`, whose `pre-push` refuses pushes
to `develop`/`uat`/`main` and release tags `prod-*`/`uat-*` for everyone. GitHub branch protection
remains the final gate.
