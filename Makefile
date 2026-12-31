# Everything runs in Docker; only Docker with Compose is needed on the host.
COMPOSE ?= docker compose
DEV := $(COMPOSE) run --rm dev
NAME ?= Visitor
export NAME
# API keys for `make playtest`, from a git-ignored .env file (KEY=value lines).
-include .env
PLAYTEST_KEYS := ANTHROPIC_API_KEY GEMINI_API_KEY GROQ_API_KEY OPENROUTER_API_KEY CEREBRAS_API_KEY
export $(PLAYTEST_KEYS)
# The playtest run config, and extra flags such as ARGS="-groups 4 -budget 2".
RUN ?= playtest/runs/quick.textproto
ARGS ?=
# The world the server loads, as a path on the host.
WORLD ?= worlds/hotel
export WORLD_DIR := $(abspath $(WORLD))
export HOST_USER := $(shell id -u):$(shell id -g)

.PHONY: e2e-networks relay-test test lint proto build server editor editor-test check add-package playtest client godot godot-test shell clean

test: ## Run all tests with the race detector
	$(DEV) go test -race -count=1 ./...

lint: ## Run golangci-lint
	$(DEV) golangci-lint run

proto: ## Lint the protobuf schemas and regenerate their Go code
	$(DEV) sh -c 'buf lint && buf generate'

build: ## Write Linux binaries to bin/
	docker build --target bin --output bin .

server: ## Start the playtest server on 127.0.0.1:3000: make server WORLD=path/to/world
	$(COMPOSE) up --build server

editor: ## Edit a world in the browser at http://127.0.0.1:4000: make editor WORLD=path/to/world
	$(COMPOSE) run --rm --build --service-ports editor

editor-test: ## Type check, test and build the world editor's UI
	docker build --target editor-ui .

check: ## Check that a world loads: make check WORLD=path/to/world
	$(COMPOSE) run --rm --build -T server -world /world -check

add-package: ## Add a component package to a world and put its systems in the world's chains: make add-package WORLD=worlds/mine PACKAGE=path/to/package
	$(DEV) go run ./cmd/world add-package -world "$(WORLD)" "$(PACKAGE)"

playtest: ## Run LLM bots through a world: make playtest RUN=playtest/runs/quick.textproto ARGS="-groups 4"
	$(COMPOSE) run --rm -T $(addprefix -e ,$(PLAYTEST_KEYS)) dev go run ./tests/cmd/playtest -run "$(RUN)" $(ARGS)

client: ## Start a playtest client: make client NAME=Driver
	$(COMPOSE) run --rm --build client -name "$$NAME"

relay-test: ## Type check and test the relay (Cloudflare Worker) on the local Workers runtime
	docker build --target test relay

e2e-networks: ## Play one game between two real clients on networks that can reach only the relay (tests/networks)
	docker build --target bin --output bin .
	tests/networks/run.sh

godot: ## Export the Godot client to client/build/ and check that it starts
	docker build --target out --output client/build client

godot-test: ## Run the Godot client's tests headlessly
	docker build --target bin --output bin .
	docker build --build-context server=bin --build-context worlds=worlds --target test client

shell: ## Open a shell in the dev container
	$(DEV) bash

clean: ## Stop containers and delete caches
	$(COMPOSE) down --volumes
