# Points dashboard

Staff screens at `points-admin.<domain>` (AdminDashboard draft 1): kill switches, adjustments with a
second approver, wallet lookup, monitor alerts and the monthly report; later intents added more,
among them vendor payables (`ops/vendor-payable.md`), creator cash (`ops/creator-close.md`) and
creator payouts (`ops/payout.md`). Two processes behind one host:
`cmd/dashboard` (the app, no database; it also forwards identity's four staff session calls to
`IDENTITY_URL`) and `cmd/admin` (the staff API, role `points_admin`).

## Who can do what

Permissions come from identity's staff pass (`aud=points-dashboard`, claim `bp`, 15 minutes), granted
in identity (two super-admins per grant, ID16); the backend role grants nothing:

| Permission | Allows |
|---|---|
| `bp.read` | overview, adjustments list, wallets, kill switches (view), alerts |
| `bp.adjust` | request an adjustment (applies at once up to 1,000 points, alone, per user 24 h and per requester per day) |
| `bp.approve` | approve another person's request; reject it, or withdraw your own (status `withdrawn`, intent 0022) |
| `bp.kill_switch` | turn kill switches off and on (reason required) |
| `bp.report` | list and download monthly reports |
| `bp.payout` | creator payouts: candidates, build, batches, the transfer file (fresh sign-in), transfer records and holds; approving or rejecting a batch, and a confirmed record of a transfer already made (also a fresh sign-in), also need `bp.approve` (`ops/payout.md`) |
| `bp.ban` | show Ban / Unban on User status (intent 0059); they call tripbuddy-backend, which allows only its super-admins (the backend's super-admin role, `ADMIN_SUPER`) and checks step-up. Opens no points route |

Removing a grant in identity takes effect within 15 minutes (the next pass renewal).

A request still pending 72 h after it was made expires (Spec Appendix A): status `expired`, decided
by `system` at that instant, nothing written to the ledger. No job runs for it: the adjustments list,
an adjustment's page and any approve or reject store it the first time they meet it.

## Sign-in (intent 0040, ID26)

1. Email and password sign in to tripbuddy-backend at `BACKEND_URL`, as before
   (`/api/v1/auth/login`; its token lasts 120 minutes and renews at `/api/v1/auth/refresh`).
2. The 6-digit authenticator code, or one recovery code (each works once), goes with that backend
   token to identity's `POST /api/v1/auth/staff/session`. Identity checks the token at the
   backend's `/auth/me`, the `ADMIN_*` role, the code (five wrong codes lock for 15 minutes) and a
   grant for `points-dashboard`, and answers a 15-minute staff pass and a staff refresh token. The
   session ends 12 hours after sign-in.
3. A minute before the pass ends, the dashboard calls `staff/refresh` (single use) with the backend
   token; when identity answers `AUTHENTICATION_ERROR` (the backend token expired), it refreshes
   the backend token first and calls again. Any other refusal signs out.
4. An account without an authenticator is sent to the enrolment step: the enrolment code two
   super-admins issued and approved (`scripts/staff-mfa.sh` in identity) goes to
   `staff/totp/enroll`, which shows the `otpauth://` link, the key to type into the app and the 10
   recovery codes once (no QR code). The first code then opens the session.

The browser calls `/api/v1/auth/staff/{session,refresh,step-up,totp/enroll}` on this host;
`cmd/dashboard` forwards exactly these to `IDENTITY_URL` and refuses every other identity path
(405). Identity sees the dashboard pod as the caller's address (it trusts `X-Forwarded-For` only
from its own proxy). Sign out forgets both sessions in the tab: identity has no staff sign-out
route, so the staff refresh token stays valid until the 12-hour cap.

## Sign-in strength

Every staff token must come from `JWT_ISSUER` (identity), carry a session id (`sid`) and a key id
`YYYY-MM-<n>`; clocks may differ by 30 s (ID7). Intent: `intent/0016-staff-mfa`.

| Rule | Setting | Refusal |
|---|---|---|
| TOTP at sign-in (T36, ID13): every call refused unless `amr` contains `totp` | `STAFF_REQUIRE_TOTP` (default `false`; off through 0a, **on before 1a**) | 403 `MFA_REQUIRED` |
| Step-up (ID13): approve, reject, and turning a kill switch back **on** need a sign-in at most this old; turning a switch **off** never does | `STEP_UP_MAX_AGE` (default `5m`) | 403 `STEP_UP_REQUIRED` |

The dashboard asks for the authenticator code when either comes back, sends it to identity's
`POST /api/v1/auth/staff/step-up` with the staff refresh token, takes the new pass (fresh
`auth_time`, same 12-hour cap) and sends the refused call once more. Cancel leaves "Confirm with
your authenticator code" on screen.

**Turning TOTP on (before 1a).** Only after identity refuses staff tokens without `totp` and every
`ADMIN_*` account has enrolled: set `STAFF_REQUIRE_TOTP: "true"` for `points-admin` in
`k8s/<env>/manifests.yaml`, UAT first, and check that a TOTP sign-in still opens the overview. To
undo, set it back to `"false"` (no data changes either way).

## When something is wrong

| Symptom | Check | Fix |
|---|---|---|
| Sign-in fails for everyone after the password | `points-dashboard` logs (`identity unreachable` = 502 from the forwarder); `IDENTITY_URL` reachable from the pod; identity's `/api/v1/auth/staff/session` and `/.well-known/jwks.json`; "Sign-in is unavailable" with `STATUS_UNAVAILABLE` = identity cannot reach the backend's `/auth/me` | identity on-call (backend on-call for `/auth/me`); points cannot issue passes |
| The password is refused for everyone | `BACKEND_URL` in `points-config`; the backend's `/api/v1/auth/login`; browser console (CSP `connect-src` names the `BACKEND_URL` origin) | backend on-call |
| "Your account has no Buddy Point permissions" after the code | identity answered `AUTHORIZATION_ERROR`: not an `ADMIN_*` account or no grant for `points-dashboard` | a super-admin requests the grant, a second approves (identity) |
| "AUTHENTICATION_ERROR" after sign-in | `points-admin` logs (`jwks refresh failed`, `keys_age`); `JWKS_URL` reachable from the pod; token `iss` = `JWT_ISSUER`, `kid` = `YYYY-MM-<n>`, `sid` present | While fetches fail, the last good keys are kept up to `JWKS_STALE_IF_ERROR` (24 h, ID6), then every call fails; a new key needs one successful fetch |
| Every call answers `MFA_REQUIRED` | `STAFF_REQUIRE_TOTP` is on and the token's `amr` has no `totp` | sign in with the authenticator code; if identity issued it, report to identity on-call |
| Approve, reject or "turn on" answers `STEP_UP_REQUIRED` | the sign-in is older than `STEP_UP_MAX_AGE` (5 min) | enter the authenticator code in the prompt; if it keeps asking, the renewed token has no fresh `auth_time` (identity) |
| Page loads but API calls 403/404 at the edge | ingress allow-list (`points-staff`, D2) | add the office/VPN range in `k8s/<env>/manifests.yaml` |
| Blank page | browser console; `curl https://points-admin.<domain>/healthz` (503 = image built without the app) | rebuild the dashboard image (`docker build --target dashboard .`) |
| Approve answers `SAME_APPROVER` | the approver requested it | another person with `bp.approve` approves |
| Approve answers `SELF_ADJUSTMENT` | the request moves the approver's own wallet (`user_id` = their `sub` or claim `app_sub`, intent 0029), or the voucher refund is for the approver's own voucher (intent 0056) | another person with `bp.approve` approves |
| Approve or reject answers `ADJUSTMENT_EXPIRED` (409) | the request was pending 72 h or more; it is now stored as `expired` (audit `adjustment.expired`, actor `system`) | if the correction is still needed, request it again |
| Withdraw answers `ALREADY_DECIDED` (409) | someone approved, rejected or withdrew it first; the page shows the stored status after a refresh | an approved one moved points: correct it with a new adjustment |
| Approve answers `INSUFFICIENT_BALANCE` | the user spent points since the request | reject and request the smaller amount |
| A screen answers `RATE_LIMIT_EXCEEDED` (429) | `points-admin` logs: `staff rate limited` with `staff` (the token's `sub`), `budget` (`write` or `read`) and `retry_after` | wait the `Retry-After` seconds. Per staff user and pod: writes [10]/min with a burst of [5], reads [120]/min. A script or a stuck screen repeating a call is the usual cause; raise `STAFF_WRITES_PER_MINUTE`, `STAFF_WRITE_BURST` or `STAFF_READS_PER_MINUTE` only after finding why |

## Release

Image `tripbuddy-points-dashboard` (target `dashboard`) with the app embedded; config only from env
(`BACKEND_URL`, `IDENTITY_URL`, `ENVIRONMENT`, `RUNBOOK_URL`, and optional `IDENTITY_INVITE_URL`:
identity's Founding Creator invite page, intent 0044, an absolute `http`/`https` URL; unset today,
so **Invite** shows disabled). Headers (CSP, HSTS, framing) and the identity forwarding are tested in
`internal/dashboard`; the end-to-end run (`web/e2e`) uses the compose stack in CI.
