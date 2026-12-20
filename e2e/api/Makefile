GO ?= go
export GOWORK := off

# Compile the live API suite without contacting a deployment in PR checks.
.PHONY: build test
build: quality
	$(GO) test -c -o /dev/null ./...
test:
	$(GO) test -run '^$$' ./...

# Install the pinned tool once per user, outside the service dependency graph.
LINT_VERSION := v2.16.0
LINT := $(HOME)/.cache/runloom/$(LINT_VERSION)/golangci-lint
# These checks have pre-existing findings. Gate new violations in PRs.
CHANGED_LINES := errcheck,contextcheck,noctx,errorlint,gocritic,gosec,decorder,misspell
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
