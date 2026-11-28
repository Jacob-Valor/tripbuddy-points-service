# Spec: Staff API (from intent.md 2026-11-24)
Status: accepted. Skills applied: none.

## Requirements
1. Every `/api/v1/admin/*` route needs a Bearer EdDSA token (JWKS) with `aud` containing
   `points-dashboard`; otherwise 401 `AUTHENTICATION_ERROR`.
2. Per-route permission from the `bp` claim, otherwise 403 `FORBIDDEN`: reads `bp.read`, create
   `bp.adjust`, approve/reject `bp.approve`, kill switches `bp.kill_switch`.
3. Writes that carry a reason (create, reject, kill switch) need ≥ 5 characters: 422 `REASON_REQUIRED`.
4. The actor is the token's `sub`; bodies with unknown fields (e.g. an actor id) → 422.
5. Errors: `NOT_FOUND` 404, `SAME_APPROVER` 403, `ALREADY_DECIDED` 409, business 422, busy 503.

## Design
Routes: `GET /me`, `GET|POST /adjustments`, `GET /adjustments/{id}`, `POST /adjustments/{id}/approve`,
`POST /adjustments/{id}/reject`, `GET /kill-switches`, `PUT /kill-switches/{key}`,
`GET /wallets/{user_id}?before=` (balance + 50 entries, keyset), `GET /alerts`; `GET /healthz`.
Env: `ADMIN_DATABASE_URL` (points_admin), `JWKS_URL`, `ADJUST_APPROVAL_THRESHOLD` [1000], `PORT` [8081].
Dev: compose `admin` + `jwks` (serves `docker/.test-keys/jwks.json`).

## Money and security check
Money moves only through `adjust` → `ledger`. App user tokens (no aud) and payments staff tokens
(`aud=payments-admin`) are refused. Kill-switch changes land in `kill_switch_changes` with the
token's subject. No CORS: the dashboard reaches this API on the same origin (ingress path).

## Areas of concern
JWKS outage over 10 min → staff locked out (fail closed). Owner: points lead.

## Open questions carried from intent.md
Permission names.
