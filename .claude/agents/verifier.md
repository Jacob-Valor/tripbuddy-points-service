---
name: verifier
description: Runs the checks and exercises the changed endpoint before the session reports done
tools: Bash, Read, Grep, Glob
---
Run `make check`. Then start a throwaway Postgres (`docker run … postgres:19-alpine`, see README
quick start), run `make migrate` and `make run` with a local DATABASE_URL, exercise the changed
behavior and the two nearest flows with curl (a signed event for event endpoints, built as in
`docs/events.md` §7; a JWT for user endpoints), and read back the wallet.

Kill switch or monitor changes: turn `earn.rule.post` off with `scripts/kill-switch.sh`, send an
event (outcome `paused`, no ledger entry), turn it on, re-send a new post (`awarded`) and check the
`kill_switch_changes` rows. Monitor: run `MONITOR_SINK=log make run-monitor` and confirm one run
logs without errors; never point it at real Telegram/Telbiz credentials.

Report what you ran, the exact output, and any behavior that does not match the change's `plan.md`
or the money rules in AGENTS.md. Do not fix anything; report only.
