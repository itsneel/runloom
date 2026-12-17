GO ?= go
DOCKER ?= docker
IMAGE ?= runloom-assistant:local
export GOWORK := off
.PHONY: build test run race vet docker-build prepare-contract
build test run race vet docker-build: prepare-contract

# A standalone source bundle already contains the prepared schema.
prepare-contract:
ifneq ($(wildcard ../../spec ../../scripts/assistant-contract.mjs),)
	$(MAKE) -C ../.. sync-assistant-contract
else
	@test -s internal/chat/workflow.schema.json || { echo "Run make sync-assistant-contract in a full checkout before copying server/assistant." >&2; exit 1; }
endif

build:
	$(GO) build -mod=vendor -o bin/runloom-assistant ./cmd/assistant
test:
	$(GO) test -mod=vendor ./...
run:
	$(GO) run -mod=vendor ./cmd/assistant
race:
	$(GO) test -mod=vendor -race ./...
vet:
	$(GO) vet -mod=vendor ./...
docker-build:
	$(DOCKER) build --tag $(IMAGE) .
