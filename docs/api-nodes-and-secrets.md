# External API calls, workflow secrets and completion

## Builder

1. Add an **External API** node. Choose GET, POST, PUT, PATCH, DELETE, HEAD or OPTIONS, enter a public HTTPS URL or an [approved private URL variable](#private-https-url-variables), and set a timeout (1–900 seconds, default 30). The step’s `timeout_seconds` covers a single attempt, including the wait for response headers and reading the body. For example, a service that begins responding after 45 seconds can succeed with a 60-second budget if the whole attempt finishes in time. Each retry gets a fresh budget. Connecting and negotiating TLS each have a separate 10-second limit within that budget.
2. For authentication, team editors and admins open **Management → Secrets and variables**. Both can create a secret with a new name. Values are write-only. Only admins can replace a saved value or delete an unused secret. Every editor in the team can use these credentials through a workflow with any supported public HTTPS destination, so only grant editor access to trusted authors.
3. Enter the secret's name in the node's **Authorization secret name** field. A new header sends `Bearer <secret>`. An existing header keeps its prefix (for example `Basic `, or none), and the hint under the field shows the scheme it sends. For an API-key header or Basic authentication, use the request configuration shown below. For Basic, store the provider-required base64 username/password string as the secret. To choose a secret at run time, enter an expression such as `${input.api_secret}`. Under **Allowed secrets for Authorization**, select or type 1–16 team secret names. Each additional dynamic header in **Request configuration (JSON)** has its own list. In JSON, set `secret` to a single `${...}` expression alongside an explicit `"allowed_secrets": ["secret-a", "secret-b"]` list. Values outside that list fail before reaching the vault. Every listed secret stays protected from deletion and included in release exports. A saved, imported or test-run workflow that repeats a property name (two `allowed_secrets` or two `secret_headers`) or changes its case (`ALLOWED_SECRETS`, `HTTP`) is rejected, so the published allowlist is always the one in the reviewed JSON. Values never belong in workflow JSON, URLs, ordinary headers, input or request bodies.
4. Use `${input.order_id}` or `${steps.previous.output.body.id}` in URL paths/query values and the JSON body. Use a fixed HTTPS origin or start the URL with a team variable, for example `${env.ORDERS_API_URL}/orders/${input.order_id}`. The same destination checks apply. Credentials are resolved by team and secret name. URL substitutions are literal, not automatically URL-encoded; supply encoded values where needed. Ordinary header values accept string expressions. For example, set `Idempotency-Key` to `${input.event_id}` to send the same identifier on each attempt.
5. Read `${steps.call-api.output.status_code}` and `${steps.call-api.output.body}` in later steps. By default, only 2xx responses succeed. Add `"handled_statuses": [409]` to the HTTP configuration to read a conflict response as normal output and branch on `${steps.call-api.output.body.details.reason}`. Listed 4xx or 5xx responses skip automatic retries and use the same size limit and redaction as successful responses. Non-JSON bodies, oversized responses and redirects fail. HEAD and empty responses produce a null body. Response headers are excluded by default.
6. Under **Response headers**, enter up to 16 permitted names. Runloom Studio previews the lowercase output path for each header. For example, set `"response_headers": ["X-Message-Id", "Link"]` in JSON and read `${steps.call-api.output.headers.x-message-id}`. Runloom masks raw and encoded secret values, URL user information, and credential or session parameters in header values. This includes quoted and unquoted `Link` parameters such as `anchor`, parameters with a credential name, path parameters such as `;jsessionid=…` and relative URLs such as `/jobs/1?access_token=…`. The 8 KiB limit per header applies after masking.
7. Under **Visible response keys**, enter up to 16 safe keys such as `page_tokens`. Matching ignores letter case and applies inside nested objects and arrays. In JSON, set `"unredacted_keys": ["page_tokens"]` to preserve safe pagination or usage fields for downstream steps while still scrubbing resolved secret values. Other fields keep their usual masking. Inside a kept value, credential-like and unlisted token keys stay masked. Keys that name a credential are rejected in any spelling, including keys written without word breaks such as `DATABASEPASSWORD` or `AWSSECRETKEY`.
8. Each field updates **Request configuration (JSON)**. Use **Remove** to delete an entry. If the JSON is unfinished, correct it before editing the fields again. Resolve duplicate, prohibited or excess entries before testing or publishing.

```json
{
  "id": "call-api",
  "type": "http",
  "http": {
    "url": "https://api.example.com/orders",
    "method": "POST",
    "headers": { "Accept": "application/json" },
    "secret_headers": { "X-API-Key": { "secret": "billing-api" } },
    "body": { "order_id": "${input.order_id}" }
  },
  "timeout_seconds": 30,
  "retry": { "maximum_attempts": 1 }
}
```

The activity defaults to one attempt, including an empty retry configuration. Opt into retries only when the provider supports an appropriate idempotency contract. Temporal durability is not exactly-once external side effects; even a canceled/timed-out call may already have changed the provider. Connection errors, 429 and 5xx can retry when enabled; other HTTP failures are non-retryable. Use separate nodes or a registered integration activity for OAuth token acquisition, multipart uploads, streaming, dynamic header authentication or other advanced protocols.

## Automatic completion and End

Without an End node, a workflow completes successfully after its last step, once all waits, subworkflows and parallel branches have finished. There is no implicit time limit that skips pending waits; configure their existing timeout behavior when needed.

An **End workflow** node explicitly completes the current workflow successfully, with its `with` object as the final result (empty object if omitted), instead of evaluating the definition-level output. Its completion message appears in step history. Inside a decision branch, End also skips subsequent outer steps. Ending a child returns to the waiting parent; it does not end the parent. End must be last in its own sequence. End anywhere inside a parallel branch is rejected: put it after the parallel join. This avoids ambiguous cancellation of in-flight sibling calls.

```json
{ "id": "done", "type": "end", "message": "Workflow will end now", "with": { "receipt": "${steps.call-api.output.body.id}" } }
```

See [the sample definition](../examples/external-api.json). It needs a team-provisioned `billing-api` secret and a real trusted destination replacing the example host before execution.

## Deleting team variables and secrets

Studio checks the current draft and every published version of each workflow in the selected team. If one uses the variable or secret, deletion returns HTTP 409 with the workflow ID and version (0 for a draft). Remove a draft-only reference and save the draft before retrying. Publishing a newer version preserves the references in older published versions. To rotate a credential, replace its value under the same name.

A reference to `${env.SETTINGS.url}` protects `SETTINGS`. A reference to `${env}` uses every variable in the team and protects them all. Secret references include HTTP secret headers and integration credentials, including inside branches and signal handlers.

## Operator setup

Secrets are encrypted with AES-256-GCM in the existing access directory (PostgreSQL, MongoDB or single-API filesystem mode). Authenticated encryption binds each value to its team and name. API and worker must receive the same persistent 32-byte binary key through `RUNLOOM_SECRETS_KEY_FILE`. Local Helm installs and `make local-up` / `make fresh-up` provision and reuse a key automatically. Other native/Compose deployments require explicit key configuration. Without it, unauthenticated external calls remain available but saving or using credentials fails closed.

For automatic local setup, run `make local-up` (Compose) or `make k8s-up` (Kubernetes). To create/reuse only the local file without starting services, run `make setup-workflow-key` without a path. See [local key lifecycle and overrides](local-development.md#commands).

For an explicitly managed key file, create a private parent directory outside the repository, then run:

```sh
export RUNLOOM_SECRETS_KEY_PATH=/absolute/private/workflow-encryption-key
make setup-workflow-key
make docker-config-secrets
make docker-up-secrets
```

The key-generation command creates a new `0600` file and never prints the value or overwrites an existing file. Back it up separately from the database. Do not regenerate it on restarts or change it without a re-encryption migration; existing ciphertext will become unreadable. For provider-managed keys, see [Helm rotation](helm-values.md#rotate-a-provider-managed-workflow-key). Credential value rotation is supported by saving a replacement under the same name; future activity attempts read the latest value, not a workflow-version-pinned value.

Compose mounts the key only into API and worker. Ensure container UID 65532 can read it without making it world-readable. For native development, set `RUNLOOM_SECRETS_KEY_FILE` to this file in both processes. To enable both consumer provisioning and workflow secrets, preserve both overlays:

```sh
make sync-docs-contracts && \
docker compose --project-directory . -f compose/compose.yaml -f compose/compose.consumer.yaml -f compose/compose.secrets.yaml up --build --detach --wait
```

The above also requires the provisioner file path from [consumer setup](consumer-api.md). For hosted Helm deployments, provision an existing Kubernetes Secret with the raw 32-byte key through your secret-management process, then set `workflowSecrets.existingSecret` and optionally `workflowSecrets.secretKey` (default `encryption-key`). The chart mounts it read-only into API and worker, never the UI.

Alternatively, configure `workflowSecrets.externalSecret` to have External Secrets Operator populate the mounted Kubernetes Secret from a preconfigured provider store. See [chart configuration and migration precautions](../charts/runloom/README.md#external-secrets-operator). This is optional and requires ESO installed separately; the application itself never fetches provider secrets.

Docker Compose uses `compose/compose.secrets.yaml` with a host file supplied through `RUNLOOM_SECRETS_KEY_PATH`. A host-side secret-manager agent may provision that file as well; provide the original raw 32-byte key, not base64 text. Compose does not run ESO or retrieve cloud secrets. Keep the same file path and contents across restarts. Do not add the key value to `.env`, Docker build arguments, images or workflow JSON. `make docker-config-secrets` validates the overlay without starting containers; `make docker-up-secrets` starts it. If using a custom Compose project/environment, pass the same files, project name and environment options with the secrets overlay to avoid starting a second stack.

Local Helm development releases create `<release-fullname>-workflow-key` on first install, reuse it via cluster lookup on upgrades, and retain it on Helm uninstall. Workflows and worker share its read-only mount and require a working vault in their readiness checks. If a connected upgrade finds an existing Workflows Deployment but no original key Secret, it fails rather than silently replacing the key. An explicit `workflowSecrets.existingSecret` always takes precedence. Back up the key separately; deleting the namespace/cluster loses it. Do not apply offline-rendered development manifests over an existing key: offline rendering cannot look up the installed value. Hosted deployments never auto-generate a key.

Existing origin-bound records remain decryptable using their legacy encryption metadata, but their origin no longer restricts usage. Saving a replacement removes the legacy metadata. Deploy the updated API and workers together before using origin-free secrets; older workers cannot resolve new records.

## Security boundaries

1. Team members can list names and update timestamps through the API. Editors and admins can create secrets. Replacing or deleting a secret requires effective team admin access. No endpoint returns plaintext or ciphertext. Consumer credentials cannot access these management endpoints. Save/delete audits contain identity and secret name, never value.
2. HTTP and secret I/O happen only inside `runloom.internal.http`. Definitions cannot invoke internal activities directly. Temporal activity inputs contain secret references, not stored values. Published definitions remain immutable; existing node paths do not add new replay commands.
3. External API calls require HTTPS on port 443. Runloom checks every DNS answer and connects directly to the checked address. Public addresses are required unless an operator has listed the exact hostname and a team admin has configured authentication. Redirects and environment proxy discovery are disabled.
4. Requests and responses are bounded to 256 KiB. Returned JSON redacts known credential strings, common encodings, and sensitive key names before reaching Temporal history. This is not a universal data-loss-prevention system: a trusted provider could transform/encode values in other ways, and responses can contain business or personal data. Only use trusted destinations and review returned data. A secret is not restricted to a destination; all team editors must be trusted with its use. Do not use credential/token issuance endpoints as ordinary workflow data sources.
5. Each team can save 512 named secrets by default. Database, Slack and storage connections each have their own per-team allowance. Operators can configure these and the service-account allowance using the [Helm credential limits](../charts/runloom/README.md#team-credential-limits). Filesystem deployments support one writer API process; hosted replicas should use PostgreSQL or MongoDB. Administrative database/worker access and the encryption key remain privileged. TLS is required for hosted Studio/API traffic; proxies/APM must not record secret request bodies or Authorization headers.

## API and verification

`GET /api/v1/studio/orgs/{org}/teams/{team}/secrets` returns `{configured, items:[{name, updated_at}], usage:{used, limit}}`. `PUT .../secrets/{name}` accepts `{value}` and returns only `{saved:true}`. `DELETE .../secrets/{name}` removes an unused entry. Names start with a lowercase letter and contain up to 64 lowercase letters, digits or hyphens. Values are 1–8192 bytes, without CR, LF or NUL (they are injected into HTTP headers). Existing Studio bearer authentication is required. Responses are `Cache-Control: no-store`.

Studio highlights invalid fields and shows an inline explanation as you edit. Spaces, including leading/trailing spaces, are not allowed in secret names; use a hyphen instead. Spaces in secret values are allowed and preserved exactly. Fixing an invalid field clears its error; a successful save clears the value and resets validation feedback. Invalid forms never submit a save request.

Run `make test-go-race check-go helm-lint build-ui`. `make test-ui-api-nodes` uses synthetic credentials and mocked API responses against the development server; it requires Playwright and the same `RUNLOOM_UI_URL`, `RUNLOOM_PLAYWRIGHT_MODULE` and `RUNLOOM_CHROME` options as the other [UI checks](../studio/README.md). These checks do not call real third-party services or provision real secrets.

For browser save/replace/delete checks against the real Go vault, start the three Studio development apps, then run this opt-in fixture from `server/workflows/` in another terminal:

```sh
RUNLOOM_PROMPT_BROWSER=1 RUNLOOM_SECRETS_BROWSER=1 RUNLOOM_DASHBOARD_BROWSER=1 go test ./internal/api -run '^TestPromptBrowserAPI$' -count=1 -v
```

Once it reports ready on `127.0.0.1:17290`, run `make test-ui-secrets` at the repository root with the browser options above. This uses temporary file storage, a synthetic encryption key and test authentication. It verifies the value-only contract, save-error recovery without echoing credentials, replacement/deletion and team permissions. It does not use the local cluster or execute Temporal workflows. The fixture exits after the browser finishes (or times out after three minutes).

## Private HTTPS URL variables

The worker blocks calls to this installation’s [reserved Runloom hosts and addresses](helm-values.md#private-https-destinations), including public ones. This applies to every path, even when the hostname is allowed and the variable has valid credentials. Existing workflow definitions receive this check on their next request after the worker upgrade.

1. Ask your operator to configure the [private HTTPS hosts](helm-values.md#private-https-destinations) for this installation. The default is public addresses only.
2. In **Secrets and variables → Secrets**, save the receiver's bearer token or API key as a team secret. Enter the raw credential without the `Bearer ` prefix or surrounding whitespace.
3. As a team admin, open **Variables**, add or edit `ORDERS_API_URL` and enter `https://orders.internal.example`. Studio checks the hostname against the installation settings. For a private destination choose **Authentication** and **Team secret**. Save the variable. Its value remains the URL. Only the secret reference is stored with its settings.
4. In the External API node, set the URL to `${env.ORDERS_API_URL}/orders/${input.order_id}`. The worker adds `Authorization: Bearer …` or `X-API-Key` when it sends the request. Leave those headers and the node's OAuth connection unset. A literal private URL, a copied input value or a nested object cannot supply this authorization.
5. Test with a safe endpoint. A test sends a real request. Runloom blocks missing credentials and host mismatches, and treats HTTP 401 and 403 as failures even when listed in `handled_statuses`. The receiver must reject missing and invalid tokens itself. A successful request alone cannot demonstrate this.

The worker reads the team's current credential reference and checks that the saved hostname still matches the run's URL. Rotating the secret affects subsequent requests. Removing the hostname or changing the URL can block pending runs. Webhooks configure [their own authentication](outgoing-webhooks.md#test-a-private-receiver).

## OAuth 2.0 connections

A team admin can authorize a confidential OAuth client for External API nodes. Editors can use the connection for any path on its approved API origin, including during draft tests. Choose the minimum scopes needed. Use a dedicated client per team. A real test can issue a token, change external data or incur charges.

1. Register a client at the provider. Choose **Authorization code + PKCE** for delegated user access, or **Client credentials** for a machine account. Authorization code requires Proof Key for Code Exchange (PKCE) with S256. Both grants require HTTP Basic client authentication at the token endpoint. The provider must return a Bearer access token and a numeric `expires_in` in seconds.
2. In Runloom Studio open **Connections → Add connection → OAuth 2.0**. Enter the client ID, secret, token endpoint, scopes and allowed API origin such as `https://api.example.com`. Use a lowercase HTTPS origin without a path, port or trailing slash. Endpoint URLs must use HTTPS without a query or fragment. Token calls use public destinations and do not follow redirects.
3. For authorization code, enter the authorization URL and register the exact redirect URL shown in Studio, for example `https://studio.example.com/oauth-callback.html`. Save, select the key action on the row and click **Continue to provider**. Keep the original tab open and finish within ten minutes. Request the provider's offline access scope if needed for a refresh token. For client credentials, saving requests a token directly.
4. Select the **OAuth connection** on an External API node and enter a destination on the approved origin. Clear any Authorization secret first. The worker supplies the Bearer header. Never put an access token in the definition. Testing the connection checks token availability. Testing the node calls the real API.

The vault encrypts client secrets, pending authorization state and provider tokens. Worker requests reuse an unexpired token and renew it on demand shortly before expiry. A shared lease serializes renewal across workers. After HTTP 401 the worker invalidates that token without immediately resending the request. Separate node retry settings still apply. When refresh fails with an invalid grant or no refresh token is available after expiry, use the key action to reconnect. For a rejected client secret, edit and save the credential.

Saving an OAuth connection clears its token session. Create a new connection to change endpoints, client ID or scopes. Disabling or deleting prevents new uses. To revoke permissions at the provider, revoke the grant there as well.

Example request configuration for an External API node.

```json
{"method":"GET","url":"https://api.example.com/orders","oauth_connection":"orders"}
```
