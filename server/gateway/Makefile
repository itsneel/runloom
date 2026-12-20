GO ?= go
DOCKER ?= docker
IMAGE ?= runloom-gateway:local
export GOWORK := off
.PHONY: build test race vet run docker-build
build: quality
	@mkdir -p bin
	$(GO) build -mod=vendor -o bin/runloom-gateway ./cmd/gateway
test:
	$(GO) test -mod=vendor ./...
race:
	$(GO) test -mod=vendor -race ./...
vet:
	$(GO) vet -mod=vendor ./...
run:
	$(GO) run -mod=vendor ./cmd/gateway
docker-build:
	$(DOCKER) build --tag $(IMAGE) .

# Hooks point SCOPE at a snapshot of the index or pushed revision.
SCOPE ?= .
LINT = cd "$(SCOPE)" && sh "$(CURDIR)/quality/lint.sh"
SPACING = $(GO) run -mod=vendor ./quality
.PHONY: setup-quality format format-check lint lint-report quality
setup-quality:
	$(LINT) version
format:
	$(LINT) fmt ./...
	$(SPACING) -w "$(SCOPE)"
format-check:
	$(LINT) fmt --diff ./...
	$(SPACING) "$(SCOPE)"
lint:
	$(LINT) run ./...
lint-report:
	$(LINT) run --enable-only=funlen,gocyclo,gocognit,nestif --issues-exit-code=0 ./...
quality: format-check lint
