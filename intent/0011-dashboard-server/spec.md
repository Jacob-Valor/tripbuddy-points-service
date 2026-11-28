# Spec: Dashboard server (from intent.md 2026-11-24)
Status: accepted. Skills applied: none.

## Requirements
1. Client routes (no extension) get `index.html`; missing files with an extension are 404.
2. `/assets/*`: `Cache-Control: public, max-age=31536000, immutable`; `index.html`: `no-cache`.
3. `.br` / `.gz` siblings served when accepted (q=0 respected), `Vary: Accept-Encoding`.
4. Enforced CSP (`connect-src 'self' <backend origin>`, `frame-ancestors 'none'`, …), HSTS, nosniff,
   DENY framing, no-referrer, COOP/CORP, Permissions-Policy, on every response.
5. `/config.json` from env (`BACKEND_URL`, `ADMIN_API_BASE`, `ENVIRONMENT`), `no-store`; `/healthz`
   is 503 when the image has no `index.html`. GET/HEAD only.

## Design
`internal/dashboard.NewHandler(fs.FS, RuntimeConfig)`, `internal/config/dashboard.go`, `cmd/dashboard`,
`web/embed.go` (`//go:embed all:dist`, `dist/.gitkeep`), `go.mod` `ignore ./web/node_modules`,
Dockerfile targets `dashboard` and `api` (default). Arch: only `cmd/dashboard` reaches `web`; the
dashboard packages reach no domain or database.

## Money and security check
No money, no database, no secrets. `ADMIN_API_BASE` must be a same-origin path (no CORS).

## Areas of concern
`style-src 'unsafe-inline'` (Radix sets inline styles); scripts stay `'self'` only.

## Open questions carried from intent.md
D2.
