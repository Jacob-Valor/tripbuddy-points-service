# syntax=docker/dockerfile:1
# Targets: `dashboard` (points dashboard static server) and `api` (default, last): api, admin,
# migrate, monitor, reconcile, retention, report, close, expire, expire-vouchers, deletion, payables,
# creatorclose, guarantee, and the one-offs import-wallets (Spec B.0) and return-migrated-cash (intent 0046).
# Money binaries never carry the front end.
FROM golang:1.27.5-alpine@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS go-base
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download

# Only the Go sources: a change to docs, workflows or web/ keeps this stage cached. The go-build
# cache mount keeps compiled packages between builds (CI restores it with buildkit-cache-dance).
FROM go-base AS build-core
COPY cmd cmd
COPY internal internal
COPY db db
# One go build for every binary: shared packages compile once and the binaries link in parallel.
RUN --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags='-s -w' -o /out/ \
    ./cmd/api ./cmd/admin ./cmd/migrate ./cmd/monitor ./cmd/reconcile ./cmd/retention ./cmd/report ./cmd/close ./cmd/expire ./cmd/expire-vouchers ./cmd/deletion ./cmd/payables ./cmd/creatorclose ./cmd/guarantee ./cmd/import-wallets ./cmd/return-migrated-cash

# The dashboard app: bun installs from the lockfile and runs the scripts; Node runs Vite.
FROM oven/bun:1.4.5-alpine@sha256:da816670775f4c2b4e990b6b1847cf5540dcdc721a42033dd331ce7a88ba6a3b AS bun
FROM node:26.14.0-alpine3.24@sha256:0b8e30cad39525bc7475b098af04fae90f37a981945a51bc129288087ec9129f AS web
COPY --from=bun /usr/local/bin/bun /usr/local/bin/bun
WORKDIR /src/web
COPY web/package.json web/bun.lock web/bunfig.toml ./
RUN bun install --frozen-lockfile
COPY contracts /src/contracts
COPY web/ ./
RUN bun run build

# web/dist is embedded at compile time (web/embed.go).
FROM go-base AS build-dashboard
COPY cmd cmd
COPY internal internal
COPY web/embed.go web/embed.go
COPY --from=web /src/web/dist web/dist
RUN --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags='-s -w' -o /out/dashboard ./cmd/dashboard

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab AS dashboard
COPY --from=build-dashboard /out/dashboard /dashboard
USER nonroot:nonroot
EXPOSE 8082
ENTRYPOINT ["/dashboard"]

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab AS api
COPY --from=build-core /out/api /api
COPY --from=build-core /out/admin /admin
COPY --from=build-core /out/migrate /migrate
COPY --from=build-core /out/monitor /monitor
COPY --from=build-core /out/reconcile /reconcile
COPY --from=build-core /out/retention /retention
COPY --from=build-core /out/expire /expire
COPY --from=build-core /out/expire-vouchers /expire-vouchers
COPY --from=build-core /out/deletion /deletion
COPY --from=build-core /out/payables /payables
COPY --from=build-core /out/import-wallets /import-wallets
COPY --from=build-core /out/return-migrated-cash /return-migrated-cash
COPY --from=build-core /out/report /report
COPY --from=build-core /out/close /close
COPY --from=build-core /out/creatorclose /creatorclose
COPY --from=build-core /out/guarantee /guarantee
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/api"]
