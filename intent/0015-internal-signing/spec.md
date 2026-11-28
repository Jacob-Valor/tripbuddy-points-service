# Spec: Internal-call signing like payments and identity, behind one router guard (from intent.md 2026-11-26)
Status: draft. Skills applied: none.

## Requirements
1. Every `/internal/*` call carries `X-Timestamp` (unix seconds), `X-Nonce` (1–[128] chars) and
   `X-Signature: sha256=<lowercase hex HMAC-SHA256(secret, canonical)>`, where canonical is
   `METHOD\nPATH?QUERY\nX-Timestamp\nX-Nonce\nhex(SHA256(raw body))`: method upper case, the request
   target exactly as sent. This is the payments recipe (`tripbuddy-payments-service`
   `internal/platform/authn/hmac.go`) and the identity plan.
2. The timestamp is within [300 s] of the service clock, either way.
3. A nonce is accepted once per caller. It is kept [600 s] (twice the window), so a replay is
   refused while its timestamp is valid. A refused request (bad signature, stale) records no nonce.
4. Secrets per route: `EVENTS_SECRET` (caller `events`) for `POST /internal/v1/events` and
   `GET /internal/v1/feed`; `ADMIN_SECRET` (caller `admin`) for both kill-switch routes.
5. Every `/internal/*` route sits in one chi group whose middleware verifies the signature, caps the
   body at [64 KiB], records the nonce and hands the verified body to the handler. No handler
   verifies on its own. A test walks the router and fails if any `/internal/` route answers an
   unsigned request with anything but 401 `INVALID_SIGNATURE`.
6. The old `"<ts>.<body>"` scheme is removed everywhere (code, tests, scripts, docs, contract).
7. `cmd/retention` deletes expired nonces after the payload prune.
8. A fixed test vector (secret, method, path, ts, nonce, body → hex), checked by hand with openssl.

## Design
- Migration `00012_request_nonces.sql`: `request_nonces (caller text, nonce text CHECK length
  1–128, expires_at timestamptz, PRIMARY KEY (caller, nonce))`, index `request_nonces_expires_idx
  (expires_at)` (identity plan 1 shape).
- `db/roles.sql`: `points_app` gets `SELECT, INSERT, DELETE` on `request_nonces` (DELETE … WHERE
  reads `expires_at`, so it needs SELECT); no UPDATE.
- Queries `db/queries/nonces.sql`: `UseNonce` (`INSERT … ON CONFLICT DO NOTHING`, 1 row = fresh),
  `DeleteExpiredNonces`; sqlc package `noncedb`.
- `internal/platform/authn`: `Verifier` (caller, secret, `Nonces` port, clock) with
  `Verify(ctx, Signed)`; errors `ErrBadSignature`, `ErrStaleTimestamp`, `ErrReplayed`; any other
  error is the store's. Adapter `internal/platform/authn/pgnonces` (`Use`, `DeleteExpired`).
- `internal/api/signed.go`: `requireSigned` picks the verifier by the matched `METHOD pattern`; a
  route with none is refused. Answers: 401 `INVALID_SIGNATURE` (bad, stale, replayed), 413
  `PAYLOAD_TOO_LARGE`, 503 `SERVICE_BUSY` / 500 when the nonce store fails. `router.go` registers
  the four routes from one table inside the group.
- `scripts/sign.sh` (new) signs any call; `send-event.sh`, `kill-switch.sh`, `feed.sh` use it.
- Docs: `docs/events.md` §3/§7/§8 (headers, canonical string, vector, bash and Python), contract
  `contracts/http/api.openapi.json` (security scheme, `X-Nonce`), `docs/openapi.json`, README,
  AGENTS, REVIEW, `ops/kill-switches.md`, `ops/retention.md`, `k8s/README.md`, `docs/must-test.md`.

## Money and security check
- Money rules are untouched: the ledger path runs after the guard exactly as before; a relay retry
  is re-signed with a new nonce and still deduped by `event_id`.
- Who can call: only holders of `EVENTS_SECRET` / `ADMIN_SECRET`; an events-signed call cannot reach
  a kill switch (wrong secret), and method, path and query are bound.
- The nonce is recorded only after the signature and window pass, so an attacker without the secret
  cannot fill the table. Nonces and refusals are not logged with secrets.

## Areas of concern
- The signed target is `r.RequestURI` as received. A proxy that rewrites the path or re-encodes the
  query would break signatures (same as payments). Caddy forwards the target unchanged today.
- Owner of the shared recipe: backend lead (one signer in tripbuddy-backend for points, payments
  and identity).

## Open questions carried from intent.md
None.
