# Tools (go, golangci-lint, sqlc) come from PATH: `nix develop` or your own install.
.PHONY: build test test-short cover cover-check lint lint-ci vulncheck sqlc sqlc-diff vet tidy-check check migrate run run-admin run-monitor docker up down smoke eval-harness plan-sync hooks

build:
	go build -o bin/ ./cmd/...

test:
	go test -race -count=1 ./...

test-short:
	go test -race -count=1 -short ./...

# Coverage floors for the money rules (scripts/cover-check.sh). Ratchet up only.
EARN_COVER_MIN ?= 98
LEDGER_COVER_MIN ?= 95

cover:
	go test -count=1 -coverprofile=coverage.out ./... && go tool cover -func=coverage.out

# Fresh profile for the two packages (no Docker). CI reuses its full-run profile instead.
cover-check:
	EARN_COVER_MIN=$(EARN_COVER_MIN) LEDGER_COVER_MIN=$(LEDGER_COVER_MIN) scripts/cover-check.sh

lint:
	golangci-lint run

# Workflows, Dockerfile and shell scripts.
lint-ci: eval-harness
	actionlint
	hadolint Dockerfile
	shellcheck scripts/*.sh evals/*.sh evals/fixtures/*.sh .claude/hooks/*.sh .githooks/pre-push

# Stand-in agents check the eval runner itself (evals/harness_test.sh).
eval-harness:
	bash evals/harness_test.sh

# PR changes code without a plan? (scripts/plan-sync.sh; CI passes the PR body as PR_BODY.)
BASE ?= develop
plan-sync:
	scripts/plan-sync.sh $(BASE)

# Once per clone: git uses .githooks/ (pre-push refuses develop/uat/main and release tags).
hooks:
	git config core.hooksPath .githooks

# go run with a pinned version (same as CI), built by the repo's Go, so it always reads this Go version.
vulncheck:
	go run golang.org/x/vuln/cmd/govulncheck@v1.3.0 ./...

sqlc:
	sqlc generate

sqlc-diff:
	sqlc diff

vet:
	go vet ./...

tidy-check:
	go mod tidy -diff

check: vet lint sqlc-diff tidy-check test

migrate:
	go run ./cmd/migrate up

run:
	go run ./cmd/api

run-admin:
	go run ./cmd/admin

run-monitor:
	go run ./cmd/monitor

docker:
	docker build -t tripbuddy-points-service .

# Local stack (docker/compose.yaml); needs docker/.env (copy docker/.env.example).
COMPOSE = docker compose -f docker/compose.yaml

# `up` first makes the dev staff signing key and JWKS (scripts/test-keys.sh, docker/.test-keys/).
up:
	scripts/test-keys.sh >/dev/null
	$(COMPOSE) up -d --build

down:
	$(COMPOSE) down

smoke:
	scripts/smoke.sh
