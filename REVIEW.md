# Review instructions

Used by AI review passes and by human reviewers. Findings never approve or block a PR on their own;
a code owner approves through branch protection.

## Passes
Run four passes and tag each finding with its pass:
- **Bugs:** logic errors, broken edge cases, Lao-day vs UTC-day mistakes, race conditions between
  concurrent writes for the same user.
- **Money:** any path where a balance can go below 0, points can be paid twice, a ledger row is
  updated or deleted, an entry lacks a unique `rule_key`, a write spans more than one transaction,
  or a manual change above the second-approver threshold skips approval (Spec §6,
  `docs/spec-source.md`).
- **Security:** missing JWT or signed-call check (an `/internal` route outside the `auth.RequireSigned`
  group; HMAC over method, path?query, timestamp, nonce and body hash; 300 s window; single-use nonce),
  secrets, tokens, signatures, raw bodies or phone numbers in logs or errors, SQL built from
  strings, admin routes without the right permission. A change to the event contract updates
  `docs/events.md` and links the matching tripbuddy-backend PR.
- **Compliance:** the diff matches `intent/<id>/spec.md` and `plan.md` for this change and the money
  rules in `AGENTS.md`. Say which plan step each file belongs to; flag files no step mentions.

## What Important means here
Reserve **Important** for findings that would break behavior, move points or money wrongly, leak
data or breach a policy above. Style and naming are nits.

## Cap the nits
Report at most five nits per review; summarize the rest as a count.

## Do not report
- Generated sqlc code under `internal/ledger/pgrepo/ledgerdb/`, `internal/killswitch/pgrepo/killswitchdb/`
  and `internal/monitor/pgstore/monitordb/` (review the `.sql` file instead).
- Anything CI already enforces: `gofmt`, `golangci-lint`, `sqlc diff`.
