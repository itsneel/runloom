GO ?= go
DOCKER ?= docker
IMAGE ?= runloom-assistant:local
export GOWORK := off
.PHONY: build test run race vet docker-build prepare-contract
test run race vet docker-build lint-changes lint-report: prepare-contract

# A standalone source bundle already contains the prepared schema.
prepare-contract:
ifneq ($(wildcard ../../spec ../../scripts/assistant-contract.mjs),)
	$(MAKE) -C ../.. sync-assistant-contract
else
	@test -s internal/chat/workflow.schema.json || { echo "Run make sync-assistant-contract in a full checkout before copying server/assistant." >&2; exit 1; }
endif

build: prepare-contract quality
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

# Install the pinned tool once per user, outside the service dependency graph.
LINT_VERSION := v2.16.0
LINT := $(HOME)/.cache/runloom/$(LINT_VERSION)/golangci-lint
# These checks have pre-existing findings. Gate new violations in PRs.
CHANGED_LINES := errcheck,contextcheck,noctx,errorlint,gocritic,gosec,decorder,funcorder,misspell,revive,staticcheck
SCOPE ?= .
ifeq ($(SCOPE),.)
lint: prepare-contract
endif
.PHONY: setup-quality format format-check lint lint-changes lint-report quality
setup-quality: $(LINT)
	"$(LINT)" config verify
$(LINT):
	GOBIN="$(dir $@)" $(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(LINT_VERSION)
format: $(LINT)
	cd "$(SCOPE)" && "$(LINT)" fmt ./...
format-check: $(LINT)
	cd "$(SCOPE)" && "$(LINT)" fmt --diff ./...
lint: $(LINT)
	cd "$(SCOPE)" && "$(LINT)" run ./...
lint-changes: $(LINT)
	"$(LINT)" run --enable-only=$(CHANGED_LINES) --new-from-rev="$(BASE_SHA)" ./...
lint-report: $(LINT)
	"$(LINT)" run --enable-only=$(CHANGED_LINES),funlen,gocyclo,gocognit,nestif --issues-exit-code=0 ./...
quality: format-check lint
