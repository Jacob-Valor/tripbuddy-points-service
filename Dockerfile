# syntax=docker/dockerfile:1
# Targets: `dashboard` (points dashboard static server) and `api` (default, last): api, admin,
# migrate, monitor, reconcile, retention and report binaries. Money binaries never carry the front end.
FROM golang:1.27-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS go-base
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download

FROM go-base AS build-core
COPY . .
RUN go build -trimpath -ldflags='-s -w' -o /out/api ./cmd/api \
 && go build -trimpath -ldflags='-s -w' -o /out/admin ./cmd/admin \
 && go build -trimpath -ldflags='-s -w' -o /out/migrate ./cmd/migrate \
 && go build -trimpath -ldflags='-s -w' -o /out/monitor ./cmd/monitor \
 && go build -trimpath -ldflags='-s -w' -o /out/reconcile ./cmd/reconcile \
 && go build -trimpath -ldflags='-s -w' -o /out/retention ./cmd/retention \
 && go build -trimpath -ldflags='-s -w' -o /out/report ./cmd/report

# The dashboard app: bun installs from the lockfile and runs the scripts; Node runs Vite.
FROM oven/bun:1.4.5-alpine@sha256:da816670775f4c2b4e990b6b1847cf5540dcdc721a42033dd331ce7a88ba6a3b AS bun
FROM node:26.13.1-alpine3.24@sha256:6bd9ab43c0ec0190ca7b2d193906cb8b7edf6e7f4afa43ddeccd6452710bffb5 AS web
COPY --from=bun /usr/local/bin/bun /usr/local/bin/bun
WORKDIR /src/web
COPY web/package.json web/bun.lock web/bunfig.toml ./
RUN bun install --frozen-lockfile
COPY contracts /src/contracts
COPY web/ ./
RUN bun run build

# web/dist is embedded at compile time (web/embed.go).
FROM go-base AS build-dashboard
COPY . .
COPY --from=web /src/web/dist web/dist
RUN go build -trimpath -ldflags='-s -w' -o /out/dashboard ./cmd/dashboard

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
COPY --from=build-core /out/report /report
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/api"]
