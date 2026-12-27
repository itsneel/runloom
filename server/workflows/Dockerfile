FROM golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS build
WORKDIR /src
ENV GOWORK=off GOTOOLCHAIN=local GOPROXY=off
COPY go.mod go.sum ./
COPY vendor ./vendor
COPY cmd ./cmd
COPY internal ./internal
RUN --network=none --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -mod=vendor -trimpath -buildvcs=false -ldflags="-s -w" -o /out/runloom-workflows ./cmd/workflows && \
    CGO_ENABLED=0 go build -mod=vendor -trimpath -buildvcs=false -ldflags="-s -w" -o /out/runloom-code ./cmd/code && \
    CGO_ENABLED=0 go build -mod=vendor -trimpath -buildvcs=false -ldflags="-s -w" -o /out/runloom-vault ./cmd/runloom-vault

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
LABEL org.opencontainers.image.licenses="MIT"
COPY LICENSE /usr/share/licenses/runloom/LICENSE
COPY vendor/github.com/paralin/go-quickjs-wasi/LICENSE /usr/share/licenses/runloom/QuickJS-NG-LICENSE
COPY vendor/github.com/tetratelabs/wazero/LICENSE /usr/share/licenses/runloom/wazero-LICENSE
COPY vendor/github.com/go-sql-driver/mysql/LICENSE /usr/share/licenses/runloom/mysql-driver-LICENSE
COPY vendor/filippo.io/edwards25519/LICENSE /usr/share/licenses/runloom/edwards25519-LICENSE
COPY --from=build --chmod=0555 /out/runloom-workflows /runloom-workflows
COPY --from=build --chmod=0555 /out/runloom-code /runloom-code
COPY --from=build --chmod=0555 /out/runloom-vault /runloom-vault
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/runloom-workflows"]
