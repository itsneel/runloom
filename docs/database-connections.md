# Database connections and nodes

## 1. Create a connection

Open **Management → Connections** (`/management/connections`) and select **Add connection**. A team editor or admin chooses MongoDB, PostgreSQL, MySQL or Supabase, enters the host, port, database and username, then saves the password. Use a dedicated, least-privilege database account. Supabase uses a PostgreSQL direct or session-pooler connection and its database password, not a Supabase REST API key.

For hosted Supabase, use the hostname shown in the project’s Connect panel, keep **Verify TLS certificate** enabled, and leave **Root CA certificate (optional)** blank. Runloom includes Supabase’s public database CA for hosted direct and pooler endpoints. Existing saved connections use it automatically. Test, schema discovery and workflow runs all verify the server hostname and certificate chain. For a self-hosted PostgreSQL endpoint using a private CA, a team admin can paste that CA’s public PEM certificate into the saved connection and select **Save connection**. Clearing the field restores default trust. [Supabase database connection guidance](https://supabase.com/docs/guides/integrations/build-a-supabase-oauth-integration/database-token-access-for-trusted-partners#step-4-connect)

Passwords are encrypted using the existing workflow-secret key and are never returned by the API. Editing without a password preserves the existing one; entering a replacement rotates it. Studio generates a team-local ID when you create a connection. You select it by name, and renaming it preserves the ID. A workflow stores only the connection ID. Changing settings affects future invocations, including published workflows; disabling or deleting prevents future use but does not roll back completed or in-flight queries.

Saving an enabled connection automatically tests the saved settings. A successful save with a failed test stays saved; the error explains the failure. A team admin can correct the saved settings and test again. Disabled connections are saved without testing. A passing test confirms connectivity/authentication, not every query permission; use Schema and a database-node test to check those. For MongoDB, Authentication database must be the database where the user was created; blank means `admin`, not the data database. MongoDB does not distinguish a wrong authentication database from a wrong username/password, so authentication errors explain all three possibilities. Driver errors are mapped to credential-free authentication, permission, missing database, DNS, refused connection, timeout or TLS messages; raw driver text is never returned.

Team members can list connection metadata. Editors and admins can test connections, discover schemas and use connections in workflows. Editors and admins can create connections. Editing or deleting an existing connection requires team admin access. Organization owners/admins inherit team-admin access. Consumer credentials cannot manage or discover connections. Save/delete operations create audit events without credentials. Test/schema calls do not create database writes, but schema discovery reads metadata and, for MongoDB, samples documents.

## 2. Choose permissions

| Access | Operations |
| --- | --- |
| Read only (default) | Guided reads, MongoDB read aggregation, SQL starting with `SELECT` in a read-only transaction |
| Read and write | Guided insert/update/delete plus the read operations |
| SQL and schema changes | The above plus arbitrary single SQL statements, including `CREATE TABLE`, `ALTER TABLE` and raw SQL writes |

Permissions narrow the connector surface, not the database user's underlying privileges. Always enforce appropriate grants, row-level security and resource limits in the database. Do not connect as a database administrator. MySQL DDL can commit implicitly. Read-only transactions are not a sandbox for privileged functions or all external side effects. For MongoDB, create collections by inserting documents; arbitrary database/admin commands and server-side JavaScript are not supported.

## 3. Build a Database node

1. Add **Database** from the workflow node library and choose a saved connection.
2. Select an operation. For guided operations, click **Discover schema**, select a table/collection, and map the discovered fields. A literal, JSON value or `${input.customer}` / `${steps.previous.output.field}` reference can be used. Blank mapped fields are omitted; enter `null` for an explicit null. Manual field mapping is available in JSON.
3. Supply equality filters for reads, updates and deletes. Updates/deletes require a nonempty filter and affect **all** matching records. `Maximum returned records` does not limit write effects. Put destructive operations behind an Approval node when appropriate.
4. For SQL, use `$1`, `$2` for PostgreSQL/Supabase or `?` for MySQL, with the matching values in `parameters`. Workflow expressions are allowed in parameter values, never in SQL text, table/schema identifiers or connection IDs. One statement per node; omit semicolons. Read-only/raw read queries must start with `SELECT`; CTE queries require schema access in this first version.
5. For MongoDB aggregation, enter `pipeline` JSON. Supported stages are `$match`, `$project`, `$group`, `$sort`, `$limit`, `$skip`, `$unwind`, `$count`, `$addFields`, `$set`, `$unset`, `$replaceRoot` and `$replaceWith`. Write stages and server-side JavaScript are rejected. Basic `filter` is equality-only; use `$match` in a pipeline for richer read predicates.
6. Save the draft and use **Test workflow**. Tests execute real queries and writes; publishing is not required. Invalid drafts remain saveable, but invalid definitions cannot publish. Malformed editor JSON must be corrected or discarded before saving because it cannot represent a workflow definition.

SQL discovery reads `information_schema`, bounded to 2,000 columns and supported identifiers. MongoDB discovers up to 100 collections and samples five documents per collection. Its displayed fields are inferred, not enforced validators or a complete collection schema. Empty collections may show no fields. Guided identifiers support ASCII letters, digits and underscores, starting with a letter/underscore, up to 63 characters. Use SQL mode for other SQL identifiers.

## 4. Output and failure rules

The node returns `rows`, `affected` and `truncated`. SQL 64-bit integers and byte/decimal values are returned as strings to avoid JavaScript integer precision loss. Guided writes return an affected count; SQL mode reports rows (for example `RETURNING`) but does not promise an affected count for non-row-returning statements. MongoDB results are JSON-serialized BSON values, not a lossless Extended JSON round trip. Types such as ObjectId cannot be reconstructed from plain string equality filters in this first version.

The default returned-row limit is 100; maximum 1,000. Output is limited to 256 KiB, configuration to 64 KiB, SQL text to 32 KiB. At most eight connector calls run concurrently per API/worker process. A call has a 20-second database deadline (connection tests: eight seconds), within a 25-second activity timeout and 60-second scheduling deadline. The activity has one attempt; MongoDB driver retries are disabled. These bounds do not replace database-side memory/query limits.

Timeout/cancellation or a missing acknowledgement does **not** prove that a write was rolled back. Inspect the external database before retrying or restarting. Use unique business keys or idempotent SQL for writes. Runloom does not provide exactly-once external database effects. Individual nodes use separate connections/transactions; there is no transaction spanning nodes.

Passwords are resolved only inside activities, not passed through Temporal inputs. Returned values are redacted using the existing sensitive-key rules and exact credential matching before activity completion. Arbitrary query results can still contain sensitive business data; select only required fields and apply the platform's access, retention and output-redaction controls. Do not embed passwords in query text, parameters, workflow inputs or examples.

## 5. Operator configuration

Both the Workflows API and worker need the existing workflow-secret encryption key and outbound network access. Public database endpoints require verified TLS using the container/system trust store. Self-signed certificates/custom CA upload are not supported. Private, loopback or plaintext destinations require exact `host:port` operator approval; redirects through MongoDB replica-set members must also satisfy that policy. Link-local/metadata destinations and the configured Runloom storage endpoint (including DNS aliases) are blocked. Never approve other Runloom infrastructure databases; use network egress policy as an additional boundary.

Database and vector connections also reject [reserved Runloom hosts and addresses](helm-values.md#private-https-destinations), even with operator approval. For an explicitly approved local database, use a literal loopback address such as `127.0.0.1:5432` in both the connection and the operator list. A hostname resolving to loopback, including `localhost`, is rejected. Check existing connections before upgrading.

Helm configuration (mounted into Workflows and worker only):

```yaml
databaseConnections:
  allowedAddresses:
    - reporting-db.example.internal:5432
```

Compose setup reads `compose/config/database-connections.yaml` and includes it in generated Workflows/worker configuration. Set `RUNLOOM_DATABASE_NODE_ALLOWED_ADDRESSES` there to a comma-separated list of exact destinations, then run your existing Compose setup command. Native deployments may supply the same key in their mounted application YAML. Configuration changes require restart. Inside containers, `localhost` refers to that container, not the host; use an explicitly approved reachable hostname such as `host.docker.internal` for a host-side fixture.

The API is documented in the **Connections** operations of the Studio Swagger/OpenAPI document. No connection-management routes are added to the consumer execution API.

## 6. Verification

`make test-database-connections` starts isolated, resource-limited PostgreSQL, MongoDB replica-set and MySQL fixtures, runs live CRUD, discovery, permission, parameter-binding and encrypted-persistence checks, then removes those exact containers and their temporary data. It does not start or modify the Runloom application stack. Images must be available or pullable. The Supabase provider path is exercised against PostgreSQL; hosted Supabase TLS/network/pooler behavior requires a real Supabase test project.

See the [JSON contract](json-contract.md), [workflow schema](../spec/workflow.schema.json), [example](../examples/database-query.json), and [external API/secret guide](api-nodes-and-secrets.md).

## Vector databases for AI steps

In Runloom Studio, open **Connections**, add a connection and select Qdrant, Pinecone or pgvector. Use the host without a URL scheme. Enter the collection name for Qdrant, the index host and display name for Pinecone, or a database and username for pgvector. All three require verified TLS. The API and worker use the database destination policy. Vector connections share the team's database quota. Editors can create and test connections. Admins can rotate credentials or disable them. Create a new connection to change the destination.

Use a dedicated collection, index or database role. Test checks the collection, index statistics or table shape. For an existing vector dataset, store a string `text`, a `source` label and `runloom_scope` equal to the Runloom team UUID in each record's metadata. Pinecone also uses that UUID as its namespace. Qdrant uses the point payload. Use one dense embedding model and matching dimensions for indexing and querying. For pgvector, prepare this table with the extension installed and put the UUID in both scope and metadata.

```sql
CREATE TABLE public.runloom_vectors (
  scope text NOT NULL, id text NOT NULL, metadata jsonb NOT NULL,
  embedding vector(1536) NOT NULL, PRIMARY KEY (scope, id)
);
```

In an LLM node, choose **Vector search**, supply an expression returning a numeric embedding and select 1–10 passages. An optional exact string filter narrows results. JSON supports up to ten filters combined with AND. The worker adds matching text to the model prompt. The model provider receives those passages and run output includes them under `sources`. Only index content that the whole team and model provider may receive. A provider or dimension error fails the step.

Example LLM step with an input vector of the same dimension as the index.

```json
{"id":"answer","type":"llm","model":"default","prompt":"Summarize the refund rules","vector_search":{"connection_id":"docs","embedding":"${input.embedding}","limit":3,"filter":{"topic":"refunds"}}}
```

## Knowledge bases

Runloom indexes a document when a team admin uploads it. When a workflow asks a question, the LLM node searches the same vector database and checks which passages the team can still access before sending them to the language model.

![Document indexing and question retrieval converge at vector search. The model receives authorized passages and the prompt, and the node returns an answer with sources.](diagrams/knowledge-base.svg)

Each vector connection can also hold a separate team knowledge base. This mode creates embeddings for plain text and Markdown. It uses OpenAI text-embedding-3-small with 1,536 dimensions. Use a dense index with that dimension. For Qdrant use an unnamed vector with cosine distance. Give the connection permission to add, query and delete points. For pgvector, use the table above with SELECT, INSERT and DELETE permissions.

1. Save an OpenAI API key as the team secret `knowledge-openai`. Both the API and worker need outbound access to the OpenAI embeddings endpoint and the vector store.
2. As a team admin, open **Connections → Vector databases** and choose the knowledge base action on the row. Choose a UTF-8 .txt or .md file and click **Index document**. Use a unique name, up to 120 bytes. Each base supports 100 documents up to 64,000 bytes each. Runloom splits text into passages of up to 1,500 characters, embeds them, and stores the text and vectors at the selected destination.
3. In an LLM node choose the vector connection, set **Retrieval mode** to **Knowledge base**, enter the search question or an input expression, and select the number of passages. Configure the prompt separately. For example, set the prompt to `Answer ${input.question} using only the supplied passages`. The question, unlike an existing vector search, does not require an embedding input.
4. Test the workflow. Look for `sources` in the node output. Each entry contains the document name, matching text and score. A failed search or no authorized passages stops the step. An index may take time to reflect new data.

Indexing sends document text to OpenAI. Searching sends the question to OpenAI and matching passages to the configured language model. These calls can incur charges, including during tests. Embedding charges are outside Runloom's language model usage totals. Use documents approved for the entire team. Editors can list documents and use them in workflows. Keep credentials and sensitive personal data out of these files.

To revoke access, a team admin removes the document. Only ready records are eligible for retrieval. Removal excludes the document before deleting its points. If cleanup fails, retry removal from the same row. An interrupted indexing operation can be removed after two minutes. Disabling the connection suspends all retrieval but retains data. Remove all documents before deleting the connection. Removal does not erase past run outputs or recall requests already sent to a provider.
