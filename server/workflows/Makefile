GO ?= go
DOCKER ?= docker
IMAGE ?= runloom-workflows:local
WORKER_IMAGE ?= runloom-worker:local
export GOWORK := off
.PHONY: build test race vet run docker-build docker-build-api docker-build-worker
test race vet run docker-build-api docker-build-worker lint-changes lint-report: prepare-studio
.PHONY: prepare-studio
prepare-studio:
ifneq ($(wildcard ../api-docs),)
	$(MAKE) -C ../.. bundle-studio-openapi
else
	@test -s internal/api/studio.openapi.json || { echo "Run make bundle-studio-openapi before copying server/workflows." >&2; exit 1; }
endif

build: prepare-studio quality
	@mkdir -p bin
	$(GO) build -mod=vendor -o bin/runloom-workflows ./cmd/workflows
	$(GO) build -mod=vendor -o bin/runloom-worker ./cmd/worker
	$(GO) build -mod=vendor -o bin/runloom-code ./cmd/code
	$(GO) build -mod=vendor -o bin/runloom-vault ./cmd/runloom-vault

# The anchored JSON paths in .gitignore are the list of generated fixtures.
.PHONY: sync-testdata
sync-testdata:
	@set -eu; \
	files=$$(sed -n '/\.\./d; s|^/\([a-zA-Z0-9_./-]*\.json\)$$|\1|p' testdata/.gitignore); \
	test -n "$$files"; \
	if [ ! -d ../../examples ] && [ ! -f ../../server/workflows/Makefile ]; then \
		for file in $$files; do \
			test -s "testdata/$$file" || { echo "Run make sync-workflow-testdata before copying Workflows. Missing $$file" >&2; exit 1; }; \
		done; \
		exit 0; \
	fi; \
	for file in $$files; do \
		test -s "../../$$file" || { echo "Missing or empty workflow test input: $$file" >&2; exit 1; }; \
	done; \
	for file in $$files; do \
		src="../../$$file"; dst="testdata/$$file"; \
		cmp -s "$$src" "$$dst" && continue; \
		mkdir -p "$$(dirname "$$dst")"; \
		tmp=$$(mktemp "$$dst.XXXXXX"); trap 'rm -f "$$tmp"' EXIT; \
		cp "$$src" "$$tmp"; mv -f "$$tmp" "$$dst"; \
		trap - EXIT; \
	done

test: sync-testdata
	$(GO) test -mod=vendor ./...
race: sync-testdata
	$(GO) test -mod=vendor -race ./...
vet:
	$(GO) vet -mod=vendor ./...
run:
	$(GO) run -mod=vendor ./cmd/workflows
docker-build: docker-build-api docker-build-worker
docker-build-api:
	$(DOCKER) build --tag $(IMAGE) .
docker-build-worker:
	$(DOCKER) build --file Dockerfile.worker --tag $(WORKER_IMAGE) .

# Install the pinned tool once per user, outside the service dependency graph.
LINT_VERSION := v2.16.0
LINT := $(HOME)/.cache/runloom/$(LINT_VERSION)/golangci-lint
# These checks have pre-existing findings. Gate new violations in PRs.
CHANGED_LINES := errcheck,contextcheck,noctx,errorlint,gocritic,gosec,bodyclose,decorder,funcorder,ineffassign,misspell,nilerr,revive,rowserrcheck,sqlclosecheck,staticcheck,unused
SCOPE ?= .
ifeq ($(SCOPE),.)
lint: prepare-studio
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
