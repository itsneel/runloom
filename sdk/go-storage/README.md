# Runloom Go storage SDK

The `mongodb` package configures application storage for Auth, Assistant, Management, Workflows and Worker. A service calls `mongodb.Validate` with its configured limits at startup and `mongodb.Connect(uri, appName, config.Value)` once per application database. The configuration lookup reads the service's mounted settings or native environment. The SDK never reads credentials from the environment itself.

The service owns its client, initializes its collections and indexes, and calls `Disconnect` at shutdown. If initialization fails, `mongodb.CloseOnError` disconnects the client and preserves the original error. Team stores borrow the client and keep their own collection prefixes. Workflow database nodes use separate destination credentials and connection policies.

| Setting | Default | Accepted values |
| --- | --- | --- |
| `RUNLOOM_MONGODB_MAX_POOL_SIZE` | 5 | 1–5 per MongoDB server, excluding driver monitoring connections |
| `RUNLOOM_MONGODB_MAX_IDLE_TIME_SECONDS` | 60 | 1–86400 seconds |

A shorter positive `maxIdleTimeMS` or lower positive `maxPoolSize` in the database URL takes precedence. An explicit `appName` is preserved. The driver closes idle connections during maintenance or checkout and reconnects on demand.

Run `make test` in this directory with Go 1.27.5 or newer. Set `RUNLOOM_TEST_MONGODB_URL` to a disposable MongoDB server to include live saturation and idle-reconnection tests.

## PostgreSQL

The `postgres` package opens pools for each storage role. Services own their table definitions and close their pools. Team pools create a dedicated schema and use it as their search path. The shared pool policy does not change database node connections.

| Function | Maximum open connections per pool | Idle connections |
| --- | --- | --- |
| `OpenAccess` | 4 | Go SQL defaults |
| `OpenConsumer` | 16 | Go SQL defaults |
| `OpenStore` | 20 | Up to 5 for 5 minutes |
| `OpenTeam` | 4 | Up to 1 for 5 minutes |
| `OpenNative` | Native pgx settings | Native pgx settings |

Set `RUNLOOM_TEST_POSTGRES_URL` to a disposable PostgreSQL database to test team schema isolation. The test creates and drops two temporary schemas.
