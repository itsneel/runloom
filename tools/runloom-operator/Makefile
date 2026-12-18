GO ?= go
DOCKER ?= docker
IMAGE ?= runloom-operator:local
export GOWORK := off
.PHONY: build test race vet run docker-build
build:
	@mkdir -p bin
	$(GO) build -mod=vendor -o bin/runloom-operator ./cmd/runloom-operator
test:
	$(GO) test -mod=vendor ./...
race:
	$(GO) test -mod=vendor -race ./...
vet:
	$(GO) vet -mod=vendor ./...
run:
	$(GO) run -mod=vendor ./cmd/runloom-operator $(ARGS)
docker-build:
	$(DOCKER) build --tag $(IMAGE) .
