# Runloom operator

The [Runloom chart](../../charts/runloom/README.md) starts this tool as a Kubernetes Job for each enabled task. Every invocation exits after one check. Helm manages the schedule and service accounts. The gateway does no credential provisioning.

For coordinated recovery, see [recovery](#recovery). For standalone identity administration, use the [realm recovery command](cmd/runloom-recovery/README.md) from a trusted operator workstation. No scheduled Job can trigger password resets.

| Command | Task |
| --- | --- |
| `certificates bootstrap` | Create missing identities or reconcile the existing certificate set on installation and upgrade. |
| `certificates rotate` | Check lifetimes and renew certificates when due. |
| `tokens bootstrap --mode=install` | Initialize managed service tokens for a fresh installation. |
| `tokens bootstrap --mode=upgrade` | Reuse the journal or verify and import the four legacy tokens. |
| `tokens rotate` | Reconcile an interrupted update or advance one rotation phase after checking replicas. |
| `vault rotate-external` | One-time [provider-managed rotation](../../docs/helm-values.md#rotate-a-provider-managed-workflow-key) with read-only input mounts. The Job can list namespace pods and read and patch its named output keyring. |
| `tokens status` | Read the journal and print the phase and timestamps only. |

These commands use the in-cluster Kubernetes API. Use the matching chart's Job arguments, mounts and namespace. The certificate and token Jobs have separate identities. Never grant these permissions to the gateway or other application pods. The [Helm guide](../../docs/helm-values.md#credential-management-jobs) describes installation, schedules, manual checks and recovery.

Run `make test race vet build` in this directory to validate the standalone Go module. Run `bin/runloom-operator --help` to see the available commands.

## Offline vault and execution-key rotation

Use an isolated, trusted operator workstation in a maintenance window. These commands target the Workflows PostgreSQL database or MongoDB replica set. They do not support filesystem storage, contact Kubernetes or update a running service. The operator prepares keys and runs the migration using the [Go vault SDK](../../sdk/go-vault/README.md) shared with Workflows. Certificate and token jobs receive no database credentials.

1. Restrict access before rotating keys. Preserve evidence, take a consistent encrypted backup and separately protect the original raw vault key and execution keyring. Rehearse the entire procedure against an isolated restore. Never commit the generated files or store them in logs. Rotate exposed provider credentials separately.
2. From the repository root, build the operator. Use a new private directory on an encrypted volume outside the checkout. Provide the current 32-byte key as `old.key` and the Workflows database URL as `db.url` using the normal secret manager. Set the database name explicitly. These example commands use Bash.

```bash
umask 077
export PRIVATE=/path/to/private/recovery
export DB=runloom_workflows
export DRIVER=postgres  # or mongodb
(cd tools/runloom-operator && go build -mod=vendor -o "$PRIVATE/operator" ./cmd/runloom-operator)
cd "$PRIVATE"
```

3. Check the deployed execution configuration. **Choose exactly one** preparation command. Use the first only if the running services derive execution encryption from the vault. For an existing keyring use the complete deployed JSON file. Never generate replacement files halfway through a migration.

```bash
./operator vault prepare --vault old.key --derived --out next
# Alternative for an existing independent keyring
# ./operator vault prepare --vault old.key --keyring current.json --out next
```

4. Store the output in separate versioned secrets. Mount `next/stage.json` as `keyring.json` through `executionSecurity.existingKeyringSecret`. Keep the original vault key mounted. Restart **all** Workflows and worker replicas. Verify existing history and a disposable execution. Only after all readers have both keys, switch to `next/active.json` and restart both workloads again. Preserve retained keys for old data, backups and Temporal histories. The ring is loaded at startup. See [execution security](../../docs/deployment.md#execution-security-configuration).
5. Stop starts, schedules and affected writers, including every Workflows and worker replica. Prevent automatic restarts and concurrent operators. Take another consistent backup. Run the read-only check with access to all team schemas or collections. Check the database and counts against the rehearsal. An empty vault or any decryption error stops the command.

```bash
args=(--driver "$DRIVER" --database "$DB" --url-file db.url --old old.key --new next/encryption-key)
./operator vault migrate "${args[@]}" --mode check
```

6. **The next command rewrites encrypted data.** Confirm the exact database name. The tool checks all records before writing, compares revisions per scope and verifies the persisted values. Counts include individual ciphertext fields for named secrets, database credentials, OAuth sessions, webhook signing keys including previous keys, and retained delivery payloads.

```bash
./operator vault migrate "${args[@]}" --mode apply --confirm-offline "$DB" &&
  ./operator vault migrate "${args[@]}" --mode verify
```

7. Require successful verification with the expected count and zero remaining. Mount `next/encryption-key` through `workflowSecrets.existingSecret` or the configured external secret provider. Keep the active execution keyring. Start both workloads. Check actual secret resolution, connection tests, webhook signing and historical run reads before resuming dispatch. Readiness alone cannot prove that the correct key is mounted.
8. If interrupted, keep services offline. There is no database-wide transaction. Fix the cause, then rerun the same check and apply with the same key pair. Already migrated fields are recognized by authenticated decryption. For rollback before reopening, restore the pre-migration database and matching original vault key together. Keep both execution keys since newer histories may already depend on them. After reopening, never restore an old snapshot over newer writes without reconciliation.

## Recovery

For a new key supplied through External Secrets Operator, use the [Helm rotation procedure](../../docs/helm-values.md#rotate-a-provider-managed-workflow-key) instead of this workstation flow. No deployment adapter is needed for that mode.

Run the matching CLI on a trusted Linux or macOS administration host with a private, encrypted, durable state directory. The CLI uses kubectl and either Helm or a deployment adapter. The scheduled certificate and token Jobs have neither these privileges nor an administrator credential. Do not grant them to application pods. Upgrade the chart and set `images.operator` to the matching release before planning. The plan pins the operator image and pull policy. The check, apply and verify Jobs each invoke `/runloom-operator vault migrate` with projected files.

### Enable a recovery window

Deploy the following Helm values through the usual release process. Enable only the operations you intend to perform. All three switches default to false. This publishes a policy, not an authorization boundary. Restrict the administrator's Kubernetes and Keycloak permissions independently.

```yaml
operator:
  recovery:
    enabled: true
    vaultRotation: true
    passwordRecovery: true
```

1. Preserve evidence and contain the compromise before recovery. Freeze directory changes, registrations, concurrent releases, autoscalers and automatic reconciliation. Verify an independent administrator in the master realm and trusted recovery mailboxes. Confirm access to SMTP and recovery routes. See [realm prerequisites](cmd/runloom-recovery/README.md#before-changing-passwords). Revoke leaked provider credentials, offline tokens, service accounts and MCP tokens separately. Keep access restricted until outstanding access tokens expire or have been independently invalidated.
2. Rehearse against an isolated restore. Take encrypted backups of databases and original keys. Only hosted PostgreSQL and MongoDB replica sets are supported. Reserve downtime for Workflows, all workers and any dedicated webhook worker. Allow for Temporal timeouts. The operator checks the release's workloads and rejects matching active horizontal autoscalers. Site administrators must exclude writers outside those deployments.
3. Use a trusted kubeconfig, tools and immutable images. The administrator needs access to the release policy, a ConfigMap lock, workload and autoscaler inventory, deployment scaling and rollout status, source and replacement Secrets, Jobs and pod logs, and the normal Helm upgrade permissions. Keep Kubernetes Secrets encrypted at rest. Allow the migration pods to connect to the database and pull the operator image. They run without a mounted service account token.
4. Provide the installation adapters below. Check the actual cluster context, namespace, release, database, Secret references, replica counts and Keycloak origin. Credentials never belong in flags, Git, debug traces or request logs. Protect the state directory and audit it separately.

### Plan, approve and monitor

From the repository root, use Bash and the release's Go toolchain. Replace the example paths. The admin token file contains only a short-lived Keycloak bearer token without a prefix. Use a new state path under an existing private directory for each new recovery.

```bash
set -euo pipefail
set +x
umask 077
(cd tools/runloom-operator && go build -mod=vendor -o bin/runloom-operator ./cmd/runloom-operator)
op="$PWD/tools/runloom-operator/bin/runloom-operator"
state=/private/recovery/recovery-01
target=(--namespace runloom --release runloom --state "$state")
identity=(--url https://identity.example.com/auth --token-file /private/recovery/admin.token)
rotation=(--guard /private/bin/maintenance --chart /private/charts/runloom-release.tgz)
args=(recovery run --rotate-encryption --reset-passwords --send-email
      "${target[@]}" "${identity[@]}" "${rotation[@]}")
kubectl config current-context
"$op" "${args[@]}"
"$op" recovery status --state "$state"
```

Planning writes local inventory only. Review `recovery.json` and `users/plan.json` against the expected targets. For passwords alone use `args=(users reset-passwords --all --send-email "${target[@]}" "${identity[@]}")`. For encryption alone use `args=(vault rotate "${target[@]}" "${rotation[@]}")`. Choose the command before planning. Sign-out is mandatory when resetting passwords. Omit `--send-email` only if arranging separate identity recovery.

**Applying permanently invalidates local passwords across the entire runloom realm, rewrites encrypted fields and sends real mail if selected.** Enter the outer `confirm=` digest from planning, not the individual Keycloak plan hash.

```bash
read -r -p 'Reviewed recovery digest? ' digest
"$op" "${args[@]}" --apply --confirm "$digest"
"$op" recovery status --state "$state"
```

The combined operation enters maintenance, signs out sessions and discards unique replacement passwords, prepares a versioned immutable Secret in memory, rolls out the staged and active keyrings, drains the writers, verifies the site backup, runs check, apply and verify Jobs, deploys the new vault reference, restores the original replicas and validates service health. Only then does it request 15-minute recovery links for eligible accounts and exit maintenance. Disabled users and users without verified addresses need manual recovery. Federated storage accounts, service accounts and passwordless identities are skipped. Email acceptance does not prove delivery. Reconcile the account inventory and verify actual sign-in before reopening access.

### Installation adapters

Cloud backups, traffic controls and GitOps policies vary by installation. Supply reviewed, executable absolute paths. The CLI fingerprints each adapter or chart archive. Adapters receive arguments directly, run in the operator's environment and must return zero only after completing their checks. They must be idempotent. Keep their own redacted audit logs. The coordinator suppresses subprocess output.

| Invocation | Required behaviour |
|---|---|
| `guard enter CONTEXT NAMESPACE RELEASE STATE` | Verify containment, prevent starts and outside writers, freeze conflicting controllers, verify pre-recovery backup and admin recovery access. |
| `guard backup CONTEXT NAMESPACE RELEASE STATE` | With workloads at zero, create and verify a consistent encrypted snapshot. Preserve original and replacement keys separately. Fail on missing evidence. |
| `guard validate CONTEXT NAMESPACE RELEASE STATE` | Test secret resolution, webhook signing, historical reads and a controlled run. Ensure recovery links will work if requested. |
| `guard exit CONTEXT NAMESPACE RELEASE STATE` | Verify safe restoration of access, durable desired configuration and controller state. Preserve necessary restrictions while tokens expire. |

Direct Helm mode requires the exact deployed chart archive. It runs three upgrades with reused values. Retain the final `restore.json` overlay in your deployment source before any later release. It contains Secret references only. Never automatically roll back to old key references.

For Helmfile, GitOps or External Secrets, replace `--chart PATH` with `--deploy /private/bin/deploy`. The adapter receives `PHASE CONTEXT NAMESPACE RELEASE VALUES_FILE` for `stage`, `activate` and `restore`. Persist each generated values overlay through the installation's release mechanism and wait until the deployment templates reflect it before returning. Do not permit another controller to restore replicas during migration.

For External Secrets, the adapter must also provision a versioned provider copy of the generated bundle's `encryption-key` by the end of activation. The bundle name is the overlay's `executionSecurity.existingKeyringSecret`. Materialize the provider key as an immutable Secret named `<bundle>-vault` with field `encryption-key`, following the configured decoding strategy. Set the corresponding remote reference during restore. The operator compares the copy before migration and cutover. It never calls a provider API directly.

### Interruption and recovery

1. If any phase fails, keep maintenance restrictions in force. Inspect the last successful checkpoint, Jobs and the protected `users/audit.jsonl`. Failed migration Jobs have no automatic retries. Resolve the cause and remove only the failed Job after preserving its diagnostics. Completed Jobs are retained for one day. Never change the old or new key material during recovery.
2. Reuse the identical apply command, state directory and digest. Refresh the token file atomically if necessary. Completed phases are skipped. Do not copy a plan to another machine while it is running. The workstation lock and release ConfigMap protect the active operation. Do not delete the lock or discard the journal to force a new plan. A crash between a remote request and checkpoint persistence may replay that request.
3. If the plan, cluster, adapter, key material or journal has changed unexpectedly, stop and reconcile. The database migration is resumable, not one global transaction. Follow [offline recovery](#offline-vault-and-execution-key-rotation) for snapshot restoration. Keep the historical execution keys. Password invalidation is irreversible.
4. Verify the final report, reconcile skipped and manual users, preserve the encrypted recovery record, revoke the administrator token and disable the recovery policy. Old backups and captured data remain sensitive even after rotation.
