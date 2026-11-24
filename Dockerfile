# syntax=docker/dockerfile:1
FROM golang:1.27-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags='-s -w' -o /out/api ./cmd/api \
 && go build -trimpath -ldflags='-s -w' -o /out/admin ./cmd/admin \
 && go build -trimpath -ldflags='-s -w' -o /out/migrate ./cmd/migrate \
 && go build -trimpath -ldflags='-s -w' -o /out/monitor ./cmd/monitor \
 && go build -trimpath -ldflags='-s -w' -o /out/reconcile ./cmd/reconcile \
 && go build -trimpath -ldflags='-s -w' -o /out/report ./cmd/report

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/api /api
COPY --from=build /out/migrate /migrate
COPY --from=build /out/admin /admin
COPY --from=build /out/monitor /monitor
COPY --from=build /out/reconcile /reconcile
COPY --from=build /out/report /report
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/api"]
