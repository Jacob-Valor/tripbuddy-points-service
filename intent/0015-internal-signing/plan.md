# Plan: Internal-call signing like payments and identity, behind one router guard (from spec.md 2026-11-26)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `db/migrations/00012_request_nonces.sql` (new), `db/queries/nonces.sql` (new), `sqlc.yaml`,
  `internal/platform/authn/pgnonces/` (adapter + `noncedb`, new), `db/roles.sql`; `make sqlc` also
  adds the `RequestNonce` model to every other sqlc package (one schema).
- `internal/platform/authn/authn.go` (`Verifier`, `Nonces`, `Signed`; `VerifyRequest` removed),
  `authntest/authntest.go` (`Sign`, `SignRequest`).
- `internal/api/signed.go` (`requireSigned`, `signedBody`), `router.go` (one signed route table in a
  group), `events.go`, `feed.go`, `admin_switches.go` (no `readSigned`).
- `cmd/api/main.go` (wires `pgnonces`), `cmd/retention/main.go` (nonce cleanup),
  `internal/config/migrate.go` (comment), `internal/arch_test.go` (adapter list).
- Tests: `internal/platform/authn/authn_test.go`, `pgnonces/pgnonces_test.go`, `internal/api/*_test.go`,
  `internal/ledger/pgrepo/e2e*_test.go`, `cmd/api/main_test.go`, `cmd/retention/main_test.go`.
- Scripts: `scripts/sign.sh` (new), `send-event.sh`, `kill-switch.sh`, `feed.sh`, `scripts/README.md`.
- Docs: `docs/events.md`, `contracts/http/api.openapi.json`, `docs/openapi.json` (`make openapi`),
  `README.md`, `AGENTS.md`, `REVIEW.md`, `.github/workflows/security-scan.yml` (review prompt),
  `ops/kill-switches.md`, `ops/retention.md`, `k8s/README.md`, `docs/must-test.md`.

## Order of work
1. Read the payments recipe (`hmac.go`, `auth.go`, `00007`, `idempotency.sql`): headers, canonical
   string, verify-then-record order, nonce TTL = 2 × window.
2. Migration, queries, `make sqlc`, adapter, grants.
3. `authn.Verifier` and its tests; vectors computed with openssl first, then pinned.
4. `requireSigned` group and route table; handlers read `signedBody`; router walk test.
5. Wire `cmd/api` and `cmd/retention`; update every test caller.
6. Scripts on `sign.sh`; docs, contract, `make openapi`.

## Risks
- The guard picks the secret by the matched route (`chi.RouteContext` method + pattern), filled from
  the same table that registers the routes, so a route cannot be added without a secret; one added
  outside the group fails `TestInternalRoutesRequireSignature` (checked by adding a probe route and
  watching the test fail, then removing it).
- The nonce insert is one more write per internal call (one primary-key insert).
- Not taken: two keys per caller for rotation (payments has it; out of scope here); a caller CHECK on
  `request_nonces.caller` (it would need a Go/SQL vocabulary test for two internal constants).
- `DELETE … WHERE expires_at` needs SELECT, so `points_app` has SELECT, INSERT, DELETE (the ticket
  said insert and delete).
- Departed from the spec: none.

## Proof
- `internal/platform/authn`: `TestSignatureVectors` (vectors also computed by hand with
  `openssl dgst -sha256 -hmac`), `TestSignatureBindsRequest`, `TestSignatureRejects`,
  `TestNonceSingleUsePerCaller`.
- `internal/platform/authn/pgnonces`: `TestNoncesAsRuntimeRole` (Postgres, as `points_app`).
- `internal/api`: `TestInternalRoutesRequireSignature`, `TestSignedCallReplayRefused`,
  `TestNonceStoreBusyIs503`, `TestPostEventRejects`, `TestFeedRejects`, `TestKillSwitchRejects`.
- `cmd/retention`: `TestRetention`; `internal/ledger/pgrepo`: e2e through the real nonce store,
  `TestEveryTableHasRuntimeGrants`, `TestRuntimeRoleCannotRewriteLedger`; `cmd/api`.
- Scripts run against a local API on Postgres: event, kill switch list/set, feed, wrong secret → 401,
  same nonce twice → 200 then 401.
- `go build ./...`, `go vet ./...`, `make sqlc-diff`, `make lint`, `make openapi-diff`, `make check`.
