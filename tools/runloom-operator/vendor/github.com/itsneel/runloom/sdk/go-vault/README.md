# Runloom Go vault SDK

Workflows and the operator use this module to read the same persisted data. The root package provides the vault cipher, authenticated record contexts and webhook bucket layout. The `recordset` subpackage provides revision-checked reads and writes for PostgreSQL and MongoDB.

Callers own authorization, tenant selection, database connections and key management. Pass the original record context to `Open` and `Seal`. Keep the legacy origin when reading older secrets. Changing the context or bucket layout can make existing records unreadable.

Run `make test` from this directory. Follow the [SDK release instructions](../../CONTRIBUTING.md) to update both consumers when this module changes.
