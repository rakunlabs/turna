PROJECT  := turna
VERSION := $(or $(IMAGE_TAG),$(shell git describe --tags --first-parent --match "v*" 2> /dev/null || echo v0.0.0))

.DEFAULT_GOAL := help

.PHONY: run
run: export LOG_LEVEL ?= debug
run: export CONFIG_FILE ?= testdata/config/hello.yml
run: ## Run the application; CONFIG_FILE to specify a config file
	go run cmd/$(PROJECT)/main.go

# go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o $(PROJECT) cmd/$(PROJECT)/main.go
.PHONY: build
build: ## Build the binary
	GOOS=linux GOARCH=amd64 goreleaser build --snapshot --clean --single-target

.PHONY: build-container
build-container: build ## Build the container image with test tag
	mkdir -p dist/docker/linux/amd64
	cp dist/turna_linux_amd64_v1/$(PROJECT) dist/docker/linux/amd64/
	docker build --platform=linux/amd64 -t $(PROJECT):test -f ci/alpine.Dockerfile dist/docker

.PHONY: docs
docs: ## Run documentation dev server
	pnpm --dir _documents docs:dev

.PHONY: docs-build
docs-build: ## Build documentation site
	pnpm --dir _documents docs:build

.PHONY: docs-preview
docs-preview: ## Preview built documentation site
	pnpm --dir _documents docs:preview

.PHONY: lint
lint: ## Run linter
	GOPATH="$(shell dirname $(PWD))" golangci-lint run

.PHONY: lint-act
lint-act: ## Run linter in act
	act -W .github/workflows/test.yml -j sonarcloud

.PHONY: vault
vault: ## Run vault server
	docker run --rm -it -p 8200:8200 --name vault vault:latest

.PHONY: consul
consul: ## Run consul server
	docker run --rm -it -p 8500:8500 --name consul consul:1.15.4

.PHONY: keycloak
keycloak: export KEYCLOAK_PORT ?= 8080
keycloak: ## Run keycloak server
	docker run --rm -it -p $(KEYCLOAK_PORT):8080 -e KEYCLOAK_ADMIN=admin -e KEYCLOAK_ADMIN_PASSWORD=admin quay.io/keycloak/keycloak:23.0.4 start-dev
# docker run --rm -it -p $(KEYCLOAK_PORT):8080 -e KEYCLOAK_USER=admin -e KEYCLOAK_PASSWORD=admin quay.io/keycloak/keycloak:11.0.3

.PHONY: whoami
whoami: ## Run whoami server
	go run ./cmd/turna whoami --address :9090

.PHONY: dragonfly
dragonfly: ## Run dragonfly server
	docker run --rm -it -p 6379:6379 --ulimit memlock=-1 docker.dragonflydb.io/dragonflydb/dragonfly

.PHONY: postgres
postgres: ## Run postgres server
	docker run --rm -it -p 5432:5432 -e POSTGRES_HOST_AUTH_METHOD=trust postgres:15

.PHONY: test
test: ## Run unit tests
	@go test  -timeout 30s -race -cover ./...

.PHONY: coverage
coverage: ## Run unit tests with coverage
	@go test -v -race -cover -coverpkg=./... -coverprofile=coverage.out -covermode=atomic ./...
	@go tool cover -func=coverage.out

.PHONY: html
html: ## Show html coverage result
	@go tool cover -html=./coverage.out

.PHONY: html-gen
html-gen: ## Export html coverage result
	@go tool cover -html=./coverage.out -o ./coverage.html

.PHONY: html-wsl
html-wsl: html-gen ## Open html coverage result in wsl
	@explorer.exe `wslpath -w ./coverage.html` || true

.PHONY: help
help: ## Display this help screen
	@grep -h -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-30s\033[0m %s\n", $$1, $$2}'
