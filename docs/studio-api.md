# Runloom Studio API reference

This guide covers the APIs used by the Angular host, workflow builder and management application: login context, projects, definitions, versions, draft tests, run controls, teams, credentials and analytics. Base path: `/api/v1/studio`. Backend integrations must use the separate [consumer API reference](consumer-api.md); human and service-account credentials are not interchangeable. The [API index](api.md) compares supported operations.

Verified against repository routes on 2026-10-02. Deployment availability depends on rebuilding and upgrading your installation. Only `v1` is implemented; unversioned application endpoints and unsupported versions are not aliases for the latest API.

## Spotlight

Verified against the Spotlight handler on 2026-12-20. Send a Studio bearer token and `X-Runloom-Team` with `GET /api/v1/studio/spotlight`. The default `scope=catalog` returns projects, workflows, nodes, prompts and permitted configuration metadata. Editors and admins can search connection metadata, secret and variable names and webhook destination hosts. Only admins can search service accounts. Webhook paths and query strings, variable values, credentials, workflow configuration and run payloads stay out of results.

Use `scope=schedules` for roles permitted to read schedules. Other team roles receive an empty list. Use `scope=runs&status=failed&custom_tag=invoice-123` to search run history. Optional `search` matches IDs and partial tags. Use `project_id` and inclusive UTC days `from` and `to` to narrow results. Pages contain up to 40 runs. Pass `next` as `cursor` with the same filters. To refresh recent links, use `scope=recent` and repeat `workflow_id` for up to eight run identifiers. Missing runs are omitted.

A successful response contains `items` with `type`, `id` and `name` plus relevant metadata. An optional `unavailable` array identifies incomplete catalog groups. Retry a failed read after resolving invalid filters (400), a missing session (401), denied team access (403) or an unavailable service (503). Searches are read-only.

## Entry points

| Interface | Base path | Authentication | Intended use |
| --- | --- | --- | --- |
| Studio and management | `/api/v1/studio` | Verified human access token for Studio | Author, publish, test, operate runs and manage authorized organizations/teams |
| Public startup | `/api/v1/health`, `/api/v1/auth/config` | None | Dependency health and browser login configuration |

Use Swagger UI at `/api/docs/studio/` on the running API/Studio origin. The machine-readable [Studio OpenAPI document](api.md#maintaining-the-studio-contract) is served at `/api/v1/studio/openapi.json`; this prose guide supplements it. Documentation is public, but Try it out requires appropriate human credentials. Keycloak's `/auth` endpoints belong to the identity provider, not Runloom. Infrastructure probes `/healthz` and worker `/readyz` are intentionally unversioned.

Use the same origin as Studio, normally `http://localhost:4200` for a forwarded local Kubernetes installation. Compose/custom installations may use another port. The Studio proxy forwards `/api` to the Go backend. Use HTTPS outside local development. See [deployment](deployment.md#development-cluster) and [API version policy](workflow-api.md#api-versions).

## Authentication and headers

Studio users sign in interactively through Keycloak. Runloom does not provide a password-login or password-reset API. Google login and password recovery are identity-provider functions. Send a short-lived access token, not an ID token. See [authentication](authentication.md).

| Header | When used | Meaning |
| --- | --- | --- |
| `Authorization: Bearer <access-token>` | Protected endpoints | Verified human token for Studio; service-account tokens are rejected |
| `Content-Type: application/json` | JSON request bodies | Submit one JSON value; typed request bodies reject unknown fields. Bodies that carry a workflow definition (draft save, validate and test run, import, assistant proposals, and the MCP draft, node and transfer tools) also reject repeated property names and names that differ only in letter case |
| `X-Runloom-Team: <team-id>` | Studio workflow/project/run operations | Select a team the human belongs to; not needed for `/me` or management routes that name their team in the URL |
| `X-Runloom-Edit-Token: <session-uuid>` | Studio edit leases and protected workflow writes | Identifies the editor session; never bypasses role checks |
| `X-Runloom-Project: <project-id>` | Studio draft save | Chooses the authoring folder; omission preserves membership or uses General for a new workflow |
| `X-Runloom-Commit-Message` | Studio draft/version operations | Optional commit description; see [workflow versioning](versioning.md) |

Actor identity comes from verified authentication, not a caller-supplied actor field/header. Project folders do not grant execution permissions. These rules describe the authenticated product gateway, not a directly exposed internal handler in a test fixture.

## Access by role

| Action in the selected team | Viewer | Editor | Team admin or organization owner/admin |
| --- | --- | --- | --- |
| List/read definitions, versions, projects, run status and history | Yes | Yes | Yes |
| Save, publish, restore, move workflows and acquire edit leases | No | Yes | Yes |
| Start main runs, test drafts, resume gates and cancel team runs | No | Yes | Yes |
| Inspect Operations and restart eligible runs | Only granted versions | Yes | Yes |
| Resolve a failure manually with evidence | No | Yes | Yes |
| Set recovery policy for a published version | No | No | Yes |
| Deliver approvals, callbacks and named signals | No | Yes | Yes |
| Create/change schedules and project folders | No | Yes | Yes |
| Manage service accounts, credentials and secret/budget writes | No | No | Yes |

Studio access is team-wide, not restricted to runs started by the current person and not filtered by consumer grants. An editor can operate a consumer-started run recorded in their authorized team. Membership is checked on each request; cross-team run IDs return 404 before Temporal access. Organization owners/admins have effective admin access to their organization's teams. Ordinary organization membership does not grant access to every team. A team admin is not automatically an organization admin. See the management sections for path-specific permissions and [authentication](authentication.md) for membership rules.


## Studio workflow quick start

Examples use synthetic IDs and placeholders. Starting a run or draft test can send email, call external APIs or incur LLM charges; neither is a dry run.

1. Call `GET /api/v1/studio/me` with a human token to discover accessible organizations and teams. Select a team with editor/admin access.
2. Save and publish a main workflow using Studio or the definition endpoints below for production execution. Draft version `0` runs only through Studio's separate test endpoint. Acquire an edit lease before authoring an existing workflow, then reload its latest draft.
3. Start a published workflow using the human token and selected team.

```http
POST /api/v1/studio/runs HTTP/1.1
Host: localhost:4200
Authorization: Bearer <studio-access-token>
X-Runloom-Team: <team-id>
Content-Type: application/json

{"definition_id":"onboarding","version":1,"input":{"name":"Alex"}}
```

The HTTP 201 response includes `workflow_id`, `run_id`, `definition_id` and `definition_version`. Use `workflow_id` for subsequent Studio run URLs; `run_id` is the Temporal execution identifier. Omitting `version` selects the latest published definition. Studio starts do **not** have the consumer API's durable idempotency contract; do not blindly retry a lost response.

Read `GET /api/v1/studio/runs/{id}` for live status. Send `POST /api/v1/studio/runs/{id}/cancel` to request cancellation; HTTP 200 with `{"cancelled":true}` acknowledges that request, not completed cleanup. Full examples and response fields are in [workflow execution](workflow-api.md).

## Studio endpoint catalog

All paths in this section are relative to `/api/v1/studio`. Workflow/project/run routes require a team header. Team viewers can read; editors/admins can write. Organization owners/admins have effective team-admin access. Management routes enforce the organization/team named in their path and their own role rules.

### Definitions and publishing

| Method | Path | Request or result |
| --- | --- | --- |
| GET | `/catalog` | Available node/activity catalog |
| POST | `/definitions/validate` | Workflow JSON; validation result, no run |
| POST | `/definitions` | Workflow JSON; save draft and commit, 200 |
| GET | `/definitions` | Definition summaries; optional `project_id` |
| GET | `/definitions/{id}` | Definition JSON; optional `version`, including `0` for the draft |
| GET | `/definitions/{id}/history` | Published versions and commit history; optional bounded `limit` |
| GET | `/definitions/{id}/commits/{commit}` | Stored commit |
| POST | `/definitions/{id}/commits/{commit}/restore` | `{"message":"Restore reviewed design"}`; create a new draft, not overwrite a published version |
| POST | `/definitions/{id}/publish` | Publish an immutable version from the saved draft |
| POST | `/definitions/{id}/test` | `{"definition":<workflow JSON>,"input":{}}`; test a main/child draft snapshot without publishing, 201. Save a new workflow once first. Legacy `{"version":1,"input":{}}` tests published children only. See [test contract](workflow-api.md). |
| GET | `/definitions/{id}/edit-lock` | Safe owner/expiry status, never the lease token |
| POST | `/definitions/{id}/edit-lock` | Acquire a lease using `X-Runloom-Edit-Token` |
| PUT | `/definitions/{id}/edit-lock` | Renew that editor session's lease |
| DELETE | `/definitions/{id}/edit-lock` | Release that session's lease |
| POST | `/code/test` | JavaScript preview request; no workflow start |

Send the edit token on save, publish, restore and project moves. An active competing lease returns 423. An unlocked workflow can accept a tokenless legacy write under a one-operation reservation; that does not bypass an active lease. See [edit rules](workflow-editing.md#api-contract), [definition schema](../spec/workflow.schema.json), [commit/version API](versioning.md), and [JavaScript request and response contract](custom-code.md#studio-preview-api).

### Projects and schedules

| Method | Path | Request or result |
| --- | --- | --- |
| GET | `/projects` | Project array |
| POST | `/projects` | `{"name":"Finance"}`; created project, 201 |
| POST | `/projects/{project}/rename` | `{"name":"Operations"}`; renamed project, 200 |
| POST | `/definitions/{id}/project` | `{"project_id":"<destination-id>"}`; move within the team |
| GET | `/schedules` | Schedule array |
| POST | `/schedules` | Name, main definition ID, pinned version, input and one schedule expression; 201 |
| GET | `/schedules/{schedule}` | Schedule details, next runs and recent runs |
| POST | `/schedules/{schedule}/{action}` | `pause`, `resume`, `trigger` or `delete`; 200 |
| DELETE | `/schedules/{schedule}` | Delete the schedule; 200 |

Schedule bodies choose an interval, cron expression or one-time timestamp; see the exact fields and restrictions in [schedules](schedules-and-subworkflows.md). Triggering schedules and testing children cause real execution. Project moves do not change a published workflow or stop its runs. See [project contract](projects.md#api).

### Runs and workflow events

| Method | Path | Request or result |
| --- | --- | --- |
| POST | `/runs` | Start published main definition, 201 |
| GET | `/runs` | Run records; bounded `limit`, optional `include_usage=true` |
| GET | `/runs/{id}` | Live execution status/state |
| GET | `/runs/{id}/history` | `{run,events}` from application storage/audits, not raw Temporal replay history |
| GET | `/runs/{id}/llm-usage` | `{summary,entries,next_cursor,currency,scope}` |
| GET | `/audit` | Audit array; `workflow_id`, `definition_id`, bounded `limit` |
| POST | `/runs/{id}/approvals` | `{"step_id":"review","approved":true,"comment":"Reviewed"}` |
| POST | `/runs/{id}/callbacks` | `{"step_id":"callback","payload":{"reference":"example"}}` |
| POST | `/callbacks/{id}/{step}` | `{"payload":{"reference":"example"}}`; step comes from the URL |
| POST | `/runs/{id}/signals/{signal}` | `{"payload":{"ready":true}}`; ordinary target only. External-only targets return 403. If the permission query fails, retry after 503. See [consumer delivery](consumer-api.md#send-an-external-signal) |
| POST | `/runs/{id}/resume` | `{"step_id":"paused-step","payload":{}}` |
| POST | `/runs/{id}/cancel` | Request cancellation, 200 |
| POST | `/runs/{id}/terminate` | Immediately terminate a specific open execution with a reason, 200 |
| POST | `/webhooks/{definition}/{path}` | JSON input object; start the configured published main workflow |

Approvals, callbacks, signals and resumes return HTTP 200 with `{"accepted":true}` when the event is accepted. Acceptance does not mean the workflow has consumed it or completed. Despite the callback/webhook names, these routes are **not anonymous**: they require the human token, team scope and write permission. Cross-team run IDs are rejected before Temporal lookups/signals. There is no consumer event-delivery endpoint in v1. Named signals also target [independent Temporal handler paths](signal-handlers.md); an optional UUID `event_id` deduplicates handler invocations with the same sender and payload. Handler acceptance is not action completion.

A hard LLM budget limit pauses a workflow rather than completing/cancelling it. Resume must identify the paused step and will recheck the applicable budget. See [events and control semantics](workflow-api.md), [JSON node contracts](json-contract.md), and [LLM usage and budgets](llm-costs.md).

### Workflow recovery

Open **Operations → Failures** in Runloom Studio or choose **Operations** on a failed run in Run history. The queue shows failed published main workflows after automatic retries have ended. It excludes tests, active runs, cancellations, terminations and separate child or recovery entries. Filters and counts apply to loaded rows. Use **Load older runs** to continue. Select a row for a sanitized explanation, affected children and the original run.

![Example of a failed invoice run eligible for review and a payment requiring verification](images/workflow-recovery.png)

1. Under **Recovery policy**, a team admin can grant team viewers access to this published version. The grant does not change other Studio permissions. Full restart is off by default. Enabling it permits eligible restarts by granted viewers, editors and admins. The defaults are three attempts per original failure within seven days. Set 1–10 attempts and 1–30 days. Save the policy separately for each version.
2. **Retry failed node** requires the separate **Allow retry from a verified failed node** setting. Upgrade all workers before enabling it. A compatible worker reads the exact failed Temporal execution and confirms the top-level node, ordered completed steps and outputs. Preview lists which outputs will be reused. The new execution starts at the failed node and continues through the remaining supported steps. It never falls back to a full restart. A successful earlier HTTP response can be reused without repeating the request. Retry supports the local steps below and one email retry after a confirmed rejection before message transmission. An ambiguous send, a handler, loop, branch, approval, missing history or incompatible checkpoint blocks retry.
3. **Preview restart** shows the exact version and first step. **Restart workflow** starts a real, separate execution from the beginning with the original input. It reuses no prior outputs. Only manual Studio runs with matching Temporal history, valid original input and a supported definition qualify. Local transforms, collections, merge, code, wait, end, fail and Runloom echo steps are supported. External effects, webhooks, approvals, nested paths, variables, unavailable history and retired workflows block restart. A grant cannot override a safety check.
4. Enter a single-line reason. For **Resolve manually**, an editor or admin must also provide an evidence reference after verifying the business outcome. Manual resolution runs no steps. Omit credentials and sensitive information from both fields. Authorized operators can read these entries.
5. **Recovery history** shows attempts, actors, reasons and outcomes. Open the original or recovery run for execution details. Recovery never changes the failed original. A failed attempt reopens the same item. A completed recovery and a manual resolution have separate statuses.

For **Restart with corrected input**, a team admin must enable `corrected_enabled` for the published version. Only editors and admins can use it, one run at a time. Supply a complete JSON object. This replaces all original input, including removal of omitted fields. Preview counts added, changed and removed top-level fields without exposing values. Confirmation must include the identical object. A new execution starts at the beginning with the original version and no reused results. The original input stays unchanged. The replacement becomes normal run data visible in Run history. Keep secrets out of it.

For **bulk recovery**, an admin must also enable `bulk_enabled` on each relevant version. Select up to 20 visible failures and choose **Preview node retries** or **Preview restarts**. The dialog distinguishes ready, blocked and active runs. Confirm with a shared reason. Studio processes the ready rows one at a time and rechecks each permission, policy and plan. Keep this tab open until it finishes. A closed tab stops pending submissions. Previously accepted attempts continue. Retry unknown confirmations with their original IDs or check **Recovery history** before making a new selection. Each preview and confirmation in a batch carries the same `batch_id` UUID and a separate per-row preview ID.

Use the Studio bearer token and `X-Runloom-Team` for every request. Paths below are relative to `/api/v1/studio`. Use the original `workflow_id` for writes.

| Method | Path | Contract |
| --- | --- | --- |
| GET | `/operations` | Returns `items` and `next`. Pass `next` as `cursor` until empty, including after a page with no visible rows. |
| GET | `/operations/{id}` | Original or recovery workflow ID. Returns the failure, checks and history. Admins also receive viewer choices and the version policy. |
| POST | `/operations/{id}/policy` | Admin only. Send `enabled`, `retry_enabled`, viewer user IDs in `operators`, `max_attempts`, `window_days` and the current `revision`. Returns the saved policy. |
| POST | `/operations/{id}/preview` | Send `{"method":"restart"}`, `{"method":"retry"}` or `{"method":"resolve"}`. For a corrected restart send, for example, `{"method":"correct","input":{"name":"Example"}}`. Returns a plan and a five-minute confirmation ID in `preview`. |
| POST | `/operations/{id}/confirm` | Send the same `method`, `preview` and `reason`, plus `evidence` for manual resolution. Limit each text field to 500 UTF-8 bytes. Returns the attempt with 202 for a new restart or 200 for manual resolution or an identical replay. |

After a lost response, resubmit the identical confirmation. The team journal reserves a single attempt before dispatch. Reconciliation checks the reserved execution ID without dispatching again. Another active attempt blocks recovery. On 409, refresh and preview again. Check team access on 403 or 404, correct invalid fields on 422 and check service health on 503. A team admin can disable restart to stop new attempts while keeping previously submitted attempts and their history. Keep the original run records for as long as operators need access to recovery details. The journal stores policy and attempt records separately and has no automatic purge.

### Stop and resume semantics

Team admins and editors can request cooperative cancellation or immediately terminate an open team run from Run history. Termination requires the exact Temporal run ID and a reason. To wait and later continue, design a Pause node into the workflow. Pausing a **schedule** prevents future scheduled starts; it does not pause an existing execution.

An editor/admin resumes an existing pause using its run ID and the step reported in `state.paused_step` or `state.paused_steps`:

```http
POST /api/v1/studio/runs/<workflow-id>/resume HTTP/1.1
Authorization: Bearer <studio-access-token>
X-Runloom-Team: <team-id>
Content-Type: application/json

{"step_id":"review-pause","payload":{"note":"Ready to continue"}}
```

HTTP 200 with `{"accepted":true}` acknowledges signal delivery, not a confirmed state transition. The handler validates the step ID but does not verify that the run is currently paused at that step; an early resume can be buffered. Read current state first, target the correct run/step, and poll afterward. Do not use resume to complete an approval, callback or named-signal gate. Each has its own endpoint. A child's pause must be addressed to the child run. A budget pause rechecks the policy and may remain paused. Detailed examples are in [Studio run controls](workflow-api.md#4-resume-a-paused-workflow).

### Organizations and teams

| Method | Path | Request or result |
| --- | --- | --- |
| GET | `/me` | Human profile and accessible organizations/teams |
| POST | `/orgs` | `{"name":"Example organization"}`; 201 with `{id}` |
| POST | `/orgs/{org}/teams` | `{"name":"Operations"}`; 201 with `{id}` |
| GET | `/orgs/{org}/members` | Organization members |
| POST | `/orgs/{org}/members` | `{"email":"person@example.test","role":"member"}` |
| DELETE | `/orgs/{org}/members/{email}` | Remove membership; 200 with `{removed:true}` |
| PATCH | `/orgs/{org}/teams/{team}` | Effective team admin. Send `{"name":"Operations"}`. Returns 200 with `{saved:true}`. The team keeps its ID and memberships. Repeating the same name succeeds without another audit event. |
| GET | `/orgs/{org}/teams/{team}/member-candidates` | Effective team admins only. Returns `{emails:[...]}` for eligible members. |
| POST | `/orgs/{org}/teams/{team}/members/bulk` | `{"emails":["person@example.test"],"role":"editor"}`. Adds up to 100 in one transaction, queues email for each new assignment and returns `{added:N}`. |
| GET | `/orgs/{org}/teams/{team}/members` | Team members |
| POST | `/orgs/{org}/teams/{team}/members` | `{"email":"person@example.test","role":"editor"}` |
| DELETE | `/orgs/{org}/teams/{team}/members/{email}` | Remove team membership; 200 with `{removed:true}` |
| GET | `/orgs/{org}/audit` | Authorized organization audit records |

Organization roles are owner/admin/member; team roles are admin/editor/viewer. Role changes require management permission and preserve last-owner protections. URL-encode email addresses and other path parameters. See [identity and membership rules](authentication.md).

### Credentials and cost management

| Method | Path | Request or result |
| --- | --- | --- |
| GET | `/orgs/{org}/teams/{team}/service-accounts` | Account metadata, never client secrets |
| POST | `/orgs/{org}/teams/{team}/service-accounts` | Policy/grants; 201 with account, client ID and one-time secret |
| PUT | `/orgs/{org}/teams/{team}/service-accounts/{account}` | Update policy; 200 with `{updated:true}` |
| POST | `/orgs/{org}/teams/{team}/service-accounts/{account}/{action}` | `rotate` returns a replacement secret once. `revoke` blocks access once. `retry-cleanup` retries an incomplete provider disable. Repeated revocations return 409. |
| GET | `/orgs/{org}/teams/{team}/secrets` | Configuration state and secret metadata; never secret values |
| PUT | `/orgs/{org}/teams/{team}/secrets/{name}` | `{"value":"<secret>"}`; no allowed-origin field |
| DELETE | `/orgs/{org}/teams/{team}/secrets/{name}` | Remove stored secret |
| GET | `/orgs/{org}/llm-analytics` | Authorized spend KPIs, trends and paginated/sortable rows |
| GET | `/orgs/{org}/teams/{team}/llm-budget-policies` | Policies, project spend, alerts and changes |
| PUT | `/orgs/{org}/teams/{team}/llm-budget-policies/{policy}` | Save policy with optimistic revision checks |

Service-account management and secret/policy writes require effective team-admin access. Secret metadata and budget reads are available to authorized team members. Analytics only aggregates authorized teams. Credentials must not enter logs, source, screenshots or browser persistence. See the policy schema below, [workflow secrets](api-nodes-and-secrets.md), and [cost analytics and budgets](llm-costs.md).

### Service account policies

The `{account}` path value is the account's `client_id`. Create/update bodies use this policy shape:

```json
{
  "name": "Billing integration",
  "scopes": ["workflows:read", "runs:start", "runs:read", "runs:cancel"],
  "requests_per_minute": 60,
  "max_concurrent_runs": 5,
  "grants": [{"definition_id":"invoice","versions":[1],"input_fields":[],"output_fields":["receipt_id"]}]
}
```

Set `all_workflows: true` and `grants: []` on create or update to cover every current and future published main workflow version in this team. Saving this policy replaces individual grants, including legacy field restrictions. The default is explicit grants, with 1–100 workflows and 1–100 published versions each. MCP authoring-only accounts may have zero grants. Request rates are 1–10,000 per minute; maximum concurrent root runs are 1–10,000. Exposure fields name top-level fields; `*` is forbidden. Exposure controls responses, not the input schema accepted when starting a workflow.

Create and rotate return a one-time `client_secret`; list and policy-update responses never return it. Store it in the integrating backend's secret manager, never browser persistence. Scopes are immutable after creation: policy updates must retain the existing scope set, and adding or removing scopes returns 422. Create a new account to use different scopes. Rotation retains the client ID/run ownership but invalidates the previous credential generation. Revocation blocks subsequent requests without canceling running workflows. See [operator provisioning and credential lifecycle](consumer-api.md#team-administrator-workflow).

## Errors and retries

Studio handler errors normally use `{"detail":"message"}`. A 423 editing response also includes `error` and safe `lock` metadata. Router-level unmatched paths/methods may use a plain-text response; check the HTTP status and content type before decoding. Consumer errors use a different envelope documented in their separate guide.

| Status | Meaning and caller action |
| --- | --- |
| 400 / 422 | Invalid request/filter/schema; correct it before retrying |
| 401 | Missing, expired, revoked or wrong-kind token; authenticate appropriately |
| 403 | Insufficient role or team membership; do not switch credentials to bypass restrictions |
| 404 | Missing/inaccessible resource or unsupported endpoint/version |
| 409 | Conflict, including a stale policy revision |
| 423 | Active competing edit lease; show owner/status and wait or release the correct session |
| 500 / 502 / 503 | Storage/dependency/dispatch problem; acceptance may be uncertain, so reconcile before retrying mutations |

Studio start, draft test, webhook and schedule-trigger operations have no durable start-request idempotency guarantee. Adding an `Idempotency-Key` header does not provide consumer-style protection here. Reconcile uncertain outcomes before retrying mutations. Cancellation is cooperative and asynchronous; resume acceptance does not guarantee continuation. The API does not promise exactly-once external activity side effects.

Do not assume every list is cursor-paginated. Consumer lists use `items/next_cursor`; Studio run/audit lists use bounded arrays. LLM attempts use `entries/next_cursor`; analytics uses pages. Inspect each linked endpoint contract before implementing pagination or polling.

## Source and further reading

The checked implementation is in [Studio routes](../server/workflows/internal/api/server.go), [gateway and management routes](../server/workflows/internal/api/gateway.go), and [service-account management](../server/auth/internal/api/service_accounts.go). The [workflow schema](../spec/workflow.schema.json) defines workflow JSON, including optional saved canvas layout. Regression evidence lives in [team/role tests](../server/workflows/internal/api/gateway_test.go), [consumer boundary tests](../server/workflows/internal/api/consumer_test.go), and [API version routing tests](../server/workflows/internal/api/api_version_test.go). This documentation adds no endpoints, permissions, credentials or deployment changes.

## Outgoing notifications

The [outgoing webhook API](outgoing-webhooks.md) manages shared destinations and delivery history. The inbound trigger endpoint remains separate.

## Draft debugger

Team editors and administrators can select **Check** in the workflow builder. Studio sends the snapshot and optional sample input to `POST /api/v1/studio/definitions/checks`. This action does not save a draft or start a business run. It checks executable expressions, team references, nested nodes and pinned children. An isolated worker checks destination policy using its own DNS resolver without contacting the HTTP endpoint.

A report includes a snapshot fingerprint and diagnostics with the node path, field, code and severity. A private address requires an allowed host and a team URL variable with authentication. Preview checks the credential reference without reading the token. A successful check cannot establish that the destination will accept credentials or be reachable later. Runtime checks still apply. An unavailable worker, unresolved destination or exhausted check budget produces an unverified result. The preview budget is 20 distinct origins or variables and 12 seconds per report.

### Temporary fixtures

A pin is a sanitized sample result in the current builder. Its lifetime is at most 15 minutes. A change of editor, team, draft, occurrence, sample input or dependency fingerprint invalidates it. Supply a synthetic replacement if a value was masked or truncated. Pins never travel in a published definition, export or duplicate.

### Test node

Select a node and choose **Test node**. Supply synthetic workflow input and any upstream step values. Choose Dry run to inspect resolved fields or Mocked to supply a response. Use **Pin output** for a downstream test. An approved mock can coexist with a blocked destination. The mock says nothing about network reachability.

`POST /api/v1/studio/definitions/test-node` accepts a definition, node ID, input, upstream steps, mode and optional mock. It evaluates supported pure operations and previews requests without running the preceding or following nodes. Integration effects require a synthetic response. The response keeps the worker policy decision separate from the simulated output. Use synthetic values only. Sample material may enter debug execution history.

### Step through a draft

**Debug** opens a resizable panel next to the canvas. Select a sample, add breakpoints and step through one occurrence at a time. The regular **Test** action can still cause real effects. Debug starts in Dry run. If an external result is needed, supply a mock. A temporary override affects the session only.

`POST /api/v1/studio/debug-sessions` starts a private session. `GET /api/v1/studio/debug-sessions/{id}` reads the confirmed state after reconnect. Post commands to `/api/v1/studio/debug-sessions/{id}/commands` with a unique command ID, expected revision and selected occurrence. Refresh state after a lost acknowledgement. Never automatically resend a step. Commands and reads require the original team editor and edit lease. Losing the lease prevents further evaluation.

The debugger uses the organization namespace and a dedicated task queue derived by appending `-debug`. Upgrade workers before enabling the builder. Sessions have a 15-minute idle limit, one-hour lifetime, 128 KiB initial snapshot, 16 KiB command and occurrence limits, 128 occurrences and 256 commands. Sanitized workflow snapshots and test data enter Temporal history and follow namespace retention. Use synthetic inputs only.

### Nested debug paths

Step into follows a child, branch or iteration. Step over pauses at an inner breakpoint. Continue
can settle multiple parallel branches. Each occurrence is recorded separately. Use a simulated
event for an approval, callback, signal or pause, and advance simulated time for a wait. These
commands target only the selected debug session. They never post a production signal or review.
Foreach is inspected sequentially. Unsupported control paths and continue-on-error loops or
parallel branches stop with a diagnostic.

### Review a publication

Publish checks the saved draft, including child dependencies. The editor submits the reviewed
fingerprint in `X-Runloom-Check-Fingerprint`. A changed graph or stale report returns 409.
Repeat Check after correcting an error. The server repeats the check for every publication
caller, including MCP. Worker checks run before write reservations. The server compares the
graph again under reservation before publishing any child. After a storage interruption, retry
to reuse any published versions. A set of individual writes cannot be rolled back as a unit.

Helm `debugger.publishPolicy` defaults to `advisory` during rollout. Clients without a reviewed
fingerprint retain existing validation and receive `X-Runloom-Check-Status`. Studio blocks confirmed
errors. After all workers and API replicas are upgraded, set `required` to also reject missing
or unverified checks for every client. The equivalent service setting is
`RUNLOOM_DEBUG_PUBLISH_POLICY`. Saved test suites are unavailable until a suite runner is installed.
Debugging a node with a mock cannot satisfy a mandatory publication check.

### Live debugger access and recovery

Dry run is the default. Use synthetic samples. Temporal retains debug histories according to the
namespace policy. Treat sample data as retained even after closing the dock. Stop cancels further
stepping. It cannot undo a request accepted by another system.

1. Upgrade all workers, the Workflows API and Studio before opting in. Set Helm
   `debugger.liveHTTP: true` or configure `RUNLOOM_DEBUG_LIVE_HTTP=true` on the Workflows API
   and worker. Workers need an authenticated route to the Workflows service to recheck team
   administration. Unavailable authorization blocks delivery. To disable, turn off the setting
   on workers and API. Reconcile unresolved actions before retiring the debug queue.
2. As a team admin with the edit lock, explicitly choose Hybrid or Live. Hybrid allows synthetic
   responses alongside real calls. Start, Step, Continue, checks and publication never authorize
   real effects. Review and confirm a single request. Consent lasts 30 seconds and applies only
   to one session, revision and first attempt. Only top-level literal HTTPS requests with a
   single attempt are eligible. Queries, custom headers, credentials, interpolation, private
   destinations and other integrations are excluded. Response bodies are masked. A real write
   can change data or incur charges.
3. If delivery is uncertain, verify the outcome at the destination. A durable marker blocks
   live sends for that workflow across sessions. After two minutes an admin can use
   **Reconcile request** and confirm that the outcome was checked. This clears the reviewed
   marker without sending anything. If disconnected, reopen the workflow in Hybrid mode and
   inspect Output. Start a fresh session after reconciliation. Never assume a timeout means
   the provider rejected the request.

The editor sends `authorize` with the exact method, URL and confirmation. The server supplies the
bound authorization to the worker. The `reconcile` command takes the opaque pending marker ID.
Stale or premature reconciliation returns 409. A team variable change invalidates further steps.
Session state is private to the creator and requires the same edit lease. A worker processes
at most eight evaluation activities concurrently. Session input is bounded to 128 KiB and a
result to 16 KiB. Sessions expire after 15 minutes idle or an hour total.
