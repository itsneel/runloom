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
| `splitServices.credentials`, `splitServices.trustConfigMap` | Every installation | Supply distinct token Secrets for Auth, Workflows, Management and worker, plus the trust ConfigMap. See [service credential requirements](service-split.md#4-helm-and-externally-supplied-databases). |
| `auth.publicURL`, `auth.url`, `auth.issuer`, `auth.jwksURL` | External identity in hosted mode | Set the Studio browser origin and the Keycloak base, issuer and signing-key URLs. The development Studio origin is `http://localhost:4200`. |
| `consumer.provisioning` | Hosted Auth | Set `enabled=true`, `adminURL`, `clientID`, `existingSecret` and its `secretKey`. Auth uses the provisioner for organization membership and service accounts. See [authentication](authentication.md). |
| `temporal.address`, `temporal.namespace`, `temporal.tls` | External Temporal in hosted mode | Set a reachable frontend and an existing bootstrap namespace. Use TLS for hosted connections. Supply the CA Secret for a private CA. For client certificates set both `certKey` and `keyKey` with TLS enabled and an existing Secret. Keep `namespacePrefix` stable across upgrades. |
| `workflowSecrets.existingSecret` or `workflowSecrets.externalSecret.enabled` | Hosted execution | Choose one source for the persistent 32-byte encryption key. The default key name is `encryption-key`. External Secrets Operator also needs a store reference and remote key. Development can generate and retain the key. See [key backup and rotation considerations](../charts/runloom/README.md#workflow-vault-encryption-secret). |

## Optional features and conditional values

| Feature | Chart default | When to change it |
| --- | --- | --- |
| Database setup hook | `databaseSetup.enabled=false` | Enable it to provision service-owned databases on an existing server before install or upgrade. Provide `databaseSetup.existingSecret` and the per-owner password keys. See the [hook prerequisites](../charts/runloom/README.md#database-provisioning-hook). |
| Assistant | `assistant.enabled=true`, `assistant.provider=disabled` | An enabled Assistant service needs its own `databaseSecret` and `databaseURLKey`. To enable model calls, configure its provider, endpoint, model and provider credentials separately from the worker. |
| Workflow AI nodes | `llm.defaultModel` and `llm.existingSecret` empty | Set the endpoint and model for workflows using AI nodes. Reference a provider Secret when authentication is required. Supply `llm.pricingConfigMap` for a custom pricing catalogue. |
| Email nodes | `email.enabled=true`, local Mailpit | Disable email in hosted values or supply an external SMTP host, sender and TLS mode. Supplying `email.username` also requires `email.existingSecret`. |
| Studio routing | `ingress.enabled=false`, `service.uiType=ClusterIP` | For a chart-managed Ingress, set the class and match `ingress.host` to `auth.publicURL`. For TLS, use HTTPS and include the host in the TLS entry. Keep Ingress disabled for port-forwarding or externally managed routes. See [routing modes and overlays](../charts/runloom-ingress/README.md#choose-ownership). |
| Ingress controller | Separate chart, `nginx.enabled=false` | Install the [controller chart](../charts/runloom-ingress/README.md) with this flag enabled only if Runloom should own a controller. An existing controller can serve the application Ingress. |
| Documentation site | `docs.enabled=true`, `docs.ingress.enabled=false` | Give hosted docs their own image and browser origin via `docs.publicURL`. Enable docs Ingress only when the chart should own that route. |
| Scaling and availability | Per-workload autoscaling and disruption budgets disabled | Enable selected entries under `autoscaling.workloads` and `podDisruptionBudgets.workloads`. Autoscaling needs a working metrics API and nonzero requests for the measured resources. |
| Telemetry | `observability.enabled=false` | Enable the collector when collecting telemetry. Review nested Prometheus storage and retention before enabling the stack. See [observability](observability.md). |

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

Expect the revision-specific issuer Job to complete, the application pods to become ready and the `runloom-tls` CronJob to show its UTC schedule. Resource names change with the release name or chart name overrides. The issuer uses the gateway image and needs access to the Kubernetes API. Its namespace Role permits only reading and patching the named certificate Secrets. The CA signing key stays in the issuer's Secret, outside the Helm values and application pods.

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
