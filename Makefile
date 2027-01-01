DC := PULLABEL_UID=$(shell id -u) PULLABEL_GID=$(shell id -g) docker compose -f dev/compose.yml
RUN_GO := $(DC) run --rm go
RUN_NODE := $(DC) run --rm node
IMAGE ?= pullabel-annotate:dev

.PHONY: help go-test web-install web-lint web-format web-test web-build build image dev dev-db smoke down shell-go shell-node

help: ## List targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

# Pinned, so a new staticcheck release can't fail CI without a change here.
STATICCHECK := honnef.co/go/tools/cmd/staticcheck@v0.8.2

go-test: ## gofmt check, go vet, staticcheck, go test -race (SQLite and Postgres), as CI runs them
	$(RUN_GO) sh -c 'test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; echo "run: gofmt -w cmd internal"; exit 1; }; go vet ./... && go run $(STATICCHECK) ./... && go test -race ./...'

web-install: ## Install web dependencies
	$(RUN_NODE) npm ci

web-lint: ## Lint (oxlint) and check formatting (Prettier) of the web app, as CI does
	$(RUN_NODE) sh -c '[ -x node_modules/.bin/oxlint ] || npm ci; npm run lint'

web-format: ## Format the web app with Prettier
	$(RUN_NODE) sh -c '[ -x node_modules/.bin/prettier ] || npm ci; npm run format'

web-test: ## Run web unit tests
	$(RUN_NODE) sh -c '[ -x node_modules/.bin/vitest ] || npm ci; npx vitest run'

web-build: ## Build the web app into web/dist
	$(RUN_NODE) sh -c '[ -x node_modules/.bin/vite ] || npm ci; npm run build'

build: web-build ## Build web app and Go binary (./pullabel-annotate, linux)
	$(RUN_GO) go build -o pullabel-annotate ./cmd/pullabel-annotate

image: ## Build the production image
	docker build -t $(IMAGE) .

dev: web-build dev-db ## Run the app on :8080 against dev Postgres (reads dev/.env, if there is one)
	$(DC) up app

dev-db: ## Create the dev database and its role if missing
	$(DC) up -d --wait postgres
	$(DC) exec -T postgres psql -q -U pullabel -d pullabel -f /docker-entrypoint-initdb.d/02-dev.sql

smoke: web-build dev-db ## Start the app, add a forge, check endpoints and graceful shutdown
	dev/smoke.sh

down: ## Stop dev containers
	$(DC) down

shell-go: ## Shell in the Go container
	$(RUN_GO) bash

shell-node: ## Shell in the Node container
	$(RUN_NODE) bash
