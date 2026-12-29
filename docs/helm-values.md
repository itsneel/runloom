# Configure Runloom with Helm

Use this guide to choose an installation mode and prepare a values file. Defaults below apply to application chart 0.1.0. The [default values](../charts/runloom/values.yaml) list every key, and the [schema](../charts/runloom/values.schema.json) defines accepted types and ranges.

## Choose an installation mode

| Installation | Start with | What you supply |
| --- | --- | --- |
| Local Kind cluster | [Local cluster instructions](deployment.md#development-cluster) | Docker, Kind, kubectl, Helm, Make and Node.js. The helper builds images and provisions local dependencies. A fresh helper installation selects MongoDB unless you choose PostgreSQL. |
| Direct Helm installation for development | Chart defaults with `development.enabled=true` | Images available to cluster nodes, an application database server, service credentials and persistent storage. The bundled PostgreSQL instance serves Keycloak. The application database driver defaults to PostgreSQL. |
| Hosted cluster | Copy the [hosted example](../charts/runloom/values-production.yaml) into your own values file | Set `development.enabled=false`. Replace the example registry, endpoints, hostnames and Secret names. Review the example's enabled ingress, autoscaling and disruption budgets against your cluster. |

## Required resources and values

A default Secret name tells a workload where to read its credentials. Create the corresponding object in the release namespace before starting the workload. Store credentials in Secrets and put only their names and key names in values.

| Values | Required when | What to configure |
| --- | --- | --- |
| `images.<component>.repository`, `tag`; `docs.image` | For every enabled workload | Local image names use the `local` tag. For hosted use, publish the gateway, services, worker and Studio images to a reachable registry. Supply the docs and bootstrap images when used. Set `imagePullSecrets` for registries that require credentials. |
| `database.driver`, `splitServices.databases.<owner>` | Every installation | Choose `postgres` (chart default) or `mongodb`. Set a unique database name and URL Secret for each of `auth`, `workflows` and `management`. The default Secret key is `url`. The worker uses the Workflows database. Keep `splitServices.enabled=true`. |
| `database.mongodb.maxPoolSize` | MongoDB application storage | Set 1–5 (default 5). Each service replica shares one client across teams. The limit applies per MongoDB server. Driver monitoring sockets are additional. See [connection sizing](database.md#mongodb-connection-pools). |
| `database.mongodb.maxIdleTimeSeconds` | MongoDB application storage | Idle timeout in seconds, 1–86400 (default 60). The driver opens new connections on demand. See [connection sizing](database.md#mongodb-connection-pools). |
| `splitServices.credentials`, `splitServices.trustConfigMap` | Static credentials or first upgrade to [managed rotation](#service-token-rotation) | Supply distinct token Secrets for Auth, Workflows, Management and worker, plus the trust ConfigMap. See [service credential requirements](service-split.md#4-helm-and-externally-supplied-databases). |
| `auth.publicURL`, `auth.url`, `auth.issuer`, `auth.jwksURL` | External identity in hosted mode | Set the Studio browser origin and the Keycloak base, issuer and signing-key URLs. The development Studio origin is `http://localhost:4200`. |
| `consumer.provisioning` | Hosted Auth | Set `enabled=true`, `adminURL`, `clientID`, `existingSecret` and its `secretKey`. Auth uses the provisioner for organization membership and service accounts. See [authentication](authentication.md). |
| `temporal.address`, `temporal.namespace`, `temporal.tls` | External Temporal in hosted mode | Set a reachable frontend and an existing bootstrap namespace. Use TLS for hosted connections. Supply the CA Secret for a private CA. For client certificates set both `certKey` and `keyKey` with TLS enabled and an existing Secret. Keep `namespacePrefix` stable across upgrades. |
| `workflowSecrets.existingSecret` or `workflowSecrets.externalSecret.enabled` | Hosted execution | Choose one source for the persistent 32-byte encryption key. The default key name is `encryption-key`. External Secrets Operator also needs a store reference and remote key. Development can generate and retain the key. See [key backup and rotation considerations](../charts/runloom/README.md#workflow-vault-encryption-secret). |

## Optional features and conditional values

| Feature | Chart default | When to change it |
| --- | --- | --- |
| `security.mfa.requireOnLogin` | Off | Require a second factor for human logins to Studio and Review. [Prepare Keycloak first](authentication.md#login-and-sensitive-action-mfa). |
| `security.mfa.stepUp` | Off, five-minute window | Set `enabled`, `maxAge` and [individual actions](authentication.md#login-and-sensitive-action-mfa) to require recent verification. Platform MFA stays mandatory. |
| Teams per organization | `organizationLimits.maxTeams=5` | Set a positive integer to change the limit for each organization, including its General team. See [teams per organization](../charts/runloom/README.md#teams-per-organization). |
| Database setup hook | `databaseSetup.enabled=false` | Enable it to provision service-owned databases on an existing server before install or upgrade. Provide `databaseSetup.existingSecret` and the per-owner password keys. See the [hook prerequisites](../charts/runloom/README.md#database-provisioning-hook). |
| Assistant | `assistant.enabled=true`, `assistant.provider=disabled` | An enabled Assistant service needs its own `databaseSecret` and `databaseURLKey`. To enable model calls, configure its provider, endpoint, model and provider credentials separately from the worker. |
| `global.developerMode` | Off | Leave off on hosted installations. Only enable for isolated development. |
| `debugger.liveHTTP` | Off | Leave off to keep debugger HTTP calls simulated. Enabling live HTTP allows real requests after administrator confirmation. This setting is independent of Developer mode. |
| Workflow AI nodes | `llm.defaultModel` and `llm.existingSecret` empty | Set the endpoint and model for workflows using AI nodes. Reference a provider Secret when authentication is required. Supply `llm.pricingConfigMap` for a custom pricing catalogue. |
| Email nodes | `email.enabled=true`, local Mailpit | Disable email in hosted values or supply an external SMTP host, sender and TLS mode. Supplying `email.username` also requires `email.existingSecret`. |
| Studio routing | `ingress.enabled=false`, `service.uiType=ClusterIP` | For a chart-managed Ingress, set the class and match `ingress.host` to `auth.publicURL`. For TLS, use HTTPS and include the host in the TLS entry. Keep Ingress disabled for port-forwarding or externally managed routes. For direct [private Studio MCP](../charts/runloom/README.md#private-studio-mcp), set `ingress.controller` when using custom controllers or platform-managed routes. See [routing modes and overlays](../charts/runloom-ingress/README.md#choose-ownership). |
| Ingress controller | Separate chart, `nginx.enabled=false` | Install the [controller chart](../charts/runloom-ingress/README.md) with this flag enabled only if Runloom should own a controller. An existing controller can serve the application Ingress. |
| Documentation site | `docs.enabled=true`, `docs.ingress.enabled=false` | Give hosted docs their own image and browser origin via `docs.publicURL`. Enable docs Ingress only when the chart should own that route. |
| Scaling and availability | Per-workload autoscaling and disruption budgets disabled | Enable selected entries under `autoscaling.workloads` and `podDisruptionBudgets.workloads`. Autoscaling needs a working metrics API and nonzero requests for the measured resources. |
| Telemetry | `observability.enabled=false` | Enable the collector when collecting telemetry. Review nested Prometheus storage and retention before enabling the stack. See [observability](observability.md). |

## Private HTTPS destinations

External API nodes and outgoing webhooks default to public addresses only. Omitting `privateAccess.allowedHosts` or leaving it empty blocks private addresses even with valid credentials. To permit a receiver, list its exact DNS hostname in the [Runloom chart](../charts/runloom/values.yaml).

```yaml
privateAccess:
  allowedHosts:
    - orders.internal.example
  additionalRunloomHosts:
    - studio-alias.example.com
    - 192.0.2.11
```

The `allowedHosts` list applies to all teams on the installation. Use HTTPS on port 443. Wildcards, ports, IP literals and URL paths are invalid entries. The Workflows API and worker read this list at startup. Outside Helm, supply `RUNLOOM_PRIVATE_HTTP_HOSTS` as a JSON array encoded as a string in both services' configuration. Listed names require authentication even when DNS returns public addresses. The sender checks all answers before every connection. Loopback, link-local and metadata addresses remain blocked.

Runloom reserves the host in `auth.publicURL`, enabled Studio and consumer ingress hosts, the enabled documentation host and Runloom service names. External API calls, debugger HTTP calls, webhook deliveries, OAuth token requests, workflow AI calls and Knowledge requests using the shared Workflows HTTP client cannot contact these hosts on any path or port. Credentials and `allowedHosts` cannot override this restriction.

Add any other installation aliases and dedicated IP addresses to `privateAccess.additionalRunloomHosts` as bare hostnames or addresses without schemes, paths or ports. A single reserved IP in a DNS response blocks the entire request, so listing a shared load balancer IP also blocks unrelated sites on it. Helm cannot discover other aliases or proxy routes. Enforce egress restrictions at the network boundary as well. Outside Helm, set `RUNLOOM_SELF_HTTP_HOSTS` to a JSON array encoded as a string containing the installation hostnames and dedicated IPs in both Workflows and worker configuration.

For workflow AI nodes, use an HTTPS `llm.baseURL`. A private provider needs an exact entry in `privateAccess.allowedHosts`, HTTPS on port 443 and a configured API key. A local HTTP model server requires Developer mode, a loopback host and an explicit port. This exception applies only to the operator-configured model endpoint. The hosted values file resets both development switches to off when applied after local values. Review saved Helm overrides when upgrading. Later overrides can enable either setting.

Before upgrading, inventory existing private calls. Pause dispatch during a mixed-version rollout because older workers still honor the old flags. Update both services, then have admins configure [URL variable credentials](api-nodes-and-secrets.md#private-https-url-variables) and [webhook credentials](outgoing-webhooks.md#test-a-private-receiver). Old checkboxes grant no access. Plain HTTP developer destinations can no longer receive deliveries. Check new calls before resuming traffic. Rolling back to older binaries restores their previous access rules.

## Rotate a provider-managed workflow key

Use this procedure for an existing Runloom installation with External Secrets Operator (ESO) serving `external-secrets.io/v1`, a configured store, and a populated PostgreSQL database or MongoDB replica set. It changes the vault key for **all teams** and rotates execution encryption. The Job has no cloud write permissions and does not reset user passwords. Keep both provider values unchanged throughout the procedure.

1. Reserve downtime. Restrict traffic, stop outside writers and suspend automatic rollbacks, concurrent releases and reconciliation. Keep at least one replica configured for Workflows, worker and any dedicated webhook worker. Back up the database, current vault key and execution keyring separately and verify restoration. You can record a non-sensitive snapshot identifier with `workflowSecrets.rotation.backupRef`. This field is optional. Runloom cannot check a cloud snapshot.
2. Generate a fresh random 32-byte value in your trusted key management environment. Store it under a **new** provider key or JSON property readable by the existing ESO store. Use Base64 encoding unless your provider returns raw bytes. Keep key material out of Git, logs and Helm values. Helm derives a stable Kubernetes Secret name from the release, namespace, store and new provider key or property. Retries use the same name. Supply `workflowSecrets.rotation.targetName` only to override it.
3. Use the matching chart and operator image. From a trusted administration environment with access to upgrade this release, apply the following overlay as `rotate.yaml` alongside the complete current installation values. Preserve the existing provider reference, target and execution keyring. Use a connected Helm upgrade. Offline rendering skips live checks for stale targets, deployed mounts and completion. Never use automatic rollback for this operation.

```yaml
workflowSecrets:
  rotation:
    enabled: true
    remoteRef:
      key: runloom/vault-v2
      decodingStrategy: Base64
```

Set `KUBE_CONTEXT` to the verified cluster context. Replace the example namespace, release, chart archive and values path. Run the commands in the directory containing your installation values. The upgrade starts a database rewrite. Allow more than the Job's one-hour deadline for the upgrade.

```sh
helm upgrade runloom ./runloom-release.tgz --kube-context "$KUBE_CONTEXT" -n runloom \
  -f installation.yaml -f rotate.yaml --wait --wait-for-jobs --timeout 70m
rotation_id=$(kubectl --context "$KUBE_CONTEXT" -n runloom get configmap runloom-recovery-lock -o jsonpath='{.data.id}')
target=${rotation_id#provider-}
kubectl --context "$KUBE_CONTEXT" -n runloom logs "job/${target}-rotate"
kubectl --context "$KUBE_CONTEXT" -n runloom get externalsecret,deployments
```

4. Expect the new ESO target to be ready. Workflows and workers restart using the Recreate strategy. Pending pods can report a missing `keyring.json` while the operator waits for the old pods to exit. The Job checks the data, migrates it and verifies zero remaining fields before it releases the pods. Confirm the same positive field count in all three phases, `mode=verify` with `remaining=0`, healthy replicas, working secret resolution and historical reads. The Helm release notes show the generated names. Securely back up the new immutable `${target}-ring` Secret, which retains previous execution keys for history.
5. Finalize by merging the following settings into `installation.yaml`. Preserve the store configuration and copy the exact new provider reference, including any property and decoding strategy. Remove the rotation overlay. Keep `externalSecret.rotated: true` in subsequent deployments to derive the same Secret and keyring names. Clear any old `externalSecret.targetName` and `executionSecurity.existingKeyringSecret` overrides, and use the default `keyringSecretKey` of `keyring.json`. If you explicitly chose a rotation target, set `externalSecret.targetName` to that exact name instead.

```yaml
workflowSecrets:
  rotation:
    enabled: false
  externalSecret:
    enabled: true
    rotated: true
    remoteRef:
      key: runloom/vault-v2
      decodingStrategy: Base64
```

```sh
helm upgrade runloom ./runloom-release.tgz --kube-context "$KUBE_CONTEXT" -n runloom \
  -f installation.yaml --wait --timeout 15m
```

Confirm the workloads are ready and reopen access. Finalization removes the Job, its temporary permissions and the recovery lock. Retain the original keys for encrypted backups.

**If verification fails**, keep traffic restricted and the rotation enabled. Preserve the failed Job logs, both provider keys and the keyring Secret. Investigate missing provider data, invalid or identical keys, an empty database, active writers or inconsistent records. If the failure is transient, remove only the failed Job and repeat the same upgrade with unchanged key material. A retry can resume a partially migrated database. A completed rotation is not repeated. Never switch only the Secret back. To recover from a failed migration that cannot resume, restore the database and its matching keys together while all writers are stopped.

**If the new key was invalid before migration**, do not replace an immutable target under the same name. Verify the Job terminated with a key validation error, the new ring Secret has no data, no migration started and all original fields remain readable with the old key. Only under those conditions can you return to the last verified pre-rotation Helm revision while keeping traffic restricted. Start over with a fresh provider reference so Helm generates a different target, or explicitly choose a fresh `rotation.targetName`. If any condition is uncertain, keep writers offline and reconcile the migration before changing references.

## Recovery

The chart defaults to disabled. To authorize a recovery window, set `operator.recovery.enabled` and explicitly set `vaultRotation` or `passwordRecovery` under the same section. This creates a policy ConfigMap. It grants no permissions and starts no reset or migration. Disable it again only after recovery is complete.

Run the matching `runloom-operator` binary from a trusted workstation. Read the [recovery procedure](../tools/runloom-operator/README.md#recovery) first. The workstation vault rotation stops workflow processing and needs a verified backup, an installation-specific maintenance adapter, and the matching operator image. Migration Jobs use the repository, tag and pull policy from `images.operator`. Password resets affect every organization in the dedicated Keycloak realm and cannot be undone.

## Credential management jobs

Helm runs `runloom-operator` in short-lived Jobs for installation and upgrade and in CronJobs for scheduled checks. Use the operator image shipped with the chart. If you mirror images, include `runloom-operator` and configure `images.operator.repository`, `tag` and `pullPolicy`. When upgrading from a gateway-based issuer, use the new chart defaults with your installation values so that Helm picks up the operator image. Existing Secret names, issuing authority and rotation state stay in place.

Bootstrap Job names include the Helm revision and a short hash of the rendered Job specification. For example, a release named `runloom` can create `runloom-mtls-1-<hash>` and `runloom-tokens-1-<hash>`. This lets GitOps tools create a new Job when the operator image or bootstrap settings change even if they always render revision 1. Reapplying the same revision and specification keeps the same name. The rotation CronJobs keep their existing names.

When upgrading, check for an old `images.operator.tag` override if the rendered image still points to the previous version. Monitor the new Jobs by their rendered names. A GitOps controller without pruning may retain earlier completed Jobs. Leave the credential Secrets in place.

The certificate issuer and token rotator use distinct Kubernetes service accounts. Only the issuer can read the certificate authority's signing key. Only the rotator can change managed service tokens. Application pods reload mounted credentials and verify peers. They need no Kubernetes write permissions. With both automatic certificate generation and managed token rotation disabled, Helm starts no operator Jobs.

## Service token rotation

Enable `serviceTokenRotation` to renew the internal bearer tokens used by Auth, Management, Workflows and Worker. The dedicated webhook worker shares the Worker identity. The gateway and Assistant have no workload bearer token. This setting leaves user sessions, consumer service accounts, workflow secrets and TLS certificate renewal unchanged.

```yaml
serviceTokenRotation:
  enabled: true
  suspend: false
  rotationIntervalDays: 90
  renewBeforeDays: 15
  gracePeriodHours: 24
  reloadIntervalSeconds: 300
  rotationSchedule: ""
```

### First installation and upgrades

1. Use the matching chart and backend images. Rotation defaults to off. For a fresh Helm install with rotation enabled, the bootstrap Job creates four independent tokens. You can omit provisioning the four static Secrets and their trust ConfigMap. Database credentials and other installation requirements still apply.
2. To enable rotation on an existing release, keep the original `splitServices.credentials` references and `splitServices.trustConfigMap` in your installation values. The upgrade Job verifies all four tokens against the existing hashes and seeds managed Secrets with the same values. A missing or mismatched credential blocks migration. The original objects stay unchanged. The first scheduled check starts renewal once all replicas support the new protocol.
3. For later upgrades keep `serviceTokenRotation.enabled: true`. The Job reuses the saved generation and deadline, including during an interrupted handoff. A fresh installation with managed credentials can upgrade without legacy Secrets. Use the new chart defaults plus the complete installation values when upgrading from an older chart.
4. Routine token changes require no restart. First enablement updates the pod templates, so allow for a normal rollout. If also enabling [internal mTLS](#internal-service-mtls) for the first time, switch the transport separately during a maintenance window.

Example commands from the repository root for a release and namespace both named `runloom`. This changes the selected installation. Use the correct Kubernetes context, the full installation values in `my-values.yaml` and the image tags for this chart.

```sh
helm upgrade --install runloom ./charts/runloom -n runloom -f my-values.yaml \
  --set serviceTokenRotation.enabled=true --wait --wait-for-jobs
kubectl -n runloom get jobs,cronjobs,pods
```

Expect `runloom-tokens-<revision>` to complete and the `runloom-rot` CronJob to appear. Names use the chart's full release name. When mTLS is enabled the certificate issuer also creates a dedicated rotator identity. For externally managed certificates, provision `runloom-mtls-rotator` for the `runloom-rotator` client before enabling rotation.

### How the handoff works

Each workload mounts a single Secret containing its own outgoing credential and the trusted hashes. Once per reload interval the process checks whether Kubernetes replaced the file. It reloads changed files atomically and keeps the last valid snapshot after a read or validation failure. No request needs a file or Kubernetes API read.

With the example values, renewal becomes due 75 days after adoption. The default schedule checks at 00:00, 08:00 and 16:00 UTC. Shorter grace or renewal windows increase the check frequency. To override it, set a five-field UTC cron expression. Allow time for at least five checks, the full grace period and propagation delays inside the renewal window. The interval is a target, not a hard expiry that would interrupt active calls.

| Phase | Sending | Receiving | Condition for advancing |
| --- | --- | --- | --- |
| `stable` | Current token | Current only | Renewal is due and all pods confirm the active credentials |
| `preparing` | Current token | Both | All replicas confirm the new trust hashes |
| `switching` | New token | Both | All replicas confirm the new outgoing token |
| `grace` | New token | Both | Grace deadline has passed and replicas still confirm adoption |
| `retiring` | New token | New only | Every replica confirms removal of old trust |

A scheduled check advances at most one phase. The rotator lists pods in the release namespace and checks each running replica directly on port 8080 or Worker port 8081. The private `/healthz/service-token` endpoint proves which credentials are in memory using a fresh challenge. Allow the rotator to reach those pods and the Kubernetes API. Use private encrypted transport. The rotator uses mutual TLS when enabled. Its ServiceAccount can list pods and read and patch only the five named token Secrets. It has no access to the TLS signing key.

### Recovery and rollback

The token Job runs `runloom-operator tokens bootstrap` with `--mode=install` or `--mode=upgrade`. The scheduled command is `runloom-operator tokens rotate`. To inspect the saved phase without advancing it, run `runloom-operator tokens status --prefix runloom` in a one-off Job with the token rotator's identity in the release namespace. Replace `runloom` with the full release name. The command prints the phase and applicable timestamps only.

Monitor failed Jobs and the phase in the rotator logs. An unreachable, outdated or unready replica blocks advancement. Check the named pod, Secret projection, network access and image version. After correcting the issue, wait for the next scheduled check or run one additional check below. This can advance rotation, so first confirm no other rotation Job is running.

```sh
kubectl -n runloom create job --from=cronjob/runloom-rot runloom-check-$(date +%s)
```

Overlapping runs use a versioned lock. If a Job is killed, allow ten minutes for lock expiry. The next check repairs partial writes using the same credentials. Protect the namespace and back up `runloom-tokens-state` securely with the four role Secrets. It contains the active and any pending credentials. Never print their contents. If the journal is missing while managed credentials exist, stop and restore the matching backup.

To pause checks, keep rotation enabled and set `serviceTokenRotation.suspend: true`. An active Job can still finish. Avoid disabling rotation or rolling back to a chart without support after switching tokens. That can delete managed Secrets and restore retired static credentials. A return to static credentials requires a coordinated maintenance window and a matching set of replacement Secrets and trust hashes.

For emergency replacement, operators can append `--rotate-now` to the container arguments of a one-off Job copied from the CronJob in the stable phase. Run normal checks through preparation and switching. Only after every replica confirms adoption can a one-off Job with `--retire-now` end grace early. This can reject requests still carrying an old token. Neither flag is part of scheduled operation.

## Internal service mTLS

Set `internalMTLS.enabled: true` to require mutual Transport Layer Security (mTLS) on private HTTP calls between the Runloom Go services. Both ends verify certificates against a private certificate authority (CA). The chart uses the existing Kubernetes Service names. No new domain, public DNS record, ingress rule, service mesh or certificate controller is needed.

The gateway still accepts browser and ingress traffic on its original port. Its internal health listener uses port 8443. Keep that port private and allow Auth to reach it. Workload tokens and permission checks still apply. Configure ingress, Keycloak, Temporal, database and outbound webhook transport separately.

### Enable and verify

This example enables automatic issuance and rotation with the default lifetimes. Merge it into the values file for your installation. Use matching chart and service images that support mTLS.

```yaml
internalMTLS:
  enabled: true
  autoGenerate: true
  autoRotate: true
  caValidityDays: 3650
  certificateValidityDays: 90
  renewBeforeDays: 30
  rotationSchedule: ""
```

Plan a maintenance window when enabling or disabling mTLS. Old and new pods use different protocols during that rollout. For an existing release named `runloom` in the `runloom` namespace, run these commands from the repository root with your full installation settings in `my-values.yaml`. The upgrade changes the running release.

```sh
helm upgrade runloom ./charts/runloom -n runloom -f my-values.yaml --wait --wait-for-jobs
kubectl -n runloom get jobs,cronjobs,pods
```

Expect the revision-specific issuer Job to complete, the application pods to become ready and the `runloom-tls` CronJob to show its UTC schedule. Resource names change with the release name or chart name overrides. The issuer runs `runloom-operator certificates bootstrap` on installation and upgrade and `runloom-operator certificates rotate` on schedule. Both need Kubernetes API access. Its namespace Role permits only reading and patching the named certificate Secrets. The CA signing key stays in the issuer's Secret, outside the Helm values and application pods.

### Renewal schedule and recovery

An empty `rotationSchedule` derives the check frequency from `renewBeforeDays`. For windows of six days or more, the interval is one third of the window rounded down, capped at ten days. Checks run at 02:00 UTC starting on day one of each month. For shorter windows the interval is four hours times the window in days, capped at twelve hours.

| Renewal window | Derived UTC schedule | Check times |
| --- | --- | --- |
| 30 days | `0 2 */10 * *` | Days 1, 11, 21 and 31 when present |
| 15 days | `0 2 */5 * *` | Days 1, 6, 11, 16, 21, 26 and 31 when present |
| 2 days | `0 */8 * * *` | 00:00, 08:00 and 16:00 UTC |

To override the schedule, use a five-field cron expression such as `"0 2 * * 1"` for Mondays at 02:00 UTC. Allow several checks within the renewal window so a missed check can be retried. The window must be positive and shorter than the service certificate lifetime. The CA lifetime must exceed the sum of both.

A check leaves healthy certificates unchanged. The issuer renews certificates in the renewal window and replaces certificates that exceed a shortened lifetime. Services read mounted certificates on new TLS handshakes after Kubernetes propagates the update. CA rotation distributes both roots first, switches signing keys on a later check at least one hour later and removes old trust on a check at least 24 hours after that switch.

Monitor failed Jobs. If issuance fails, inspect Job logs, the issuer's API access and Secret availability before proceeding. Never delete a signing Secret to force renewal. Restore a lost CA from a protected backup. After correcting a failure, trigger an extra check when no issuer Job is running.

```sh
kubectl -n runloom create job --from=cronjob/runloom-tls runloom-tls-check-$(date +%s)
```

To roll back the protocol change, restore the previous complete values and compatible images in a coordinated upgrade. Disabling managed issuance or mTLS can remove chart-owned Secrets. Back up managed credentials securely before changing ownership.

### Operator-managed alternatives

With `autoRotate: false`, the chart checks certificates only on install and upgrade. Plan renewal before expiry. With `autoGenerate: false`, supply your own Secrets and handle all renewals. The chart then creates no issuer, CA or rotation schedule.

For each enabled role (`api`, `auth`, `management`, `workflows`, `worker` and optional `assistant`), provision `<fullname>-mtls-<role>` with PEM files `ca.crt`, `tls.crt` and `tls.key`. Use a dedicated release CA, issue a distinct certificate for each role with both client and server authentication usage and include its exact service name as a DNS subject alternative name. For example, `runloom-mtls-api` identifies `runloom-api`. The dedicated webhook worker shares the worker identity.

## Check values before installing

From the repository root, run the following offline checks with Helm installed. The example renders hosted manifests using placeholder references. Repeat with your own values file before deployment.

```sh
helm lint --strict charts/runloom -f charts/runloom/values-production.yaml
helm template runloom charts/runloom -f charts/runloom/values-production.yaml > /dev/null
helm lint --strict charts/runloom-ingress --set nginx.enabled=true
```

Rendering validates chart inputs. Verify that the referenced Secrets, images, storage and endpoints exist in the intended environment. For installation, health checks and recovery, follow the [deployment guide](deployment.md#helm-chart).
