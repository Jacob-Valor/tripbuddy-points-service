# Points dashboard

Staff screens at `points-admin.<domain>` (AdminDashboard draft 1): kill switches, adjustments with a
second approver, wallet lookup, monitor alerts and the monthly report. Two processes behind one host:
`cmd/dashboard` (the app, no database) and `cmd/admin` (the staff API, role `points_admin`).

## Who can do what

Permissions come from the backend staff token (`aud=points-dashboard`, claim `bp`, 15 minutes):

| Permission | Allows |
|---|---|
| `bp.read` | overview, adjustments list, wallets, kill switches (view), alerts |
| `bp.adjust` | request an adjustment (applies at once up to 1,000 points, alone, per user 24 h and per requester per day) |
| `bp.approve` | approve another person's request; reject it, or withdraw your own (status `withdrawn`, intent 0022) |
| `bp.kill_switch` | turn kill switches off and on (reason required) |
| `bp.report` | list and download monthly reports |

Removing a permission in the backend takes effect within 15 minutes (the next token renewal).

A request still pending 72 h after it was made expires (Spec Appendix A): status `expired`, decided
by `system` at that instant, nothing written to the ledger. No job runs for it: the adjustments list,
an adjustment's page and any approve or reject store it the first time they meet it.

## Sign-in strength

Every staff token must come from `JWT_ISSUER` (identity), carry a session id (`sid`) and a key id
`YYYY-MM-<n>`; clocks may differ by 30 s (ID7). Intent: `intent/0016-staff-mfa`.

| Rule | Setting | Refusal |
|---|---|---|
| TOTP at sign-in (T36, ID13): every call refused unless `amr` contains `totp` | `STAFF_REQUIRE_TOTP` (default `false`; off through 0a, **on before 1a**) | 403 `MFA_REQUIRED` |
| Step-up (ID13): approve, reject, and turning a kill switch back **on** need a sign-in at most this old; turning a switch **off** never does | `STEP_UP_MAX_AGE` (default `5m`) | 403 `STEP_UP_REQUIRED` |

The dashboard shows both as "Confirm with your authenticator code" in the staff member's language.
Until the backend's `POST /api/v1/auth/step-up` and the dashboard's code field exist (T36, to
build), signing out and in again gives a fresh `auth_time`; a token renewal does not (ID15).

**Turning TOTP on (before 1a).** Only after identity refuses staff tokens without `totp` and every
`ADMIN_*` account has enrolled: set `STAFF_REQUIRE_TOTP: "true"` for `points-admin` in
`k8s/<env>/manifests.yaml`, UAT first, and check that a TOTP sign-in still opens the overview. To
undo, set it back to `"false"` (no data changes either way).

## When something is wrong

| Symptom | Check | Fix |
|---|---|---|
| Sign-in fails for everyone | backend `/api/v1/auth/staff-token` and `/.well-known/jwks.json` | backend on-call; points cannot issue tokens |
| "AUTHENTICATION_ERROR" after sign-in | `points-admin` logs (`jwks refresh failed`, `keys_age`); `JWKS_URL` reachable from the pod; token `iss` = `JWT_ISSUER`, `kid` = `YYYY-MM-<n>`, `sid` present | While fetches fail, the last good keys are kept up to `JWKS_STALE_IF_ERROR` (24 h, ID6), then every call fails; a new key needs one successful fetch |
| Every call answers `MFA_REQUIRED` | `STAFF_REQUIRE_TOTP` is on and the token's `amr` has no `totp` | sign in with the authenticator code; if identity issued it, report to identity on-call |
| Approve, reject or "turn on" answers `STEP_UP_REQUIRED` | the sign-in is older than `STEP_UP_MAX_AGE` (5 min) | confirm with the authenticator code (sign in again) and retry |
| Page loads but API calls 403/404 at the edge | ingress allow-list (`points-staff`, D2) | add the office/VPN range in `k8s/<env>/manifests.yaml` |
| Blank page | browser console; `curl https://points-admin.<domain>/healthz` (503 = image built without the app) | rebuild the dashboard image (`docker build --target dashboard .`) |
| Approve answers `SAME_APPROVER` | the approver requested it | another person with `bp.approve` approves |
| Approve answers `SELF_ADJUSTMENT` | the request moves the approver's own wallet (`user_id` = their `sub` or claim `app_sub`, intent 0029) | another person with `bp.approve` approves |
| Approve or reject answers `ADJUSTMENT_EXPIRED` (409) | the request was pending 72 h or more; it is now stored as `expired` (audit `adjustment.expired`, actor `system`) | if the correction is still needed, request it again |
| Withdraw answers `ALREADY_DECIDED` (409) | someone approved, rejected or withdrew it first; the page shows the stored status after a refresh | an approved one moved points: correct it with a new adjustment |
| Approve answers `INSUFFICIENT_BALANCE` | the user spent points since the request | reject and request the smaller amount |
| A screen answers `RATE_LIMIT_EXCEEDED` (429) | `points-admin` logs: `staff rate limited` with `staff` (the token's `sub`), `budget` (`write` or `read`) and `retry_after` | wait the `Retry-After` seconds. Per staff user and pod: writes [10]/min with a burst of [5], reads [120]/min. A script or a stuck screen repeating a call is the usual cause; raise `STAFF_WRITES_PER_MINUTE`, `STAFF_WRITE_BURST` or `STAFF_READS_PER_MINUTE` only after finding why |

## Release

Image `tripbuddy-points-dashboard` (target `dashboard`) with the app embedded; config only from env
(`BACKEND_URL`, `ENVIRONMENT`). Headers (CSP, HSTS, framing) are tested in
`internal/dashboard`; the end-to-end run (`web/e2e`) uses the compose stack in CI.
