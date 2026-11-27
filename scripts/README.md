# scripts/

Helpers for people and CI. Each script prints its usage when run without arguments; all need
`bash`, `python3`, `openssl`, `curl` (and `jq` for `smoke.sh`).

| Script | Use |
|---|---|
| `mint-jwt.sh <user_id> [ttl]` | Dev access token (`sub`, `type=access`): HS256 with `JWT_SECRET`, or EdDSA with `JWT_KEY=<pem>` (+ `AUD`, `BP` comma lists for staff tokens) |
| `test-keys.sh [kid]` | Throwaway Ed25519 key in `docker/.test-keys/` (git-ignored) and its `jwks.json` |
| `seed-creator-points.sh [user_id]` | Dev only (database name must contain `dev`): a verified payout account and 30 days of creator points for one user; prints the user id and a dev JWT (`JWT_SECRET`). Needs the schema owner: `MIGRATE_DATABASE_URL` |
| `feed.sh [after] [limit]` | One page of the pull feed, signed with `EVENTS_SECRET` |
| `sign.sh <METHOD> <path?query> [body] [curl args]` | One signed internal call with `SIGN_SECRET` (X-Timestamp, X-Nonce, X-Signature; `docs/events.md` §3); `feed.sh`, `send-event.sh` and `kill-switch.sh` use it |
| `send-event.sh <post_id> <user_id> [event_id]` | Sign and send one `post.created` to `API_URL` with `EVENTS_SECRET` |
| `kill-switch.sh` | Read or flip kill switches through the admin API, signed with `ADMIN_SECRET` (run without arguments for usage) |
| `smoke.sh` | `make smoke`: end-to-end check against the compose stack (`make up`): event, wallet, kill switch off → `paused` / on → `awarded`, monitor running, `/reconcile` exit 0; CI runs it too |
| `cover-check.sh` | `make cover-check`: coverage floors for `internal/earn` and `internal/ledger` |

```bash
set -a; . docker/.env; set +a                       # secrets for the local stack
scripts/kill-switch.sh set earn.rule.post off "reason" me   # pause post earning
scripts/send-event.sh post-1 user-1                 # → {"success":true,"data":{"outcome":"awarded","amount":10,...}}
curl -s localhost:8080/api/v1/buddy-points/wallet \
  -H "Authorization: Bearer $(scripts/mint-jwt.sh user-1)"
```

Never use these with production secrets: tokens and signatures they make are real.
