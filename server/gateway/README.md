# Runloom gateway

This is an independent Go module. Run `make build`, `make test`, or `make docker-build` in this directory. Its Docker context is this directory alone. No parent module, Go workspace, sibling source, or sibling build is required.

Dependencies are pinned in go.mod and committed in vendor. The authentication SDK, where used, is an independent versioned dependency, not a shared source directory. Runtime configuration is mounted using RUNLOOM_CONFIG_FILE; credentials are read from referenced files, never baked into images.

## Go formatting and linting

Run these commands inside `server/gateway`. The [module policy](.golangci.yml) uses golangci-lint 2.16.0. On Linux and macOS with AMD64 or ARM64, the first invocation downloads the pinned release from GitHub and verifies its SHA-256 checksum before caching it. For offline builds, place that version on `PATH` or run `make setup-quality` while connected.

1. `make format` groups imports, wraps long expressions toward 100 columns and separates functions and methods by a blank line. Keep related struct fields together and preserve the order of existing fields.
2. `make quality` checks formatting and lint rules without rewriting files. It enforces a 120-column limit, declaration and function order, error handling and resource cleanup. `make build` and pull request CI run these checks. Tests and handwritten mocks are included. Generated code and vendored dependencies are excluded from style checks.
3. `make lint-report` reports function length, nesting and complexity for review. These findings are advisory.
4. In a full repository clone, run `make install-hooks` at the repository root. The commit hook formats staged Gateway Go files and stops if formatting would overwrite unstaged edits. The push hook checks the Gateway snapshot being pushed. A standalone service checkout can run the Make targets directly.
