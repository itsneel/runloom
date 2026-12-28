# Platform administration

Platform administration is separate from organization and team membership. Keycloak authenticates users and can designate the first platform administrator. Runloom Auth stores and enforces platform assignments.

## Roles and boundaries

| Role | Allowed operations |
| --- | --- |
| Platform admin | View health and organization metadata, provision organizations, delete organizations when enabled, configure creation policy, manage platform roles, read platform audit and system workflow history |
| Platform staff | Read service status and organization metadata only |
| Organization/team owner or admin | No platform access unless separately assigned |

Organization metadata includes ID, name, parent ID, counts of teams, members and children, and the effective child limit for each parent. Neither platform role grants access to customer workflow definitions, prompts, chats, secrets or run payloads. Existing tenant memberships still apply independently. There is no impersonation or database editor. Service accounts cannot use platform APIs.

## Separate Angular application

`studio/projects/platform-admin` is an independent Angular/Webpack application with its own package/lockfile, tests, build, distribution and Dockerfile. The host loads it through runtime federation, using the existing versioned session library. Platform features are not compiled into the host or Management app.

Open `/platform` or the Platform console navigation button. Canonical pages are `/platform/health`, `/platform/system-workflows`, `/platform/organizations`, `/platform/staff` and `/platform/audit`. Unauthorized direct links show an access-restricted page, while APIs independently return 403. The console does not require selecting an organization/team and does not mount Lumi.

Platform staff and administrators signing in from `/` or the default `/workflows` landing page go directly to `/platform/health`. Explicit deep links are preserved. Initial workspace rendering waits for the platform identity lookup to avoid briefly showing the workflow dashboard. The Platform console entry uses the same sidebar rows, collapsed icons and tooltips as Workflows and Projects.

## Organization creation

Open **Platform console → Organizations**, choose **Creation policy** and the default maximum number of children per parent, then select **Save organization policy**. Only a platform administrator can save changes. Existing organizations, memberships and per-parent overrides remain in place.

| Policy | Independent organizations | Child organizations |
| --- | --- | --- |
| Restricted (default) | Platform administrators only | Parent owners and administrators within the effective limit |
| Open | Verified Studio users without memberships or pending invitations can also create their first organization | Same as Restricted |
| Locked | Disabled, including platform provisioning | Disabled, including parents with an override |

To provision an independent organization under Restricted or Open, enter **Organization name** and **Owner email** in **Create an independent organization**, then select **Create organization**. The owner must have signed in to Studio with a verified address, have no membership or pending invitation and match exactly one account. For a new installation, the [first platform administrator](#assign-the-first-platform-administrator-in-keycloak) can enter their own verified email. Creating an organization for another person grants the administrator no membership. Ask that person to refresh Studio with the designated verified address to accept ownership. Provisioning does not send a team invitation email. Check the directory before retrying an interrupted request.

Auth enforces this policy on Studio creation requests and audits changes. Platform administrators use `GET` and `PUT /api/v1/platform/organization-settings` with `max_children` (0–10) and optional `creation_policy` (`restricted`, `open`, `locked`). Older limit-only requests preserve the stored mode. To provision a root, `POST /api/v1/platform/organizations` with `name` and `owner_email` returns HTTP 201 with the new `id`. See the [platform contract](../server/api-docs/platform-spec.mjs) and [Studio organization routes](../server/api-docs/studio/paths/organizations.json).

New and existing installations with no stored policy use Restricted without a data migration. Upgrade all Auth replicas before relying on enforcement or changing policy. Older replicas and rollback versions may allow first-organization creation and discard policy writes. Direct Keycloak administration and explicit local development bootstrap remain separate from Runloom API policy. See [organization roles and limits](authentication.md#roles-and-isolation).

## Permanently delete an organization

Deletion is off by default. An operator must set the following Helm value and upgrade the release before a platform administrator can use it.

```yaml
platformAccess:
  organizationDeletionEnabled: true
```

Upgrade with the switch off first. Complete the rollout of Auth, Workflows, Management, Platform Admin and, if installed, Assistant before enabling deletion. Earlier Auth replicas do not recognize a pending deletion. Only organizations owned by Runloom are eligible for deletion. Keep Assistant enabled during cleanup if it holds chat history. The Keycloak provisioner needs permission to remove organizations and service account clients. Workflows needs permission to describe and delete its own Temporal namespaces. Check the backups you need before proceeding.

1. Sign in as a **Platform admin** and open **Platform console → Organizations**. Complete **Verify with Keycloak** if prompted. Auth checks the signed multi-factor authentication (MFA) context and age on every deletion and retry. The default maximum age is 15 minutes. Platform staff, organization owners, team administrators and service accounts cannot perform this operation.
2. In **Organization directory**, choose the delete icon beside the target. Deleting a parent includes its children. Deleting a child leaves the parent and siblings intact.
3. **This cannot be undone.** Enter an audit reason without secrets, type the exact organization ID and select **Delete permanently**. Access is blocked before cleanup. The request includes running and paused workflows. Runloom asks Temporal to delete the owned namespace without waiting for runs to finish. Temporal completes physical removal asynchronously.
4. Refresh the directory. A pending row means cleanup has not finished. A second pass runs after one minute to remove writes that were in progress when access was blocked. If a service failed or Auth restarted, restore service access and use the delete icon again to **Retry cleanup**. Keep the Helm switch enabled until the row disappears and the platform audit records `organization.deleted`. Turning the switch off blocks new requests and retries. It does not restore data.
5. Check the affected namespaces in Temporal when verifying final erasure. Avoid downgrading during cleanup. An older Auth version may ignore pending deletions.

The operation removes organization and team memberships, invitations, team credentials, service accounts, personal MCP connections for those teams, secrets, variables, connections, workflow definitions and runs, schedules, webhooks, review data, prompts, budgets and enabled Assistant conversations. Runloom removes its managed review uploads. Shared user identities, platform roles and platform audit entries remain. External buckets, databases reached through connections, backups and exported logs have separate retention policies. No data download is created by this action.

The platform API accepts `POST /api/v1/platform/organizations/{org}/deletion` with `confirm_id` and `reason`. A 202 response means cleanup is pending. A 200 response means Runloom completed its cleanup and submitted any Temporal deletion. A 503 response can follow partial cleanup. Check the directory before retrying. See the [platform API contract](../server/auth/internal/api/platform.openapi.json).

## Setup and authentication

1. `make local-services-up SERVICES_DATABASE=mongodb` or `SERVICES_DATABASE=postgres` provisions dedicated `platform-admin@runloom.test` and `platform-staff@runloom.test` accounts. Their public local-only default passwords are `RunloomPlatformAdmin!123` and `RunloomPlatformStaff!123`. Kind setup uses the same dedicated bootstrap image. Neither account receives tenant memberships. The organization administrator and team member remain separate accounts.
2. Setup grants the dedicated platform accounts their roles once, with an atomic audit marker. Subsequent setup preserves their passwords, role changes and revocations, including when `local-admin-reset` resets passwords. The tenant account `admin@runloom.test` is an organization administrator only: local setup removes its legacy platform grant with an audit event after confirming that the dedicated platform administrator has active access. If that prerequisite is missing, setup fails without removing the legacy grant or restoring revoked dedicated access. Organization/team roles remain unchanged. Existing accounts with conflicting identity subjects cause setup to fail rather than being rebound. Public defaults are never provisioned by hosted Helm installs.
3. Administrators and restricted staff must complete multi-factor authentication (MFA) before using platform capabilities, including workflow storage. Open `/platform` and select **Verify with Keycloak**. Sign in again. On first use, register an authenticator with Keycloak and enter its one-time password. Later challenges use the registered authenticator. Return to Studio to continue ordinary work without platform permissions.
4. If a request is denied because verification expired, reload the platform page and verify again. Check whether a previous change was saved before retrying it. If the verification prompt keeps appearing, contact the operator. Follow your identity provider’s recovery policy for a lost authenticator. The standard Keycloak email reset flow can require re-enrollment of the authenticator. Protect the recovery mailbox with MFA. For operator-only recovery, configure a custom reset flow in Keycloak. Rerunning local setup preserves enrollment.

### Configure MFA before upgrading

1. Bundled Helm installations with provisioning enabled run the [Studio browser flow setup](../charts/runloom/files/platform-mfa.sh) on installation and upgrade. Local Helm setup enables provisioning in its second pass. Local Compose runs the same setup through `make local-services-up`. The script attaches the completed flow only to the Studio client. An interrupted setup can leave unbound flows. Retry the setup, verify sign-in, and review any unused flows in Keycloak. Importing the realm JSON alone does not install this flow.
2. Existing assignments and direct bootstrap mappings remain intact. Ordinary sign-in continues to challenge people who have already enrolled an authenticator. Studio asks for level 2 explicitly when the user selects **Verify with Keycloak**. A standard sign-in alone can return level 1 even after a code was entered. Keycloak requires a fresh code for the elevated session.
3. For external Keycloak, or a customized bundled browser flow, first configure [Keycloak step-up authentication](https://www.keycloak.org/docs/latest/server_admin/index.html#_step-up-flow). Require a genuine second factor and allow enrollment. Expose the achieved authentication context (`acr`) and the authentication time (`auth_time`) in signed Studio access tokens. Never hardcode the claim. Test an ordinary login, enrollment, a second sign-in and a refreshed token. Verify that a password or single sign-on cookie alone cannot produce the elevated context. Federated sign-in must satisfy the same requirements.
4. External realms remain operator-managed. On a bundled installation with a custom flow, set `platformAccess.manageBrowserFlow=false` before upgrading to preserve the binding. Local Compose accepts `RUNLOOM_LOCAL_MANAGE_BROWSER_FLOW=false` for a custom flow that issues level 2. These switches only skip provisioning. Without them, setup stops on an unrecognized browser binding.
5. Configure Helm `platformAccess.requiredACR` (default `"2"`) and `platformAccess.maxAuthAge` (default `15m`). In mounted YAML set `RUNLOOM_PLATFORM_REQUIRED_ACR` and `RUNLOOM_PLATFORM_MAX_AUTH_AGE` identically for Auth and Workflows. The legacy `RUNLOOM_PLATFORM_ALLOW_PASSWORD_ONLY` setting is ignored. Level 0 and 1 are rejected. The global Studio policy is independent and must also admit the elevated context.
6. Upgrade Auth, Workflows and the platform console together. Drain older replicas before opening platform access. The earlier versions may accept password-only access or lack verification prompts. If rollback is required, restrict platform routes until the MFA policy is restored. Keep the Keycloak enrollment records and the Runloom assignments.

### Assign the first platform administrator in Keycloak

Use this once per installation, before any platform administrator has been assigned. An existing organization administrator can hold both roles. Restrict permission to assign this Keycloak role to trusted operators. A mapped user with an eligible session can receive access as soon as Runloom Studio checks their platform identity.

1. In the Keycloak Admin Console select your Studio realm (default `runloom`). Open **Clients → runloom → Roles**. If you use a custom Studio client, select that client.
2. Find `runloom-bootstrap-platform-admin`. Fresh bundled realms include it. For [Helm-managed Keycloak](../charts/runloom/README.md#choose-bundled-or-existing-keycloak), the provisioner creates it when missing on install or upgrade, without assigning users. For external Keycloak or an existing Compose realm, choose **Create role** if it is missing, enter that exact name and save. Keep it off groups and default roles.
3. Open **Users**, select one verified Studio user and choose **Role mapping → Assign role**. Filter by client roles, select `runloom-bootstrap-platform-admin` for the Studio client and choose **Assign**. Assign it directly. Realm roles and roles inherited from groups or composites do not qualify.
4. Have that user sign in to Runloom Studio, open `/platform` directly and select **Verify with Keycloak** to complete MFA. Open **Platform → Staff & access** and verify the administrator assignment. **Platform audit** shows one `platform.admin.bootstrapped` event for the signed-in subject with the Keycloak role in the reason.
5. Remove the temporary mapping from Keycloak. The Runloom assignment persists. Use **Staff & access** for all subsequent grants and revocations. Leaving or reassigning the Keycloak role cannot restore revoked access.

During `GET /api/v1/platform/me`, Auth checks the signed Studio identity and, while bootstrap is open, the user's direct [Keycloak role mappings](https://www.keycloak.org/docs/latest/server_admin/index.html#proc-assigning-role-mappings_server_administration_guide). It uses the configured provisioner and the verified subject as the Keycloak user ID. The role itself needs no token mapper. An existing assignee or directly mapped candidate who still needs verification receives `step_up_acr` and empty permissions. Only a verified session can complete the first grant. The first grant and audit event commit together, even if two eligible users sign in concurrently. Existing administrator assignments or recorded administrator history close this path.

If the console stays hidden, check the realm, Studio client, direct assignment, verified email and recent MFA. Confirm the token subject matches the Keycloak user ID. If the lookup returns HTTP 503, check that the Auth provisioner can read user role mappings in that realm, then retry. An inaccessible or disabled administrator still counts as assigned. Recover that identity in Keycloak.

### Alternative operator setup

First sign in with a verified user so its subject exists in Auth. Build the Auth-owned setup executable with `make -C server/auth build`, then run `RUNLOOM_CONFIG_FILE=/secure/auth/config.yaml server/auth/bin/runloom-local-admin --platform-admin-subject <subject>`. This explicit operator operation requires Auth database credentials. It preserves organization access and refuses to replace an existing administrator. Do not expose this command through HTTP.

## Staff lifecycle and storage

An admin supplies an existing verified user's email, desired role and a reason in Staff & access. Empty role revokes platform access. The resulting grant is keyed by the stored identity subject, not by a token role claim. Every request rereads permissions, so revocation applies to the next request using an already issued token. An in-flight read may complete if it was authorized before revocation.

Role changes and their actor, target, previous/new roles, reason and UTC timestamp are committed atomically in the Auth identity scope. Both MongoDB and PostgreSQL use the existing normalized recordset repository and compare-and-swap transaction. Concurrent requests cannot remove all assigned platform administrators. Platform audit events are separate from organization audit events; staff cannot read them. The last-admin invariant concerns Runloom assignments, not whether a Keycloak user was disabled independently.

Existing records require no destructive migration: absent platform fields mean no access. Deploy Auth instances consistently before enabling role mutations; older Auth writers do not understand the new fields. Rollback to an older writer is not safe after platform assignments have been created. No automatic conversion of existing organization roles is performed.

## System workflows

Only a **Platform administrator** can open **Platform → System workflows**. The page lists each team's existing webhook reconciliation schedule, its frequency, last outcome and next scheduled start. A paused schedule has no upcoming start. Viewing this page cannot create, run, pause or delete a schedule.

1. Select **Run history** for a team. The first schedule is selected automatically.
2. **Start time** defaults to **Last hour**. Choose **Last 6 hours**, **Last 24 hours**, **Last 7 days** or **All retained runs** to look further back. The range applies to the start of each run, including runs still in progress. Times are in UTC. **Refresh** returns to the newest page for the chosen range.
3. Read the outcome strip from newest to oldest. It covers the displayed page. Use **Older** and **Newer** to move through the selected range. Expand a row for its execution and run IDs, timestamps and a safe failure description when available.

**Attempts** counts attempts of the reconciliation activity, including the first. **Scanned** counts closed workflow runs checked by the successful attempt. **Reconciled** counts runs for which at least one new webhook delivery was started. **Skipped** counts the rest, including duplicate deliveries and runs without subscriptions. These counters do not establish successful delivery. A dash means the detail was unavailable, including runs recorded before the worker began returning counts. History is limited by Temporal retention. Payloads, failure text and worker identities stay private.

Both read endpoints require `platform.system-workflows.read`. Restricted staff, organization and team roles alone cannot read them. The list endpoint `GET /api/v1/platform/system-workflows?offset=0` checks 20 teams per page, including teams without schedules. Advance by `limit` until reaching `total_teams`. The `unavailable` count indicates incomplete results. Retry with **Refresh**.

Use the returned `team_id` with `GET /api/v1/platform/system-workflows/{team}/runs?window=1h`. Valid windows are `1h` (default), `6h`, `24h`, `7d` and `all`. Each request returns up to 20 runs in descending start time. Pass `next_before` unchanged as the URL-encoded `before` parameter for older results. A missing cursor ends the list. A missing team or schedule returns HTTP 404. Invalid ranges, offsets and cursors return HTTP 400.

## Health and API contract

The console checks Auth's identity database and the configured Workflows, Worker, Management and Lumi readiness endpoints. Gateway is checked for process responsiveness to avoid using aggregate dependency status as a substitute for per-service results. Targets are fixed by operator configuration, never supplied by the browser. Upstream response bodies, URLs and secrets are not exposed. Missing configuration is reported as unknown; failed readiness is degraded; a transport failure is unavailable. Checks time out after three seconds and run concurrently. Health checks do not establish LLM provider availability or complete workflow correctness.

The health page refreshes every 30 seconds while visible. It remains dependent on Runloom's gateway and identity services and is not an independent outage monitor. A separate external status system remains future work.

Platform OpenAPI: `/api/v1/platform/openapi.json`. Interactive reference: `/api/docs/platform/`. Auth owns `/api/v1/platform/me`, `/organizations`, `/health`, `/staff` (GET/PUT) and `/audit`. Organization, staff and audit lists use `limit` (1–100, default 50) and `offset`; they return `items`, `total`, `offset`, `limit`. Audit sorts newest first. Other lists sort by ID. Pagination is not a snapshot across concurrent changes. Protected endpoints require a human Studio bearer token and platform permission, without `X-Runloom-Team`. Invalid input or last-admin removal returns 400, authentication failure 401, denied role/MFA 403, unavailable storage 503.

## Verification

1. `make test-platform-admin` runs the independent Angular source-boundary and state tests; `make build-platform-admin` builds it independently.
2. On a disposable local stack, enroll the demo platform administrator and demo member in Keycloak and supply their Base32 test secrets through `RUNLOOM_TEST_PLATFORM_ADMIN_TOTP_SECRET` and `RUNLOOM_TEST_MEMBER_TOTP_SECRET`. Never use production credentials. Then run `make test-platform-live SERVICES_DATABASE=mongodb` or `SERVICES_DATABASE=postgres`. The database test creates and drops a uniquely named test schema/database. Browser tests temporarily grant the demo member restricted staff access and revoke it in cleanup; they refuse to overwrite a pre-existing platform assignment.
3. `make test-services-live SERVICES_DATABASE=<driver>` checks existing cross-service workflow behavior. `make test-admin-setup-live SERVICES_DATABASE=<driver>` verifies repeat bootstrap preserves login, membership and workflow records. It checks the MFA prompt without enrolling fresh accounts. For enrolled accounts provide the corresponding test secrets, including `RUNLOOM_TEST_PLATFORM_STAFF_TOTP_SECRET` for restricted staff, to exercise elevated access.
4. `make helm-lint`, `make check-service-boundaries` and `make test-docker-images` validate packaging and independent builds. Staging deployment is a separate process.

## Future platform capabilities (not included)

1. Operational health history, incident banners and independently hosted outage reporting.
2. Organization quotas, usage summaries and billing metadata, without exposing customer content.
3. Fine-grained staff permission bundles, temporary grants, approval workflows and emergency access with expiry.
4. Security posture reporting: MFA coverage, inactive accounts, credential-expiry metadata and audit exports.
5. Configuration change history, feature rollout controls and backup/restore verification. Privileged changes should require previews, explicit confirmation and audited results.

Direct SQL consoles, unrestricted impersonation, secret-value retrieval and generic Kubernetes-admin access are intentionally excluded.
