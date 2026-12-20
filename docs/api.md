# Runloom API documentation

Interactive Swagger UI is served by the Go API at `/api/docs/studio/` and `/api/docs/consumer/`. Open these paths on your running Studio/API origin (for example `http://localhost:4200/api/docs/studio/` after upgrading a local installation). Each page has its own specification and Authorize control. JSON downloads are `/api/v1/studio/openapi.json` and `/api/v1/openapi.json` respectively.

The docs and specs are publicly readable; execution endpoints retain all authentication, role, scope, grant and ownership checks. Paste only an access token into Authorize. Studio requires the human token and a team header on scoped requests; Consumer requires an execution service-account token. Tokens are not persisted, and switching docs pages does not carry authorization across interfaces. Try it out sends real requests, not simulations. Static assets are embedded locally, with no CDN or online validator.

The Workflows build bundles the Studio contract and embeds it in the API binary. Swagger UI and the Model Context Protocol (MCP) server use the same document. Deploying a new API build updates the served contract.

Runloom has separate API contracts for the Angular Studio applications and external backend consumers. Choose the guide for your caller; credentials and permissions cannot be substituted between interfaces.

Verified against repository code on 2026-10-02. Only `v1` is implemented. These documents describe the code, not confirmation that a running installation has been upgraded.

| Guide | Audience and base path | Access model |
| --- | --- | --- |
| Studio Swagger `/api/docs/studio/` and `/api/v1/studio/openapi.json` | Angular host, workflow builder and management; `/api/v1/studio` | Verified human login and organization/team roles |
| Consumer Swagger `/api/docs/consumer/` and [integration guide](consumer-api.md) | Backend integrations; `/api/v1` | Service-account token, explicit workflow/version grants, operation scopes and owned root runs |
| [Studio workflow execution details](workflow-api.md) | Start, status, resume and cancel examples for human callers | Same Studio permissions; not a consumer interface |
| [Model Context Protocol](mcp.md) | Remote workflow clients using Streamable HTTP | Per-team personal MCP token or exchanged service-account credential |
| [Consumer OpenAPI JSON](../server/workflows/internal/api/consumer.openapi.json) | Import into an API client or generate a client | Served publicly at `GET /api/v1/openapi.json`; execution requests still require authentication |

## Supported workflow operations

A workflow definition is the reusable design. A run is one execution of a published version or Studio draft snapshot. Status, resume and cancellation address a run ID, not a definition ID.

| Operation | Studio | Consumer |
| --- | --- | --- |
| List accessible workflows | Team definitions, including drafts | Granted main versions with `is_latest` marking the newest publication |
| Start a published main workflow | Editor/admin | `runs:start` and a grant covering the requested number or [resolved `latest` version](consumer-api.md#follow-the-latest-published-version) |
| List runs and get status | Authorized team's runs | `runs:read`, own root runs and retained version grant |
| Stop permanently | Request cancellation | Request cancellation with `runs:cancel` |
| Stop temporarily or pause on demand | No general run endpoint; design a Pause node | Not implemented |
| Resume an existing pause | Editor/admin, addressed to the paused run/step | Not implemented; do not use a Studio token as a workaround |
| Send a named signal | Editor/admin for ordinary targets | `runs:signal` for [external-only targets](consumer-api.md#send-an-external-signal) on owned runs with retained grants |
| Deliver to a waiting Callback node | Editor/admin | `runs:callback`, own root run and retained version grant |
| Cancel a run | Editor/admin | `runs:cancel`, own root run and retained version grant |
| Force terminate | No public Runloom endpoint | No endpoint |
| Test unpublished main/child draft | Studio test for workflows without external-only targets | Main draft with draft access and a version 0 grant |

Cancellation is asynchronous and cannot be undone by resuming. A schedule's pause/resume actions control future triggers, not an already-running workflow. Consumer pause/resume requires a separately implemented and authorized API extension; this documentation does not add it.

## Shared conventions

Use HTTPS outside local development and the installation's configured API origin. Public browser startup routes are `GET /api/v1/health` and `GET /api/v1/auth/config`. Operational `/healthz` and worker `/readyz` probes remain unversioned. Keycloak authentication routes belong to the identity provider.

Studio requires a human access token and, for workflow operations, `X-Runloom-Team`. Consumer requests use a separate execution-audience token and derive the team from the service account. Never put client secrets in a browser. Only consumer starts offer the documented durable `Idempotency-Key` contract.

See [API version policy](workflow-api.md#api-versions), [authentication](authentication.md), and [deployment](deployment.md). The [supplemental Studio guide](studio-api.md) and consumer guide explain lifecycle and retry details alongside the interactive specifications.

## Maintaining the Studio contract

1. Edit the JSON files in `server/api-docs/studio/`. The entry point is `openapi.json`. Its `$ref` values select paths and schemas by feature. For example, `./paths/runs.json#/~1runs` selects the `/runs` key. Shared headers and responses live in `parameters.json` and `responses.json`. Edit workflow and schedule schemas in `spec/`.
2. Run `make bundle-studio-openapi` at the repository root before invoking Go or Docker directly. Workflows Make targets run this step automatically with Node.js alone. Git ignores the bundled `server/workflows/internal/api/studio.openapi.json`.
3. For validation, run `make setup-api-docs` and `make test-api-docs`. These check references, operation identifiers, Swagger assets and Go route coverage. To include the Swagger browser test, set `RUNLOOM_PLAYWRIGHT_MODULE` to the installed Playwright module and optionally set `RUNLOOM_CHROME` to the browser executable.
4. If the contract changes, install the docs site dependencies with `make setup-docs` and run `make sync-docs`. Review and commit the updated digest in `docs-site/content/snapshot.json` alongside the source changes. The docs site tests compare the bundled file with this digest.
