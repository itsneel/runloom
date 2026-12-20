GO ?= go
DOCKER ?= docker
IMAGE ?= runloom-auth:local
LOCAL_ADMIN_IMAGE ?= runloom-local-admin:local
export GOWORK := off
.PHONY: build test race vet run docker-build docker-build-api docker-build-local-admin
build: quality
	@mkdir -p bin
	$(GO) build -mod=vendor -o bin/runloom-auth ./cmd/auth
	$(GO) build -mod=vendor -o bin/runloom-local-admin ./cmd/local-admin
test:
	$(GO) test -mod=vendor ./...
race:
	$(GO) test -mod=vendor -race ./...
vet:
	$(GO) vet -mod=vendor ./...
run:
	$(GO) run -mod=vendor ./cmd/auth
docker-build: docker-build-api docker-build-local-admin
docker-build-api:
	$(DOCKER) build --tag $(IMAGE) .
docker-build-local-admin:
	$(DOCKER) build --file Dockerfile.local-admin --tag $(LOCAL_ADMIN_IMAGE) .

# Install the pinned tool once per user, outside the service dependency graph.
LINT_VERSION := v2.16.0
LINT := $(HOME)/.cache/runloom/$(LINT_VERSION)/golangci-lint
# These checks have pre-existing findings. Gate new violations in PRs.
CHANGED_LINES := errcheck,contextcheck,noctx,errorlint,gocritic,gosec,decorder,funcorder,nilerr,revive,sqlclosecheck,staticcheck,unused
SCOPE ?= .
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
