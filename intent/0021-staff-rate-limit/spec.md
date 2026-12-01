# Spec: Per-staff-user rate limit in the staff API (from intent.md 2026-11-26)
Status: draft. Skills applied: none.

## Requirements
1. Every `/api/v1/admin/*` request that passed `requireStaff` spends one token of its subject's
   budget before the permission check: writes (anything but GET and HEAD) or reads.
2. Writes: [10] per minute sustained, burst [5] (`STAFF_WRITES_PER_MINUTE`, `STAFF_WRITE_BURST`).
   Five writes at once pass, the sixth waits 6 s; the 11th write inside one minute is refused.
3. Reads: [120] per minute, all of them at once if need be (`STAFF_READS_PER_MINUTE`; burst = rate).
4. Over a budget: 429, envelope code `RATE_LIMIT_EXCEEDED` (the code tripbuddy-backend's limiter
   uses), message "Too many requests. Please wait and try again.", `details.retry_after_seconds`
   and header `Retry-After`, both whole seconds rounded up, at least 1.
5. One subject's budgets never affect another subject; reads and writes never affect each other.
6. A request without a valid staff token answers 401 as today and spends nothing.
7. Memory stays bounded: a subject idle for a full refill is dropped.
8. Env values below 1 stop `cmd/admin` at start-up.

## Design
- `internal/platform/ratelimit`: `Rule{PerMinute, Burst}`, `Limiter.Allow(key) (bool, wait)`, GCRA
  (one "bucket full again" time per key, integer durations, injected clock). A sweep at most once
  per refill period drops keys whose bucket is full.
- `internal/platform/httpx.TooManyRequests(w, r, wait)`: the 429 answer (requirement 4).
- `internal/adminapi`: `Deps.Limits{Writes, Reads}` on the `Deps.Now` clock (the one step-up
  uses); middleware `limit` after `requireStaff`, before permission and step-up checks;
  a refused call logs `staff rate limited` with `staff`, `budget`, `retry_after`, `request_id`.
- `internal/config.Admin`: the three `STAFF_*` env values, defaults [10], [5], [120].
- Contract: every staff operation in `contracts/http/admin.openapi.json` documents 429 with
  `Retry-After`; `docs/openapi.json` regenerated.
- No tables, migrations, events or jobs.

## Money and security check
No money path changes: a refused request does nothing. The key is the verified `sub`, so a caller
cannot spend another user's budget. With 2 replicas a user gets up to twice each budget, accepted
because the staff ingress caps 5 rps; an exact cross-pod limit needs shared state (T26 trigger).

## Areas of concern
A permission-refused request still spends a token (the limit runs first so probing permissions is
also limited). Tech lead.

## Open questions carried from intent.md
None.
