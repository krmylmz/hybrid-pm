VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS := -X main.version=$(VERSION) -X main.commit=$(COMMIT)
DATABASE_URL ?= postgres://hybrid_pm:hybrid_pm_dev@localhost:5432/hybrid_pm?sslmode=disable

.PHONY: help web build run demo test test-go test-web test-sql fmt lint db-up db-down docker

help: ## Show targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

web: ## Build the web app into web/dist
	cd web && npm ci && npm run build

build: web ## Build the server binary (with the web app embedded) to bin/
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/hybrid-pm ./cmd/server

run: ## Run the server (expects `make web` once, and the db for later features)
	go run -ldflags "$(LDFLAGS)" ./cmd/server

demo: ## Fill an EMPTY database (DATABASE_URL) with the demo organization (docs/demo-data.md)
	DATABASE_URL="$(DATABASE_URL)" go run ./cmd/demoseed

test: test-go test-web ## Run Go and web checks

test-go: ## Go vet + tests
	go vet ./...
	go test -race ./...

test-web: ## Web lint + typecheck
	cd web && npm run lint && npm run typecheck && npm run i18n

test-sql: ## Apply migrations to an EMPTY database and run SQL assertions (needs psql)
	@for f in migrations/*.sql; do psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -q -1 -f $$f || exit 1; done
	@for f in test/sql/*.sql; do psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -q -f $$f || exit 1; done

fmt: ## Format Go code
	gofmt -w .

db-up: ## Start Postgres in Docker
	docker compose up -d db

db-down: ## Stop Postgres
	docker compose down

docker: ## Build the production image
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) -t hybrid-pm:$(VERSION) .
