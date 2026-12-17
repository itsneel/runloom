GO ?= go
DOCKER ?= docker
IMAGE ?= runloom-assistant:local
export GOWORK := off
# A standalone export already contains the prepared schema.
SCHEMA_DIR := $(if $(wildcard ../../common ../../Makefile),../../common/spec,internal/chat)
EMBED_SCHEMA := internal/chat/workflow.schema.json

.PHONY: build test run race vet docker-build sync-schema
build test run race vet: sync-schema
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

# Go embeds a regular file. Refresh it even when an older checkout has newer timestamps.
sync-schema:
	@set -eu; src="$(SCHEMA_DIR)/workflow.schema.json"; dst="$(EMBED_SCHEMA)"; \
	test -f "$$src" || { echo "Missing workflow schema: $$src" >&2; exit 1; }; \
	if [ ! -L "$$dst" ] && cmp -s "$$src" "$$dst"; then exit 0; fi; \
	tmp=$$(mktemp "$$dst.XXXXXX"); trap 'rm -f "$$tmp"' EXIT; \
	cp "$$src" "$$tmp"; mv -f "$$tmp" "$$dst"

docker-build:
	$(DOCKER) build --build-context workflow-schema=$(SCHEMA_DIR) --tag $(IMAGE) .
