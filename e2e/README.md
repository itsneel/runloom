# Live end-to-end verification

[Browse the test tree and all case IDs](catalog/README.md#test-tree) · [Runner checks](catalog/README.md#runner-checks) · [Maintain the catalog](#maintain-the-catalog)

Run the Make targets at the repository root. The launcher sends tracked files under `e2e/` over SSH to the Omarchy build Mac. It verifies the host, the Kind API endpoint, the local Helm development setting and a private port forward to Studio. It never builds or deploys application images. Keep the checkout trusted. Tests run with real local administrator privileges.

## Setup

1. Use the existing `runloom-local` cluster and `runloom` release. Leave port 4200 free on the build Mac. The Keycloak redirect origin is `http://localhost:4200`.
2. Install the repository Node and Go versions, npm, jq, Helm, kubectl, Kind and flock on the build Mac. Make sure the SSH account can run the tools noninteractively. The runner uses the public development bootstrap account from [local service verification](../scripts/services-smoke.mjs). For a changed password, set `RUNLOOM_E2E_LOCAL_PASSWORD` on the build host. Never pass credentials on the command line.
3. Run `make e2e-check`. This exercises the health endpoint and the real Keycloak authorization code flow with PKCE. The first check creates a dedicated team. Subsequent runs reuse its ID under `~/.local/state/runloom-e2e`. Reserve this team for synthetic tests only.

## Running suites

Use `make e2e-list` to see unique case IDs, modules and the smallest profile that includes each test. This lists cases without contacting the cluster. Run `make e2e-quick` for smoke plus selected regression cases. Run `make e2e` for all installed suites, `make e2e-smoke` for critical paths or `make e2e-failed` to replay failures from the last run. A module filter restricts the selected tests. An empty selection or an unfinished test fails the command. Test retries are explicit. A host lock serializes runs.

`make e2e-report` copies the latest single-file Allure report to the desktop checkout at `e2e/.results/index.html`. On the build host it prints the report path. Reports include a deployed image inventory. The private state directory contains prior results and history. Keep it local and remove old report directories when no longer needed.

## Suite and case IDs

Each case has a permanent ID. For example, `API-LGN` is the API authentication suite and `API-LGN-01` is its first case. The browser equivalent uses `UI-LGN`. The separate runner checks have `RUN-` IDs.

| Command | Selection |
| --- | --- |
| `make e2e-list` | All IDs, names, modules and profiles |
| `make e2e-list TEST_ID=API-LGN` | List the API authentication suite offline |
| `make e2e TEST_ID=API-LGN-01` | Run one API case |
| `make e2e TEST_ID=UI-LGN` | Run the browser authentication suite |

`TEST_ID` narrows the selected profile and module. IDs are uppercase. An empty match fails. Console results, failed-only reruns and Allure reports use the same case IDs. Existing reports retain their history keys.

When adding a case, assign the next unused number in the suite's `case-ids.txt` file. Leave the ID attached to its test when renaming or reordering it. Never recycle old numbers. The runner checks the registry before filtering cases.

## Maintain the catalog

Run `make install-hooks` once in a trusted clone. Git shares the Node checks and catalog hook with linked worktrees. See [the contribution guide](../CONTRIBUTING.md#formatting) for custom hook setup.

Stage your E2E changes and their ID mappings together. On commit the hook reads the staged files, generates the [catalog](catalog/README.md) with Node and stages the updated catalog. It leaves unrelated edits alone. If you have unstaged edits to the generated README, save them elsewhere before retrying. Edit the test sources, registries and [generator](catalog/generate.mjs) directly.

Run `make e2e-catalog` to regenerate from the working tree or `make e2e-catalog-check` to check for drift without writing. Both work offline without npm dependencies, a cluster or GitHub Actions.

## Cleanup and recovery

Each selected suite signs in, checks deployment health and verifies the reserved team. Setup retries outstanding cleanup before any tests start. Teardown runs after each suite, including on test failure. It signs in again, cleans up recorded fixtures and stops the command if any remain. The next suite waits for teardown to succeed.

The test workers record resource IDs in a private team-specific cleanup journal. A completed per-test cleanup removes the corresponding obligation. The runner deletes test drafts and retires published fixtures through Studio. The team, immutable releases, execution records, revoked credentials, audit history and local reports remain under normal retention rules.

After an interruption, the next setup retries outstanding work. Use `make e2e-cleanup` for immediate recovery without running tests. Wait for any outstanding edit leases to expire before retrying. A hard stop between server creation and recording a generated ID can require manual inspection of the reserved team. The runner never resets a database or purges an entire team.

## API tests

Run `make e2e-api` to exercise the deployed APIs without launching a browser. For example, `make e2e-api MODULE=consumer` runs only consumer cases. Other groups are `health`, `auth`, `workflows`, `workflow-builder`, `management`, `connections`, `webhooks`, `mcp`, `schedules` and `reviews`. The [API case registry](api/case-ids.txt) maps each ID to its scenario. The [case list](api/suite.mjs) marks the smoke subset.

The API suite tracks runs, schedules, projects, secrets, variables, webhook destinations, service accounts and personal MCP access. Test cleanup runs first. The suite retries pending removals and revocations, cancels unfinished test runs and restores personal access if the test enabled it. The journal contains identifiers, never credentials.

The consumer case (`API-CON-02`) starts a run with two tags. It uses the Studio session to check that Spotlight returns the same execution ID for a matching tag and excludes the run for an unrelated tag.

Tests use Go, Resty and Testify. They start real runs, publish versions, create temporary service accounts and personal MCP credentials, and exercise authorization boundaries. Revoked credentials and retired versions may remain visible. The webhook checks exercise configuration without sending to a remote destination. Connection listing does not probe cloud providers.

The extended suite uses [workflow authoring scenarios](api/authoring.mjs), [HTTP and MCP cases](api/interfaces.mjs) and [executed draft snapshots](api/execution.mjs). The authoring tests submit one definition per case to the deployed validator and check its response. They cover node fields, boundaries, references and branching. They do not establish delivery to a live provider. The execution cases start distinct Temporal runs, verify the terminal status and compare persisted outputs and execution IDs. The API runner limits parallel checks to four. Variable and MCP mutations use isolated names and restore test-team access on completion.

Use `MODULE=execution`, `MODULE=signals`, `MODULE=http`, `MODULE=files` or `MODULE=ai` to focus on these additional areas. A GitHub Actions run is unnecessary.

## Browser tests

Run `make e2e-ui` on the desktop to start Playwright on the build Mac. Run `make e2e-ui MODULE=workflow-builder` for just the editor or `make e2e-smoke MODULE=workflows` to exercise both API and browser smoke cases for workflows. See the [browser registry](ui/case-ids.txt) for IDs and [browser cases](ui/suite.mjs) for filters.

The default Chromium project uses Google Chrome at `/usr/bin/google-chrome-stable` when present. Otherwise install the matching Playwright Chromium browser. For optional `BROWSER=firefox` or `BROWSER=webkit`, install the corresponding Playwright browser and its operating system dependencies on the build Mac first. The suite does not install browsers or change the system.

The main journeys sign in through Keycloak in isolated browser contexts. The [browser catalog](ui/catalog.mjs) groups related cases by editor or management screen and signs in once per group. Each group restores the controls it changes or discards its test page. Two workers run concurrently. The [editor tests](ui/catalog.spec.ts) seed synthetic drafts through Studio APIs and use real browser controls to edit and publish. Tests also exercise run detail links, the review team screen and [management forms](ui/management.ts). The MCP group temporarily enables personal access for the synthetic team if necessary. The variable tests write synthetic values and remove them through the API. They leave external webhook delivery, real invitations, provider credentials and CSV imports untouched.

For a loading failure, run `make e2e TEST_ID=UI-LGN-02` to check the Studio manifest, remote entries and rendered Workflows and Connections pages. The Spotlight smoke case (`UI-WFL-27`) previews a node and opens it on the canvas. The quick profile also checks run links, the Lumi shortcut, retired workflows, Operations and canvas annotations. Use `make e2e TEST_ID=UI-BLD-250` to run JavaScript in the expanded Custom Code editor and verify that discarding the edit restores the original source.

Browser teardown releases edit leases and closes pages, even if restoring a form fails. The suite tracks synthetic variables, runs started for Run history and Spotlight and changes to personal MCP access for recovery.

On a failure after team selection, the runner attempts to capture a screenshot of Studio with input fields masked. Reports can still contain account details and test data. Keep them private. API credentials and browser login state are held in memory. Traces and video are off.

## Choosing a profile

| Command | Selection |
| --- | --- |
| `make e2e-smoke` | Critical paths |
| `make e2e-quick` | Smoke and selected regression cases |
| `make e2e` | All API and browser cases |

The [test tree](catalog/README.md#test-tree) shows counts by suite and profile. A case represents one independently reported scenario, including individual positive or negative parameter combinations. Replaying a case does not increase the catalog size. A validation case, a UI control interaction and a workflow execution exercise different parts of the system. For example, the HTTP timeout boundary cases submit real definitions to the validator without waiting 900 seconds or contacting another service.

The default development administrator and a temporary service account provide the identities for these checks. The suite does not provision a full set of real user roles, restart cluster services, inject network outages or benchmark concurrent load. The storage and external provider checks validate configuration without requiring live cloud credentials.

## Optional manual GitHub run

After the stack is merged, open Actions → Runloom E2E → Run workflow on protected `master`. Choose smoke, quick, API, UI or regression, plus a group and installed browser. The default runs smoke cases. Set the optional `test_id` to a suite or case ID to narrow the selection. Choose regression and all to select any case in the catalog. Empty group selections fail. The optional image ID must match one running container in the local namespace. This check does not establish that every deployed component matches the selected commit.

The workflow accepts owner dispatches only, uses the existing release approval gate and checks the initiating identity again on retries. It has no pull request, push or schedule trigger. It runs against the existing local installation. It does not deploy the checked-out revision or rebuild images.

A trusted self-hosted Linux x64 runner on the verified Omarchy build Mac must have the `runloom-build-mac` label and the local toolchain, browser and cluster access described above. Restrict the runner to this trusted workflow on protected master before registering it. A label alone does not restrict other jobs. If runner isolation is unavailable, keep using local Make commands. Do not expose the build Mac to untrusted pull requests.

The job summary shows suite setup, teardown, case IDs, names and outcomes. A missing teardown completion line or a failed job warrants checking the logs before treating the results as final. HTML reports and screenshots stay under the runner account on the build Mac. No report artifact is uploaded. The desktop report command reads from the SSH account, which needs to be the runner account to retrieve its reports.
