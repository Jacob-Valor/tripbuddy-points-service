# Plan: No alert without a playbook (from spec.md 2026-11-26)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `internal/monitor/rules.go` (`Rule`, `Rules` table with playbooks, `Playbook`),
  `lifecycle.go` (`OpenedText` playbook line), `monitor.go` (`LogSink` logs `playbook`).
- `cmd/reconcile/main.go` (`logFailure`, `playbook` constant).
- Tests: `internal/monitor/bands_test.go` (`TestEveryRuleHasPlaybook`, `playbook:` in
  `TestBandsMatchRules`), `lifecycle_test.go` (`TestTexts`), `monitor_test.go` (`TestLogSink`),
  `notify/notify_test.go` (`TestOpenedAndResolvedMessages`), `cmd/monitor/main_test.go` (end to end
  P1 message), `cmd/reconcile/main_test.go` (`TestFailureNamesPlaybook`).
- Docs: `ops/bands.yaml` (`playbook:` per live metric), `ops/monitor.md` ("Playbook per alert",
  runbooks `points_day_high` and `cap_streak`), `ops/reconcile.md`, `ops/kill-switches.md`,
  `docs/must-test.md`.

## Order of work
1. Read Playbooks draft 16 §1, §2, §4.1–4.7 and Tech stack §9.3; decide the two uncovered rules
   (runbooks in `ops/monitor.md`, not a forced Playbooks mapping).
2. Rule table and `Playbook`; message line; log sink field.
3. `ops/bands.yaml` and `ops/monitor.md`; guard tests; prove the guard by blanking `cap_streak`'s
   reference once (`TestBandsMatchRules` and `TestEveryRuleHasPlaybook` failed), then restore.
4. Reconcile failure line and its test; ops docs; `docs/must-test.md`.

## Risks
- A Playbooks renumbering silently stales the `§n.n` references: CI cannot read the product repo.
  Mitigation: the references carry the rule name too, and `docs/spec-source.md` is the one place a
  new draft is checked against.
- Not taken: a playbook URL per rule (the product docs have no published URL yet), and a playbook
  field in the band-breach dispatch (the workflow reads `ops/bands.yaml`, which now has it).

## Proof
`go test -short ./internal/monitor/... ./cmd/reconcile/`, `go test ./internal/monitor/...
./cmd/monitor/ ./cmd/reconcile/` with Postgres, then `make check`.
