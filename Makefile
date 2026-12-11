# Everything runs in Docker; only Docker with Compose is needed on the host.
COMPOSE ?= docker compose
DEV := $(COMPOSE) run --rm dev
NAME ?= Visitor
export NAME

.PHONY: test lint build server client godot godot-test shell clean

test: ## Run all tests with the race detector
	$(DEV) go test -race -count=1 ./...

lint: ## Run golangci-lint
	$(DEV) golangci-lint run

build: ## Write Linux binaries to bin/
	docker build --target bin --output bin .

server: ## Start the playtest server on 127.0.0.1:3000
	$(COMPOSE) up --build server

client: ## Start a playtest client: make client NAME=Driver
	$(COMPOSE) run --rm --build client -name "$$NAME"

godot: ## Export the Godot client to client/build/ and check that it starts
	docker build --target out --output client/build client

godot-test: ## Run the Godot client's tests headlessly
	docker build --target test client

shell: ## Open a shell in the dev container
	$(DEV) bash

clean: ## Stop containers and delete caches
	$(COMPOSE) down --volumes
