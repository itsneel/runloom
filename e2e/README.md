# Live end-to-end verification

Run the Make targets at the repository root. The launcher sends tracked files under `e2e/` over SSH to the Omarchy build Mac. It verifies the host, the Kind API endpoint, the local Helm development setting and a private port forward to Studio. It never builds or deploys application images. Keep the checkout trusted. Tests run with real local administrator privileges.

## Setup

1. Use the existing `runloom-local` cluster and `runloom` release. Leave port 4200 free on the build Mac. The Keycloak redirect origin is `http://localhost:4200`.
2. Install the repository Node and Go versions, npm, jq, Helm, kubectl, Kind and flock on the build Mac. Make sure the SSH account can run the tools noninteractively. The runner uses the public development bootstrap account from [local service verification](../scripts/services-smoke.mjs). For a changed password, set `RUNLOOM_E2E_LOCAL_PASSWORD` on the build host. Never pass credentials on the command line.
3. Run `make e2e-check`. This exercises the health endpoint and the real Keycloak authorization code flow with PKCE. The first check creates a dedicated team. Subsequent runs reuse its ID under `~/.local/state/runloom-e2e`. Reserve this team for synthetic tests only.

## Running suites

Use `make e2e-list` to see unique case IDs, modules and the smallest profile that includes each test. This lists cases without contacting the cluster. Run `make e2e-quick` for smoke plus selected regression cases. Run `make e2e` for all installed suites, `make e2e-smoke` for critical paths or `make e2e-failed` to replay failures from the last run. A module filter restricts the selected tests. An empty selection or an unfinished test fails the command. Test retries are explicit. A host lock serializes runs.

`make e2e-report` copies the latest single-file Allure report to the desktop checkout at `e2e/.results/index.html`. On the build host it prints the report path. Reports include a deployed image inventory. The private state directory contains prior results and history. Keep it local and remove old report directories when no longer needed.

## Cleanup and recovery

Each run uses a new prefix. The runner deletes its journaled drafts through Studio and retires published fixtures. Published versions, execution records, audit history and the test team remain under normal retention rules. After an interrupted run, use `make e2e-cleanup` to retry journaled workflow cleanup. Wait for outstanding edit leases to expire before retrying. Other resources use per-test cleanup and may need inspection after a forced shutdown. No team-wide delete or database reset runs.

## API tests

Run `make e2e-api` to exercise the deployed APIs without launching a browser. For example, `make e2e-api MODULE=consumer` runs only consumer cases. Other groups are `health`, `auth`, `workflows`, `workflow-builder`, `management`, `connections`, `webhooks`, `mcp`, `schedules` and `reviews`. The [case list](api/suite.mjs) marks the smoke subset.

Tests use Go, Resty and Testify. They start real runs, publish versions, create temporary service accounts and personal MCP credentials, and exercise authorization boundaries. Revoked credentials and retired versions may remain visible. The webhook checks exercise configuration without sending to a remote destination. Connection listing does not probe cloud providers.
