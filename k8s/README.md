# k8s/ — tripbuddy-points-service on the group cluster

`k8s/uat` (namespace `tripbuddy-points-uat`) and `k8s/prod` (`tripbuddy-points-prod`), kustomize, same
layout as tripbuddy-backend (`kustomization.yaml`, `manifests.yaml`, `sealed-secrets.yaml`). Topology:
TechStack draft 13 §6 and §8.2.

| Object | What | Notes |
|---|---|---|
| `points-api` | Deployment, prod 2 / uat 1, `/api` | `points_app`, `DB_MAX_CONNS=4`, `CREATOR_LAUNCH_DAY=2026-12-17` (required; intent 0041 open question 4, a proposal pending the product owner); HS256 (`JWT_SECRET`) until app tokens move to EdDSA (T4) |
| `points-admin` | Deployment, 1, `/admin` | `points_admin`, `DB_MAX_CONNS=2`, `JWKS_URL` = backend in-cluster JWKS, `JWT_ISSUER`, `STAFF_REQUIRE_TOTP` (off until before 1a); creator payout (intent 0043): `CREATOR_LAUNCH_DAY` (same as `points-api`), `IDENTITY_URL` from `points-config`, `IDENTITY_SECRET` from `points-secrets` (required: seal it before the first deploy) |
| `points-dashboard` | Deployment, 1, `/dashboard` (image `tripbuddy-points-dashboard`) | no DB, no secret; `/config.json` from `points-config` (`BACKEND_URL` for the staff sign-in; optional `IDENTITY_INVITE_URL`, an absolute `http`/`https` URL to identity's Founding Creator invite page, unset today so **Invite** is disabled); forwards identity's four staff session paths (`/api/v1/auth/staff/…`, reached through the `points-staff` `/` rule) to `IDENTITY_URL` |
| `points-monitor` | Deployment, 1, `Recreate`, `/monitor` | Telegram + Telbiz secrets |
| `points-reconcile` | CronJob 03:00 Asia/Vientiane daily | `ops/reconcile.md`; also run after each deploy |
| `points-payables` | CronJob hourly at :15 (Asia/Vientiane) | `ops/vendor-payable.md`; posts vendor owed lines, idempotent |
| `points-retention` | CronJob 04:00 Asia/Vientiane daily | `points_app`; nulls inbound payloads older than `INBOUND_PAYLOAD_RETENTION` (2160h), deletes expired request nonces; `ops/retention.md` |
| `points-expire` | CronJob 04:30 Asia/Vientiane daily, **UAT only** | `points_app`; dry run (`EXPIRY_APPLY=false`) until intent 0035 is accepted; `EXPIRY_INACTIVE_MONTHS` 12, `EXPIRY_MAX_USERS` 5000; `ops/expiry.md` |
| `points-expire-vouchers` | CronJob hourly at :15 Asia/Vientiane (uat and prod) | `points_app`; closes expired vouchers and refunds them locked 24 h (`VOUCHER_EXPIRY_MAX` 5000); `ops/voucher-expiry.md` |
| `points-deletion` | CronJob 04:45 Asia/Vientiane daily, **UAT only** | `points_app`; dry run (`DELETION_APPLY=false`) until intent 0053 is accepted; `DELETION_GRACE_DAYS` 30, `DELETION_MAX_USERS` 5000; `ops/deletion.md` |
| `points-report` | CronJob 02:00 Asia/Vientiane on the 1st | `points_report`; `ops/report.md` |
| `points-close` | CronJob 02:30 Asia/Vientiane on the 1st, **uat only** until the lead adds it to prod after UAT runs a close | `points_report`; `ops/close.md` |
| `points-creator-close` | CronJob 02:00 Asia/Vientiane on the 15th, **UAT only, `suspend: true`** until Finance sets budget X | `points_app`; needs `CREATOR_MONTHLY_BUDGET_LAK` in `points-secrets` (required, no default); closes the previous Lao month of creator cash; `ops/creator-close.md` |
| `points-guarantee` | CronJob hourly 03:00-06:00 Asia/Vientiane on the 15th, **UAT only, `suspend: true`** with `points-creator-close` | `points_app`; `CREATOR_LAUNCH_DAY` (same as `points-api`); writes the previous Lao month's Founding Creator guarantee lines; exit 1 until the creator cash close has run; `ops/guarantee.md` |
| `points-migrate` | Job per release: `/migrate up` (init) then `/migrate roles` | `points_owner`; removed 10 min after it finishes |
| `points-public` | Ingress `points[-uat].tripbuddy.co`, only `/api/v1/buddy-points`, 20 rps/IP | cert-manager `letsencrypt-tripbuddy` |
| `points-staff` | Ingress `points-admin[-uat].tripbuddy.co`: `/api/v1/admin` → admin, `/` → dashboard, 5 rps | **allow-list fails closed (`127.0.0.1/32`) until D2** sets office/VPN ranges or a zero-trust proxy; behind it `cmd/admin` limits each staff user per pod (`STAFF_*`, README) |
| NetworkPolicies | default deny; api from ingress-nginx and backend/worker pods; admin and dashboard from ingress-nginx | the backend's namespace is `tripbuddy-prod` / `tripbuddy-uat` |

Every pod: non-root, read-only root filesystem, no capabilities, `RuntimeDefault` seccomp, no service
account token (checked: the dashboard, `/report` and `/reconcile` run with `--read-only --cap-drop ALL`).

## Before the first deploy (owner: CTO; repo and cluster settings are the CTO's)

1. Decisions: **T3** (deploy path), **T13** (points Postgres: managed or in-cluster, PITR), **T14**
   (registry: these files use DOCR `registry.digitalocean.com/paperplane/…` like the backend), **D2**
   (staff network), **T4** (identity JWKS for `JWKS_URL`), **ID26** (staff sign in at `BACKEND_URL`, then open identity's staff session through `IDENTITY_URL`, intent 0040).
2. Create the namespaces, the `docr-pull` secret in each, the database and its four roles.
3. Seal `points-secrets` (keys listed in `sealed-secrets.yaml`) with `kubeseal --controller-namespace
   kube-system --namespace <ns>`; values from the points 1Password item. Shared values
   (`EVENTS_SECRET`, `ADMIN_SECRET`, `JWT_SECRET`) are sealed in the backend namespace too.
4. Add `.github/workflows/deploy.yml` calling `paperplane-engineering/unit-deploy.yml` with both image
   targets (`docker build .` → `tripbuddy-points-service`, `docker build --target dashboard .` →
   `tripbuddy-points-dashboard`), rollout `points-api points-admin points-dashboard points-monitor`,
   and the migrate Job before the rollout. Not added yet: the reusable workflow builds one image.

## Check locally

```bash
kubectl kustomize k8s/prod > /tmp/points-prod.yaml
nix run nixpkgs#kubeconform -- -strict -summary -ignore-missing-schemas /tmp/points-prod.yaml
kustomize build k8s/prod | kubectl diff -f -   # once the namespace exists (read-only)
```
