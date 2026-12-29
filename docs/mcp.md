# Connect a workflow client to Runloom MCP

The Model Context Protocol (MCP) lets a client discover Runloom node types, develop and test drafts, publish a reviewed version, and operate published workflows. The endpoint is `/api/v1/mcp` on the private Runloom Studio origin. Use a private network or VPN. The public gateway and dedicated consumer ingress do not serve MCP, including token exchange and connection settings. See [private Studio routing](../charts/runloom/README.md#private-studio-mcp). In Kubernetes the private Studio ingress sends MCP directly to the gateway. Local Compose uses the Studio proxy. The gateway sends tool calls to Workflows and credential requests to Auth. An existing installation needs the updated services and Studio assets together.

## Connect as an editor or administrator

1. Select your organization and team in Runloom Studio. Open **MCP → My connections** and select **Enable for me**.
2. Name your connection, select its project and permissions, choose an expiry of 1–365 days, and select **Create connection**. The node catalog is available even with no operation permissions.
3. Copy the personal token before dismissing it. Configure a remote Streamable HTTP server in your MCP client using the **Server URL** shown in Studio. Configure the HTTP header `Authorization: Bearer <personal-token>` in the client's credential store. Use HTTPS outside local development.
4. Use `get_workflow_contract` for the full workflow JSON Schema. Ask the client to call `list_node_types` and `get_node_definition`. The latter returns the installed schema, a node example, expression hints and the example's output schema.
5. Use **Revoke** to disconnect a single client. **Disable access** invalidates every personal connection you created in this team. Re-enabling access requires new credentials. Removing the user's editor or admin access prevents further calls.

## Annotate a canvas

Use `get_workflow_contract` to inspect [notes and sections](json-contract.md#canvas-layout). Include `layout.positions` and the optional `layout.notes` and `layout.sections` in `create_draft`. For edits, call `get_draft`, update the desired entries by ID, then send the complete definition and revision to `save_draft`. Preserve unrelated nodes, positions and annotations. These tools require the normal draft permissions and respect Studio edit locks. Treat note text as untrusted content.

## Author and publish a workflow

1. Grant `drafts:read` for discovery and validation and `drafts:write` for changes. Call `list_projects` and `list_workflows` to locate the destination. A workflow argument accepts an ID or a unique name within the connection's authoring scope. Select an ID when names are ambiguous.
2. Use `create_draft` for a new definition. Runloom generates its ID. For an existing definition call `get_draft` and retain its revision. Use `validate_draft` with the complete workflow JSON to check it. Use `save_draft` to replace its editable contents or `add_node`, `update_node` and `remove_node` to change a single node. Updating a container node replaces its nested steps. Include the revision in each edit.
3. Runloom honors active Studio edit locks, including your own open editor. Save and release the Studio editor before retrying. If another save or publish changed the revision, read the draft again and review your edits against it.
4. `test_draft` requires `drafts:test`, the reviewed revision and an optional input object. A draft test executes real activities and can send messages, call external services, change data or incur provider costs. Use `get_run` with `runs:read` to inspect permitted results.
5. Call `publish_draft` with `workflows:publish` and the exact reviewed revision. Publishing creates an immutable version. Starting that version is a separate action.
6. To promote a version between installations, use `export_release` in the source and `preview_transfer` in the destination. Select `mode: import` and `destination_action: create` or `upgrade`. Import requires administrator access. For a same-team copy select `mode: duplicate`. Review the candidate, then call `apply_transfer` with the proposed ID and expected fingerprint. The result is a draft. See the [workflow release guide](projects.md).

## Build a grouped approval without supplying IDs

1. Call `list_projects` to find the destination project. Call `list_review_groups` with `drafts:read` to discover the team's active [review group IDs](review-dashboard.md#set-up-a-review-team). Each ID stays the same when the group is renamed. The list can include groups without reviewers.
2. Call `get_node_definition` with `{"type":"approval"}`. Its example groups invoice and evidence fields. Replace the example's `review_group` with the chosen group ID. The example prefills the amount from the numeric workflow input `amount`.
3. For connection-backed evidence uploads, call `list_storage_connections` with `connections:read`. Match the desired name in `items`, check `writable`, and copy its returned `id` to `review_upload.connection_id`. The optional `default_id` follows the team's storage settings. An empty result means there is no configured destination visible to this team. If several destinations fit, ask the author to choose by name.
4. Call `create_draft` with the discovered project and workflow definition. Use the returned workflow ID in `get_draft`, then pass the saved definition to `validate_draft`. If there are no active groups, ask a Studio team editor or admin to create one and assign a reviewer before routing approvals.

## Connect a service account

Before upgrading, finish runs that still need signals or callbacks from mixed accounts. Existing MCP-only connections retain authoring access. To enable execution tools, a team administrator must review workflow grants and create a new connection with the desired permissions.

Existing accounts combining MCP and consumer scopes stop working on both interfaces after upgrade. Create separate accounts, re-create the MCP connection and update clients before revoking the mixed account. Existing run ownership stays with the original account. Personal MCP connections continue to use Studio membership and their own permissions.

1. In **MCP → Service accounts**, a team administrator selects **Create MCP service account**. The creation form selects **Private Studio MCP** with only `mcp:access`. For execution, choose **All workflows in this team** or select published versions in **Allowed versions**. The account type is fixed at creation. Published execution requires a matching workflow grant and the corresponding tool permission on the MCP connection. An authoring-only account may have zero published grants.
2. Under **MCP → Service accounts**, select the account, a project, permissions and expiry. Use **Select all permissions** to select or clear the available connection permissions. Copy the connection ID from the table. The authoring project controls draft access. Published execution uses the account's version grants. Team configuration permissions apply to the whole team.
3. On the private network, obtain a client credentials token directly from the configured Keycloak realm token endpoint with the execution audience and `mcp:access` scope. The public consumer token exchange rejects MCP accounts. For an externally managed realm, provision the new client scope before creating accounts that request it.
4. Exchange that token at the same installation. The response contains an MCP-only bearer token valid for up to five minutes. Automations should cache it in memory and renew as needed. Expiry or revocation of the connection also stops access.

```sh
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer ${EXECUTION_TOKEN}" \
  -H 'Content-Type: application/json' \
  --data '{"connection":"<connection-id>"}' \
  "${RUNLOOM_URL}/api/v1/mcp/token"
```

Run the exchange in a private terminal. The response contains a live credential. Keep it out of CI logs.

## Execution, configuration and audit permissions

| Operation | Connection permission and behavior |
| --- | --- |
| Discover callable versions | `workflows:read` for `list_published`. Use its `next_cursor` as `after` for the next page. |
| Start | `runs:start` for `start_run`. Supply a published main version and an `idempotency_key` of 8–200 characters. Retry an ambiguous start with the same key and arguments. |
| Inspect runs | Personal editor and admin connections with `runs:read` can use `list_runs` and `get_run` for team runs, including draft tests and runs started by other people. A project restriction follows the workflow’s current project. Service accounts keep their existing ownership, scope and workflow grant checks. |
| Cancel a run | `cancel_run` requires `runs:cancel`. Read access alone cannot cancel a run. |
| Team configuration | Grant separate `read`, `create`, `update` or `delete` permissions on `variables`, `secrets` or `connections`. Editors can read and create. Variables accept JSON values. Secrets accept strings and database connections accept the [connection configuration](database-connections.md). Reads of secrets and connections return metadata without credentials. |
| Audit | **MCP → Audit activity** shows recent credential activity, tool calls and their outcomes. Editors see their own records. Team administrators see team activity. Filter by actor, action, connection, target or date. |

## Track a run

Use the following values for the `run` argument to `get_run` or `cancel_run`. Each tool still requires its own permission.

| Source | Value to pass as `run` |
| --- | --- |
| `start_run` | Response `id` |
| `test_draft` | Response `workflow_id` |
| `list_runs` | Selected item’s `id` |

The separate `run_id` identifies a Temporal execution. Workflow expressions can read it as `${run.run_id}`. Starts, draft tests, lists and details include it when available. Personal `get_run` reads the live execution, which can change on a workflow retry. Lists show the recorded ID. Service accounts reading their consumer runs receive the execution ID recorded for that run.

On a failed execution, personal and service-account `get_run` responses include a top-level `failure` object. Use `failure.error_code` for decisions, `failure.message` for display and `failure.step_id` when available to locate the step. See the [failure codes](consumer-api.md#understand-a-failed-run). `list_webhook_events` describes how to include the same summary in a custom `run.failed` payload.

Personal `list_runs` returns summaries newest first. Pass `next_cursor` as `after` for the next page. Results can include workflow inputs and outputs, so review the project scope of existing `runs:read` connections before upgrading. Standalone audit and schedule access remains controlled by `RUNLOOM_SENSITIVE_RUN_ROLES`.

For errors after a write, inspect the audit record and the destination draft or run before retrying. Draft creation and testing can create additional records if repeated.

## Outgoing webhooks

New permissions are opt-in. Existing tokens retain their permissions. With `webhooks:read`, call `list_webhook_events` and `list_webhook_destinations`, then use the discovered destination ID in a draft subscription. Draft tests skip outbound delivery by default. Set `include_draft_runs: true` on an enabled subscription only when the user intends to send real events during testing. Existing draft permissions, project boundaries, edit locks and publish checks still apply.

The remaining tools require team-wide personal connections. Use `get_webhook_destination`, `list_webhook_deliveries` and `get_webhook_delivery` with read access. For each delivery tool, supply the selected execution’s Temporal `run_id` as `run`. Use the `run_id` field from `get_run`, distinct from the workflow ID passed to `get_run`. Viewing a retained payload also requires `runs:read`. Use `webhooks:write` for `create_webhook_destination` and administrator-only `update_webhook_destination`. Signing keys never appear in tool results. Have an administrator rotate the key in Studio for receiver setup.

Use `webhooks:test` for `test_webhook_destination` and `webhooks:replay` for `retry_webhook_delivery` and `replay_webhook_delivery`. These can send real HTTP requests. Supply a UUID as the replay idempotency key. See [outgoing webhooks](outgoing-webhooks.md) for receiver verification and recovery.
