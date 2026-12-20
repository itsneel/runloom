# Runloom gateway

This is an independent Go module. Run `make build`, `make test`, or `make docker-build` in this directory. Its Docker context is this directory alone. No parent module, Go workspace, sibling source, or sibling build is required.

Dependencies are pinned in go.mod and committed in vendor. The authentication SDK, where used, is an independent versioned dependency, not a shared source directory. Runtime configuration is mounted using RUNLOOM_CONFIG_FILE; credentials are read from referenced files, never baked into images.

## Go formatting and linting

Run these commands in `server/gateway`. The first run installs golangci-lint 2.16.0 with `go install` under the ignored `bin/` directory. Run `make setup-quality` while connected to prepare the tool and verify the [module configuration](.golangci.yml).

1. `make format` runs gofumpt, goimports and golines. The formatter targets 100 columns and allows adjacent one-line functions. Keep related struct fields together and preserve the order of existing fields.
2. `make quality` checks formatting and the module-wide lint rules, including a 100-column limit and declaration order. Native builds and pull requests require these checks. Tests and handwritten mocks are included. Generated code and vendored dependencies are excluded from style checks.
3. `make lint-changes BASE_SHA=origin/master` checks changed lines for unchecked errors, context propagation, error wrapping, code quality and security findings. Pull requests use the base commit. `make lint-report` lists existing findings and complexity warnings for review.
4. Run `make install-hooks` at the repository root once per trusted clone. The commit hook formats staged Gateway Go files and protects partial edits. The push hook checks the Gateway snapshot being pushed.
