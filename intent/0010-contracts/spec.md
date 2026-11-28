# Spec: Contracts (from intent.md 2026-11-24)
Status: accepted. Skills applied: none.

## Requirements
1. Every route of `cmd/api` and `cmd/admin` (method + path) is in its OpenAPI file and the other way round.
2. Every pinned `post.created` vector is accepted or refused (with its code) by the real validation.
3. The feed item JSON has exactly the fields of its schema.
4. `docs/openapi.json` is generated from the two files; CI fails when it is stale.

## Design
`contracts/{README.md,http/*.openapi.json,events/*,upstream/core/*}`; `internal/platform/contract.Diff`
(chi.Walk vs OpenAPI paths; used by tests); `scripts/openapi.sh` (jq merge, `$ref` rebased, staff
security per operation); `make openapi`, `make openapi-diff` (in `make check` and CI).

## Money and security check
No runtime change.

## Areas of concern
OpenAPI files are hand-written; only paths and methods are tested, not schemas of every response.

## Open questions carried from intent.md
None.
