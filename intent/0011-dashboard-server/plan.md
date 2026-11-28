# Plan: Dashboard server (from spec.md 2026-11-24)
Status: done. Accepted by: zhang, 2026-11-24.

## Files that change
`internal/dashboard/{handler.go,handler_test.go}`, `internal/config/{dashboard.go,dashboard_test.go}`,
`cmd/dashboard/{main.go,main_test.go}`, `web/{embed.go,dist/.gitkeep}`, `go.mod`, `.gitignore`,
`.dockerignore`, `Dockerfile`, `internal/arch_test.go`, `AGENTS.md`.

## Order of work
1. Handler tests, handler. 2. Config, command. 3. Embed, go.mod ignore (checked: a broken .go file in
web/node_modules does not break `go build ./...`). 4. Dockerfile targets (both built; dashboard image
3.7 MB, `/healthz` 503 until the app is built in). 5. Arch rules.

## Risks
Departed from the plan: handler in `internal/dashboard` (testable), not inline in `cmd/dashboard`.

## Proof
`go test ./internal/dashboard/ ./cmd/dashboard/ ./internal/`, `docker build --target dashboard .`, `docker build .`, `make check`.
