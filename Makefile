# Servera development tasks. Run `make help` for a list.
SHELL := /bin/bash
COMPOSE := docker compose -f deploy/dev/compose.yaml --env-file deploy/dev/.env

.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

deploy/dev/.env:
	@echo "Generating deploy/dev/.env with fresh secrets"
	@scripts/dev-env.sh > $@
	@chmod 600 $@

.PHONY: dev
dev: deploy/dev/.env ## Build and start the local stack (images build the dashboard)
	$(COMPOSE) up -d --build
	@echo "Dashboard: http://servera.localhost  (direct: http://localhost:8080)"

.PHONY: dev-down
dev-down: ## Stop the local stack (keeps data)
	$(COMPOSE) down

.PHONY: dev-logs
dev-logs: ## Follow logs of the local stack
	$(COMPOSE) logs -f --tail=100

.PHONY: web
web: ## Build the dashboard into web/dist
	@if [ -f web/package.json ]; then cd web && npm ci --no-audit --no-fund && npm run build; fi

.PHONY: test
test: ## Run unit tests
	go test ./...

.PHONY: lint
lint: ## Run go vet
	go vet ./...

.PHONY: build
build: web ## Build binaries into bin/ (dashboard included)
	CGO_ENABLED=0 go build -o bin/ ./cmd/...
