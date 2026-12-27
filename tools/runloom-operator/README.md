# Runloom operator

The [Runloom chart](../../charts/runloom/README.md) starts this tool as a Kubernetes Job for each enabled task. Every invocation exits after one check. Helm manages the schedule and service accounts. The gateway does no credential provisioning.

For a suspected credential leak, use the separate [realm recovery command](cmd/runloom-recovery/README.md) from a trusted operator workstation. No scheduled Job can trigger password resets.

| Command | Task |
| --- | --- |
| `certificates bootstrap` | Create missing identities or reconcile the existing certificate set on installation and upgrade. |
| `certificates rotate` | Check lifetimes and renew certificates when due. |
| `tokens bootstrap --mode=install` | Initialize managed service tokens for a fresh installation. |
| `tokens bootstrap --mode=upgrade` | Reuse the journal or verify and import the four legacy tokens. |
| `tokens rotate` | Reconcile an interrupted update or advance one rotation phase after checking replicas. |
| `tokens status` | Read the journal and print the phase and timestamps only. |

These commands use the in-cluster Kubernetes API. Use the matching chart's Job arguments, mounts and namespace. The certificate and token Jobs have separate identities. Never grant these permissions to the gateway or other application pods. The [Helm guide](../../docs/helm-values.md#credential-management-jobs) describes installation, schedules, manual checks and recovery.

Run `make test race vet build` in this directory to validate the standalone Go module. Run `bin/runloom-operator --help` to see the available commands.

## Offline vault and execution-key rotation

Use an isolated, trusted operator workstation in a maintenance window. These commands target the Workflows PostgreSQL database or MongoDB replica set. They do not support filesystem storage, contact Kubernetes or update a running service. The operator prepares keys. The companion tool lives in Workflows to share its [record storage](../../server/workflows/internal/recordset/recordset.go) and webhook layout without giving the certificate and token jobs database credentials.

1. Contain the incident first. Preserve evidence, take a consistent encrypted backup and separately protect the original raw vault key and execution keyring. Rehearse the entire procedure against an isolated restore. Never commit the generated files or store them in logs. Rotate exposed provider credentials separately.
2. From the repository root, build the tools. Use a new private directory on an encrypted volume outside the checkout. Provide the current 32-byte key as `old.key` and the Workflows database URL as `db.url` using the normal secret manager. Set the database name explicitly. These example commands use Bash.

```bash
umask 077
export PRIVATE=/path/to/private/incident
export DB=runloom_workflows
export DRIVER=postgres  # or mongodb
(cd tools/runloom-operator && go build -mod=vendor -o "$PRIVATE/operator" ./cmd/runloom-operator)
(cd server/workflows && go build -mod=vendor -o "$PRIVATE/vault" ./cmd/runloom-vault)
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
./vault "${args[@]}" --mode check
```

6. **The next command rewrites encrypted data.** Confirm the exact database name. The tool checks all records before writing, compares revisions per scope and verifies the persisted values. Counts include individual ciphertext fields for named secrets, database credentials, OAuth sessions, webhook signing keys including previous keys, and retained delivery payloads.

```bash
./vault "${args[@]}" --mode apply --confirm-offline "$DB" &&
  ./vault "${args[@]}" --mode verify
```

7. Require successful verification with the expected count and zero remaining. Mount `next/encryption-key` through `workflowSecrets.existingSecret` or the configured external secret provider. Keep the active execution keyring. Start both workloads. Check actual secret resolution, connection tests, webhook signing and historical run reads before resuming dispatch. Readiness alone cannot prove that the correct key is mounted.
8. If interrupted, keep services offline. There is no database-wide transaction. Fix the cause, then rerun the same check and apply with the same key pair. Already migrated fields are recognized by authenticated decryption. For rollback before reopening, restore the pre-migration database and matching original vault key together. Keep both execution keys since newer histories may already depend on them. After reopening, never restore an old snapshot over newer writes without reconciliation.
