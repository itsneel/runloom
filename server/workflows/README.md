# Runloom Workflows

Independent Go service for workflow definitions, execution, schedules, secrets, and the Temporal worker. Build from this directory with `make build` or `docker build -t runloom-workflows .`.

## Testing

Run `make test` or `make race` in this directory. Both targets prepare the workflow examples, schedule schema and pricing sample in `testdata/`. Edit those inputs in the repository's `examples/`, `spec/` and `deploy/` directories. The workflow schema fixture, API guide fixture and replay histories remain local to the service.

Before running Go tests or Node test scripts directly, or copying the service into an isolated directory, run `make sync-workflow-testdata` from the repository root. Include the ignored files under `server/workflows/testdata/` in the copy. The prepared directory can run tests offline.

Auth and Management are HTTP dependencies only. Their source trees are not build inputs. The authentication SDK is pinned and vendored; it is developed and released independently from `sdk/go-auth`.
