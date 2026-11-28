## What changed
<!-- What and why, in a few lines. Link the task or issue if there is one. -->

## How I verified it
<!-- The commands you ran and what you checked by hand. Keep the lines below; CI reads them. -->
- Commands:
- iOS: <!-- device or simulator + OS version, or "not a mobile change". "pending" = keep the PR as draft -->
- Android: <!-- device or emulator + API level, or "not a mobile change". "pending" = keep the PR as draft -->
- Screenshots: <!-- mobile or UI change: one screenshot or short recording per platform, dragged in here -->

## Risk
<!-- What could break, what the reviewer should look at most closely, and what is NOT done. -->

## Checklist
- [ ] Title is `type(scope): summary`
- [ ] No secrets, `.env` files or keys in the diff
- [ ] pnpm or bun, one lockfile — no `package-lock.json`, `yarn.lock` or `bun.lockb`
- [ ] Tests added or updated for new logic
- [ ] Under ~400 changed lines, or the reason is in "Risk"
- [ ] One purpose: no file moves, restyles, dependency bumps or rule edits (`AGENTS.md`, `CLAUDE.md`) riding along
- [ ] No open PR does the same task or adds the same helper (`gh pr list --state open --search "<topic>"`)
- [ ] Native change (config plugin, app.json, patches/, ios/, android/, permissions)? It is alone in this PR and the build that proved it is named above
- [ ] Mobile change verified on iOS **and** Android (lines above filled, screenshots attached)
- [ ] I ran the pre-ready audit (`/pr-ready`, or README §4 "Before you press Ready") and read my own diff

AI-assisted: yes / no <!-- if yes, which tool, and what it verified by running -->
