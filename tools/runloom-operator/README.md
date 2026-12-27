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
