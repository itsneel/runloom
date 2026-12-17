# Repository builds override this stage with the common/spec build context.
# A standalone source export can instead supply a prepared file.
FROM scratch AS workflow-schema
COPY internal/chat/workflow.schema.json /workflow.schema.json

FROM golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS build
WORKDIR /src
ENV GOWORK=off GOTOOLCHAIN=local GOPROXY=off
COPY go.mod go.sum ./
COPY vendor ./vendor
COPY cmd ./cmd
COPY internal ./internal
COPY --from=workflow-schema /workflow.schema.json ./internal/chat/workflow.schema.json
RUN --network=none --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -mod=vendor -trimpath -buildvcs=false -ldflags="-s -w" -o /out/runloom-assistant ./cmd/assistant
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
LABEL org.opencontainers.image.licenses="MIT"
COPY LICENSE /usr/share/licenses/runloom/LICENSE
COPY --from=build --chmod=0555 /out/runloom-assistant /runloom-assistant
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/runloom-assistant"]
