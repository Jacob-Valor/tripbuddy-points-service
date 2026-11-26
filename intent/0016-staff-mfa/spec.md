# Spec: Identity token checks, stale-if-error keys and staff MFA in the staff API (from intent.md 2026-11-26)
Status: draft. Skills applied: none.

## Requirements
Sources: TechStack draft 16 §5.1 ("Issuer and clock", "Key cache when identity is down",
"Verifier hardening"), §5.4b; identity draft 3 §6.2 ("Token contract", "Staff MFA rule",
"Verifier hardening"), §6.4, §11 (ID6, ID7, ID13, ID15, ID18); Decisions T36, ID6, ID7, ID13.

Token checks (ID7; every EdDSA verifier, `cmd/api` with `JWKS_URL` and `cmd/admin`):
1. `iss` must equal `JWT_ISSUER` (identity's `https://identity.<domain>`); missing or other → 401.
   `JWT_ISSUER` is required whenever `JWKS_URL` is set (config refuses to start otherwise).
2. Clock leeway [30 s] on `exp`, `nbf` and `iat` (a token 20 s expired passes, 40 s fails; `iat`
   more than 30 s in the future fails).
3. `kid` must match `^\d{4}-\d{2}-\d+$` (`YYYY-MM-<n>`, identity's `signing_keys` CHECK); any other
   is refused before the key cache, so it never triggers a fetch.
4. `sid`, `amr` (string array) and `auth_time` are read into `Claims`; any other claim is ignored.
5. Staff tokens (`cmd/admin`) must carry `sid`; without it → 401 `AUTHENTICATION_ERROR`.
6. The HS256 fallback (`cmd/api`, `JWKS_URL` empty) is unchanged: no `iss`, leeway or `kid` rule.

JWKS stale-if-error (ID6, decided):
7. Keys are refreshed after `KeySetMaxAge` (10 min) as today; an unknown `kid` still triggers a
   refetch at most once per `KeySetMinRefetch` (60 s).
8. When a refresh fails, the last good key set stays trusted until `JWKS_STALE_IF_ERROR` [24 h]
   after it was fetched; then every token is refused until a fetch succeeds. Setting ≥ 10 min.
9. A successful fetch replaces the whole set, so a key identity removed is dropped at once.

Staff MFA and step-up (T36, ID13; `cmd/admin`):
10. `STAFF_REQUIRE_TOTP` (bool, default false; off through 0a, on before 1a): when true, every staff
    API call whose token's `amr` lacks `totp` → 403 `MFA_REQUIRED`.
11. `STEP_UP_MAX_AGE` [5 min]: approve and reject an adjustment, and `PUT /api/v1/admin/kill-switches/{key}`
    with `off: false`, answer 403 `STEP_UP_REQUIRED` when `auth_time` is missing or older; the
    service is not called. `off: true` never needs step-up.
12. The internal kill-switch route is HMAC-signed with `ADMIN_SECRET` and carries no user token, so
    step-up does not apply there (documented in `ops/kill-switches.md`).
13. The dashboard shows `MFA_REQUIRED` and `STEP_UP_REQUIRED` as its own text, English and Lao
    ("Confirm with your authenticator code and try again"), wherever a server error is shown.

## Design
- `internal/platform/authn/jwks.go`: `NewKeySet(url, issuer, staleIfError, log)`; `Verify` adds
  `jwt.WithIssuer`, `jwt.WithIssuedAt`, `jwt.WithLeeway(Leeway)`; `key` checks `kidFormat` first and
  trusts the set while `now - fetchedAt < staleIfError` (the 10-min age only triggers the refresh).
  `Claims` gains `SessionID`, `AMR`, `AuthTime`, `HasAMR`. The refresh-failure log adds `keys_age`.
- `internal/config`: shared `JWKS{Issuer JWT_ISSUER, StaleIfError JWKS_STALE_IF_ERROR=24h}` with one
  `check` used by `Load` (only when `JWKS_URL` is set) and `LoadAdmin`; `Admin` gains
  `STAFF_REQUIRE_TOTP` (false) and `STEP_UP_MAX_AGE` (5m, > 0).
- `internal/adminapi`: `Deps.Staff StaffAuth{RequireTOTP, StepUpMaxAge}` and `Deps.Now`;
  `requireStaff` refuses no `sid` (401) and, with the flag, no `totp` (403 `MFA_REQUIRED`);
  `freshAuth` is the one step-up rule, used by the `stepUp` middleware (approve, reject) and by
  `putKillSwitch` when `off` is false (the body decides, so it cannot be a route middleware).
- Errors: `apperr.Forbidden` codes `MFA_REQUIRED`, `STEP_UP_REQUIRED` through `httpx.Fail`; listed in
  `contracts/http/admin.openapi.json` 403 descriptions (codes are strings in descriptions there).
- `web/`: `errorText(e, t)` maps both codes to `auth.mfaRequired` / `auth.stepUpRequired`
  (`en.json`, `lo.json`); every caller (`ReasonDialog`, `DecisionButtons`, `NewAdjustmentDialog`,
  `ReportTable`, `QueryState` via `describeQueryError`) passes `t`.
- Dev and deploy: `scripts/test-keys.sh` default kid `2026-11-1`; `mint-jwt.sh` EdDSA tokens carry
  `iss`, `sid`, `amr`, `auth_time`, `iat`; compose `JWT_ISSUER=https://identity.tripbuddy.test`;
  k8s `points-admin` gets `JWT_ISSUER` and `STAFF_REQUIRE_TOTP: "false"`.
- No table, migration, query or role changes.

## Money and security check
No ledger write path changes; approve and reject still go through `adjust` with the second-person
rule. Step-up only adds refusals before the service is called, and never on stopping a feature, so
the kill switch stays the fastest brake. Accepted cost of ID6: a key identity removes after a leak
stays trusted by a points pod that cannot reach identity, for up to 24 h. Refusals are logged by
`httpx.Fail` with the request id; tokens are never logged.

## Areas of concern
- Internal kill-switch route has no user token (requirement 12). Owner: CTO + backend lead.
- UAT/prod issuer values (`https://identity-uat.tripbuddy.co`, `https://identity.tripbuddy.co`)
  follow the ingress host pattern; identity must confirm them before stage 1. Owner: tech lead.
- Until the backend step-up endpoint and the dashboard code field exist, "confirm" means signing in
  again; a token renewal keeps the old `auth_time` (ID15). Owner: backend lead.

## Open questions carried from intent.md
- Internal kill-switch step-up (above).
