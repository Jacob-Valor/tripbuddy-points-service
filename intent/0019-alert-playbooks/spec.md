# Spec: No alert without a playbook (from intent.md 2026-11-26)
Status: draft. Skills applied: none.

## Requirements
1. Every rule the monitor can raise has one playbook reference in `monitor.Rules`: `§n.n <name>`
   for a Playbooks section, or `ops/monitor.md <heading>` while Playbooks has none (T38 [proposal];
   Playbooks §1 allows "a link from `ops/*.md`").
2. Mapping: `points_spike` → §4.1, `wallet_ledger_mismatch` → §4.2, `events_stalled` → §4.3,
   `points_day_high` → `ops/monitor.md points_day_high`, `cap_streak` → `ops/monitor.md cap_streak`;
   `/reconcile` exit 1 → §4.4.
3. The opening Telegram message (and the acknowledged edit of it) carries one line
   `Playbook: <reference>` after `Opened:` and before `Runbook:`. An alert row whose rule the monitor
   no longer has gets no playbook line. The log sink logs `playbook=`.
4. `/reconcile`'s `reconcile failed` line carries `"playbook":"§4.4 reconcile exit 1"`.
5. `ops/bands.yaml`: each `live_in: cmd/monitor` metric has `playbook:` equal to its rule's reference.
6. CI fails when a rule in `monitor.Rules` has an empty or malformed reference, when an
   `ops/monitor.md <heading>` reference has no `### <heading>` section, when `ops/monitor.md`'s
   "Playbook per alert" table lacks the rule, or when `ops/bands.yaml` disagrees. A rule raised by
   `Evaluate` but missing from `monitor.Rules` already fails `TestRulesListsEveryRule`.

## Design
`monitor.Rules` becomes a table of `Rule{ID, Playbook}`; `monitor.Playbook(rule)` looks it up for
`OpenedText` and `LogSink`. `cmd/reconcile` gets `logFailure` with a `playbook` constant. Tests in
`internal/monitor/bands_test.go` read `ops/bands.yaml` and `ops/monitor.md`. No endpoint, event,
table, migration or setting changes.

`points_day_high` and `cap_streak` do not get a Playbooks mapping: §4.1 starts by turning earning
off, too much for a daily P2 that a holiday or campaign often explains; `cap_streak` is per user
with no kill switch, and §4.7 is per vendor. Each gets a runbook section in `ops/monitor.md` in the
Playbooks step layout.

## Money and security check
No money path changes. The Telegram message already goes to staff-only groups; the playbook line
adds no user data. The band-breach dispatch is unchanged, so nothing new leaves the service.

## Areas of concern
Two rules point at repo runbooks until Playbooks gets §4.8/§4.9 (product owner).

## Open questions carried from intent.md
- Playbooks §4.8 `points_day_high` and §4.9 `cap_streak` (product owner).
