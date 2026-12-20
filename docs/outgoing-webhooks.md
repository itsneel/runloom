# Outgoing webhooks

Use a webhook to notify another system when a published workflow progresses. Delivery runs independently. If a workflow must use the HTTP response to choose its next step, use an [External API node](api-nodes-and-secrets.md). An [inbound trigger](json-contract.md) starts a workflow.

## Connect a receiver

1. In Runloom Studio, select the team, open **Secrets & access → Webhooks** and choose **Add webhook**. Give the destination a name and an HTTPS URL. Teams can reuse one destination across projects. For example, 1,000 workflows using 100 shared destinations need 100 signing keys when signing is enabled.
2. Select the authentication required by the receiver. Supported options include none, bearer token, basic authentication, API key, custom headers and OAuth 2.0 client credentials. Use team secret references for credentials. Keep sensitive values out of URLs, plain headers and workflow definitions. Under **Additional headers**, enter a name and value per row. Under **Secret headers**, select the team secret for each name. Each header name must be unique, including authentication headers. For a private HTTPS hostname, a team admin can check **Allow private network access for this hostname**. Changing the URL clears the checkbox. If the URL starts with a [team URL variable](api-nodes-and-secrets.md#private-https-url-variables), manage private access on that variable instead. The worker rechecks the destination before connecting and does not follow redirects.
3. Leave **Sign with HMAC-SHA256** enabled. New destinations sign **Event ID + timestamp + body** and send a **Hex** digest in `Webhook-Signature` with the prefix `sha256=`. If the receiver needs a different format, edit the signed content, encoding, header or prefix and check the example. Copy the generated signing key once to the receiver's secret store. An administrator can rotate it if lost. Rotation takes effect immediately for configurable formats. Pause deliveries while updating your receiver. Existing Standard Webhooks destinations retain their default 24-hour overlap and send both signatures during rotation. Revoking a key disables the destination and removes both keys.
4. **Send test event** makes a real request with synthetic data and event type `webhook.test`. Check the reported HTTP status before continuing.
5. Open a workflow and choose **Webhooks → Add subscription**. Runloom Studio enters edit mode and loads the latest draft if you have editing access. If another editor holds the lock, wait for them to finish. Select the destination and events. **Everything** selects every event type, but a run emits only the events it encounters. Set the scope and optional data, leave **Enabled** checked and choose **Save**. Save the draft and publish it for production runs. Previously published versions keep their original subscriptions. After importing or duplicating a workflow, verify the destination and enable the subscription again.
6. To try the [greeting example](../examples/outgoing-webhook.json), replace the disabled placeholder with your destination, enable it, publish and start a run with `{"name":"Asha"}`. Expect a scheduling event for `greeting` and a completion event. They may arrive out of order.

A destination is live team configuration. Updating it affects all subscribers. Restrict edits to trusted administrators. A queued request fails if its resolved recipient or token URL changes after preparation. Suspending a destination holds deliveries until resume or expiry. Deletion is blocked while a draft, published version or active delivery references it.

## Check delivery and retry settings

In the subscription, expand **Delivery and retries**. With **Use default delivery and retry settings** checked, Runloom Studio shows the selected destination’s total attempts, request timeout, delivery window and whether HTTP 409 responses are retried. The values include installation defaults and limits. Switching destinations updates the preview. New deliveries use the settings in effect when the worker prepares them.

Clear the checkbox to set a custom attempt count, timeout or delivery window for this subscription. Once you enter an override, blank fields use installation defaults and the destination’s HTTP 409 retry setting no longer applies. Recheck the box to inherit the destination’s full policy.

## Send events from a draft

1. In **Webhooks**, open a subscription, select **Send events during draft runs** and choose **Save**. The option is off by default for each subscription. It sends real requests with the selected data. Use a test receiver if the destination can trigger external actions.
2. Choose **Test workflow** or **Test child workflow**. Studio uses the draft snapshot even when a published version exists. Save a new workflow once before testing. The same option applies to authorized consumer API runs of saved version 0. No publication or Developer mode is required for an HTTPS destination.
3. Open **Run history**, select the run and choose **Webhooks**. For a successful single End node with **Everything** selected and no filters, expect `run.started`, `node.scheduled`, `node.started`, `node.completed` and `run.completed`. Delivery order can vary. The worker discovers final events during reconciliation, every 60 seconds by default. Choose **Refresh** after that interval.
4. Clear the option and save to stop delivery on future draft tests. Running executions retain their snapshot. Standard payloads identify a draft test with `execution.is_test` set to `true`. For a custom body, map `${run.is_test}` explicitly.

Select **Send test event** in the workflow designer or on the **Webhooks** page. Check the destination name in the confirmation dialog. **Cancel** or Escape closes the dialog without sending anything. Confirming sends a real request with sample data from the workflow service and can trigger actions at the destination. Real runs use the delivery worker. If the test succeeds but the run has no deliveries, confirm the run version, subscription, filters and destination status. For published runs, check the exact version that ran. If those settings match, verify that a worker polls the configured webhook task queue in the same Temporal namespace and can reach the receiver. If only final events are missing, check the team's reconciliation schedule.

## Test a receiver in Developer mode

Use an isolated test installation with synthetic data. An operator can enable Developer mode for the whole installation in [Helm values](../charts/runloom/values.yaml). The default is off. This exception covers outgoing webhooks and External API nodes. HTTP traffic is unencrypted. Keep signing enabled and use **None** for authentication. Secret headers and OAuth token endpoints require HTTPS.

```yaml
global:
  developerMode: true
  developerHttpAddresses: ["192.168.1.25:8181"]
```

1. If the workflow service, worker and receiver share one network namespace, omit the address list. Start this example receiver with Node.js and use `http://localhost:8181/events`. The command logs only the request method and path and returns HTTP 204.

   ```sh
   node -e 'require("node:http").createServer((req,res)=>{console.log(req.method,req.url);req.resume();res.writeHead(204).end()}).listen(8181,"127.0.0.1")'
   ```

2. In Kubernetes, `localhost` points to the sending pod. Use a receiver listening on a private address reachable from both the workflow service and worker. Replace the example address in the list and in `http://192.168.1.25:8181/events` with that receiver's exact IP and port. Developer mode requires an explicit port and rejects public HTTP destinations.
3. Save the destination and choose **Send test event**. Expect HTTP 204 from the example receiver. This checks the workflow service. Verify the worker separately by running a published subscription and checking delivery history for that run.
4. Restore HTTPS destinations before setting `global.developerMode` back to `false`. Apply the updated configuration to both services. Subsequent HTTP attempts will be rejected.

## Event catalog

| Events | Meaning |
| --- | --- |
| `run.started` | A published execution started. |
| `run.paused`, `run.resumed` | A pause step began waiting or resumed. |
| `run.completed`, `run.failed`, `run.cancelled`, `run.terminated`, `run.timed_out` | Temporal recorded a final outcome. These events arrive after reconciliation. |
| `node.scheduled` | The interpreter selected the next node. Previous nodes are included when known. |
| `node.started` | Execution of that node began. |
| `node.completed` | The node succeeded. A known next sibling may appear in `next_nodes`. |
| `node.failed` | A node failed. A handled failure can still lead to a successful run. |
| `signal.received` | A named signal was consumed. |
| `signal.handler_completed`, `signal.handler_failed` | An independent signal handler finished or failed. |
| `callback.waiting`, `callback.received` | A callback gate opened or accepted input. |
| `child.completed`, `child.failed` | A parent observed a child result. |

Use `node.scheduled` for the next actual node, especially for conditions, parallel branches and repeated steps. Never infer completion from a missing next node. Review-specific events are excluded.

`self` covers this workflow, `children` also includes its direct children, and `tree` includes all descendants. Independently configured child subscriptions still apply. Filters support node IDs, node types, signal names, sources, tags and error types. All specified categories must match. Within a category any listed value matches, except tags where every selected tag must be present. A node filter excludes run-level events.

## Failed runs

A standard `run.failed` event includes `data.failure` with `error_code`, a catalog `message` and the definition `step_id` when known. These match the [consumer failure summary](consumer-api.md#understand-a-failed-run). Existing error type filters still match `WorkflowFailure`. A handled `node.failed` event can occur without a failed run.

For a custom payload, subscribe to `run.failed` alone and map the object as `{"problem":"${event.data.failure}"}`. Mapping the entire object also works when the step ID is unavailable. Custom payloads keep their configured shape.

## Payload and identity

This synthetic example shows the standard envelope with shortened identifiers.

```json
{
  "schema_version": "1.0",
  "event_id": "evt_example",
  "event_type": "node.scheduled",
  "occurred_at": "2026-12-15T09:10:00Z",
  "sequence": 2,
  "team_id": "finance",
  "organization_id": "example",
  "project_id": "billing",
  "workflow": {"definition_id":"outgoing-webhook","version":1,"kind":"main","name":"Greeting with progress notifications"},
  "execution": {
    "workflow_id":"finance-manual-example",
    "root_workflow_id":"finance-manual-example",
    "parent_workflow_id":"",
    "run_id":"11111111-1111-4111-8111-111111111111",
    "status":"running","trigger":"manual","schedule_id":"","is_test":false
  },
  "data": {
    "node":{"id":"greeting","name":"","type":"activity","execution_id":"11111111-1111-4111-8111-111111111111-2"},
    "context":{"scope":"","iteration":null},
    "previous_nodes":[]
  }
}
```

Sequence numbers are per execution and can have gaps. Workflow ID identifies the business execution chain. Run ID identifies one Temporal execution. Event ID identifies one occurrence. Each subscription receives its own delivery ID. Retries and manual replay retain the event and wire delivery IDs. History assigns a separate record to a replay.

The standard payload omits business inputs and outputs by default. Available opt-ins are `workflow_input`, `workflow_output`, `node_input`, `node_output`, `tags`, `actor`, `files`, `callback_payload` and `signal_payload`. Availability depends on the event. The files option includes callback file metadata. Inspect each selected field for private business data before enabling delivery. Credential-key masking cannot identify sensitive free text.

A custom body replaces the envelope. This example includes the event ID and the run ID.

```json
{"notification":"${event.id}","kind":"${event.type}","execution":"${run.run_id}"}
```

The [workflow schema](../spec/workflow.schema.json) describes mapping and filter options. A missing mapping or oversized payload fails the delivery independently of the workflow.

## Verify each request

Use the [Go helper](../sdk/go-webhooks/verify.go) or [Node.js helper](../sdk/node-webhooks/verify.mjs) with the unmodified request bytes. Select the verifier that matches the destination. Never retry verification with a weaker format after a failure.

### New destinations

1. For the default format use `VerifyRunloom` in Go or `verifyRunloom` in Node.js. Read exactly one `Webhook-Id`, `Webhook-Timestamp` and `Webhook-Signature`. Reject timestamps more than five minutes from the receiver's clock.
2. Use the complete displayed key as UTF-8 text, including `whsec_`. Compute HMAC-SHA256 over the selected content below. Use literal periods as separators and the timestamp in decimal Unix seconds. Preserve whitespace, field order and all original body bytes.
3. Encode the digest as lowercase Hex or padded Base64. Prepend the selected prefix exactly once and compare the expected and received header values in constant time. Defaults are `Webhook-Signature` and `sha256=`. For example the signed bytes for an event might be `evt_123.1797465600.{"amount":500}`.
4. After verification, atomically record accepted work and a signed event identifier where available. Return 2xx for duplicates already accepted. A timestamp check alone cannot prevent repeated delivery within the accepted window. Treat routing headers such as `X-Runloom-Event` and `Idempotency-Key` as unsigned.

| Signed content | Bytes before the raw body | Verified metadata |
| --- | --- | --- |
| Event ID + timestamp + body | `<Webhook-Id>.<Webhook-Timestamp>.` | Event ID and timestamp |
| Timestamp + body | `<Webhook-Timestamp>.` | Timestamp only |
| Body only | None | Neither header. Include a unique identifier in the body if needed. |

### Existing Standard Webhooks destinations

An existing destination without signing settings keeps its original format. Use `Verify` in Go or `verify` in Node.js. Remove `whsec_`, Base64-decode the remaining key, and sign the event ID, timestamp and body with period separators. Compare the `v1,` prefix and Base64 digest to each space-separated entry in `Webhook-Signature`. Changing to configurable signing switches to the full text key and ends any rotation overlap. Choosing Base64 alone does not reproduce the original format.

## Delivery and recovery

Runloom uses at-least-once attempts. A timeout can occur after the receiver commits its work. A successful delivery requires HTTP 2xx. The default is **three total attempts**, initially 30 seconds apart with exponential backoff, a 15-second request timeout and a 24-hour delivery window. Timeouts, transient connection errors, 408, 425, 429 and server errors can retry. HTTP 409 retries only when configured. HTTP 429 and 503 can supply `Retry-After`. HTTP 410 suspends the destination. A redirect, policy denial or certificate failure needs investigation.

Open **Run history**, open the run and switch from **Execution** to **Webhooks**. Select **Failed** in the status filter to isolate failures. Counts, filters and bulk actions cover only this execution. The main **Webhooks** page manages shared destinations. Inspect the status, timestamps, duration, response code and attempt history. Response bodies are discarded. Viewers can inspect metadata. Editors and administrators can inspect retained payloads, retry a waiting delivery, cancel future attempts or select terminal deliveries for bulk replay. Only administrators can change existing destinations, rotate keys, revoke, suspend, resume or delete. Editors can create and test destinations.

Replay sends real requests and can repeat downstream actions. Confirm the original outcome first. A cancelled request already in flight may still reach the receiver. Replay requires a retained payload and an active, unchanged recipient. Missing or invalid payloads require correcting the mapping and generating a new event.

## Studio API

Use a [Studio bearer token and team header](studio-api.md) with `/api/v1/studio`. Consumer credentials cannot manage destinations. The [Studio OpenAPI document](api.md#maintaining-the-studio-contract) at `/api/v1/studio/openapi.json` lists the operations.

| Method and path | Operation |
| --- | --- |
| `GET /webhook-destinations?usage=true` | List destinations, referencing workflows, events, fields and team limits. |
| `POST /webhook-destinations` | Create with `{"name":"Billing","url":"https://example.org/events"}` and securely capture the one-time key. |
| `PUT /webhook-destinations/{id}` | Replace with the current revision. Refresh after a conflict. |
| `POST /webhook-destinations/{id}/{action}` | Use `test`, `rotate`, `revoke`, `suspend` or `resume`. Test returns a delivery result. Inspect its status even on HTTP 200. |
| `DELETE /webhook-destinations/{id}` | Remove an unused destination. |
| `GET /webhook-deliveries?run_id={run_id}` | Filter by `workflow_id`, `destination_id`, `event`, `status` or `failed=true`. Page by `offset` in increments of 25. Use `id` to inspect one record. |
| `POST /webhook-deliveries?run_id={run_id}` | Send `{"action":"replay","ids":["del_example"],"request_id":"22222222-2222-4222-8222-222222222222"}`. Actions also include `retry` and `cancel`. |

For destination creation, omitting `signing` selects `{"content":"id_timestamp_body","encoding":"hex","header":"Webhook-Signature","prefix":"sha256="}`. On update, omission preserves the existing format. Other content choices are `timestamp_body` and `body`. Set `encoding` to `base64` for Base64, and use an empty prefix for a bare digest. The signature header must be distinct from authentication, additional, secret and reserved headers. The `unsigned` setting is separate and subject to operator policy.

Both delivery routes require exactly one `run_id` query parameter. Use the selected execution’s `temporal_run_id` from Studio run history. A missing run ID returns 422. A delivery belonging to another execution returns 404 on inspection and `unavailable` in control results. Control requests accept 1–100 IDs. Check each result in the HTTP 200 response. Accepted means queued. Reuse the same request UUID when retrying a replay after losing the response. Recheck destination state before repeating a create or rotate. Errors use `{"detail":"…" }`. Expect 401 or 403 for access failures, 404 for missing resources, 409 for conflicts, 422 for invalid data and 5xx for service failures.

## Operator settings

Deploy compatible workers first, then the workflow service and Studio. Finish the upgrade before creating or switching signing formats. Older senders ignore the signing settings and use Standard Webhooks. Pause configurable destinations before rolling back to those senders. Configure the same team vault key and Temporal namespace for both services. Keep the business and delivery task queues distinct. Existing definitions need no migration. Stop new subscriptions and drain deliveries before rolling back to workers that do not recognize this workflow type.

The [Helm values](../charts/runloom/values.yaml) expose `webhooks.enabled`, `limits`, `worker`, `delivery`, `signing`, `reconciliation` and `retention` under `webhooks`. By default the existing worker runs a second poller for `runloom-webhook-delivery`. Set `webhooks.worker.dedicated=true` for two separate delivery replicas using the worker image. Outside Kubernetes use the same flat JSON settings in `RUNLOOM_WEBHOOK_OPTIONS` on the workflow service and worker. Use `--webhooks-only` and `--business-only` only when running separate pools.

Defaults allow 512 destinations per team, 20 subscriptions per definition and 65,536 bytes per payload. Set `webhooks.signing.required=true` to disallow unsigned requests. The default reconciliation interval is 60 seconds. The workflow service needs Temporal schedule creation permissions. Workers need visibility, search attributes, history access and outbound HTTPS. Keep Temporal history available through any reconciliation outage. Inspect `RunloomWebhookReconciliation` and `RunloomWebhookDelivery` in Temporal for stalled processing. If changing the queue or interval, check existing team schedules before retiring old pollers.

Terminal records are pruned during reconciliation after 30 days by default. Retained request data is encrypted in the delivery store and pruned after seven days. Temporal history has its own protection and retention. Restrict access accordingly. Record pruning runs periodically and does not delete the receiver's copies.
