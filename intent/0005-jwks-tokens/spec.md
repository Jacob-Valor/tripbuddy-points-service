# Spec: JWKS tokens (from intent.md 2026-11-24)
Status: accepted. Skills applied: none.

## Requirements
1. `JWKS_URL` set → only `alg=EdDSA` tokens with a known `kid`; HS256 refused.
2. `JWKS_URL` empty → HS256 with `JWT_SECRET` as today.
3. Unknown `kid` → at most one refetch per [60 s]; keys older than [10 min] are refreshed, and not
   trusted if the refresh fails.
4. Claims: `sub`, `type=access`, `exp` required; `aud` and `bp` (permissions) read for staff routes.

## Design
`authn.KeySet` (fetch, cache, verify), `authn.HS256`, `api.TokenVerifier` in `api.Deps.Tokens`,
`cmd/api.tokenVerifier`. Config `JWKS_URL` (absolute http(s)); `JWT_SECRET` required only without it.
Dev: `scripts/test-keys.sh`, `scripts/mint-jwt.sh` with `JWT_KEY`.

## Money and security check
No money path. Forged `kid` floods cannot make more than one fetch a minute. JWKS body capped at
64 KiB, 5 s timeout. A backend outage longer than 10 min makes tokens fail closed (401).

## Areas of concern
Fail-closed after 10 min of JWKS outage: owner backend lead (accepted: wallet reads only).

## Open questions carried from intent.md
T4 date.
