# docker/

Local stack for the points service. The image itself is built from the root `Dockerfile`
(CI, hadolint and Dependabot expect it there).

| File | What |
|---|---|
| `compose.yaml` | Postgres → `migrate up` → `migrate roles` → `points_app` password → API on `:8080` + `monitor` (`MONITOR_SINK=log`: alerts only in `docker compose logs monitor`); one-shot `reconcile` (profile `tools`) |
| `.env.example` | Copy to `docker/.env` (git-ignored) and fill in |

End-to-end check: `scripts/smoke.sh` (`make smoke`), which CI also runs against this stack.
```bash
cp docker/.env.example docker/.env   # fill it: openssl rand -hex 32 for each secret
make up       # build image, start the stack (API: http://localhost:8080, Postgres: localhost:5434)
make smoke    # end-to-end check against the stack
make down     # stop; `docker compose -f docker/compose.yaml down -v` also deletes the data
```

The API connects as `points_app` (no ownership, append-only on the ledger); migrations and roles run
as `points_owner`. Postgres listens on 5434 by default so it doesn't clash with the
tripbuddy-backend dev database on 5433.

Other one-off commands: `docker compose -f docker/compose.yaml run --rm migrate status` (or `down`);
ledger reconcile as `points_app` (read-only, exit 1 on mismatch; profile `tools`, not started by `up`):
`docker compose -f docker/compose.yaml run --rm --no-deps reconcile`.
