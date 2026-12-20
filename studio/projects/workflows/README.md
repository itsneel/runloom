# Runloom workflows application

The Workflows landing page is a project-scoped dashboard, not an automatically opened editor. It lists names, IDs, published versions (and published main/child kind), and whether a saved draft exists. Search by name or ID, or filter for published workflows and saved drafts. Those states can overlap. Selecting a project only changes the list; choose the **Details** arrow in the Actions column to load a workflow into the read-only builder, then **Edit workflow** to reserve editing. **New workflow** opens a new draft. **Back to workflows** releases the edit lease and asks before discarding unsaved changes. Refreshing the Workflows page returns to the dashboard. The list uses summary metadata without fetching individual workflow definitions or run payloads.

Hover over an action or focus it with the keyboard to see its label. Choose **Publish history** (the circle on a line) to see published versions, newest first, with each recorded publish message, publisher, time, and commit ID. Press Escape to return to the same row.

[Workflow row actions](docs/images/workflow-row-actions.png) · [Publish history](docs/images/workflow-publish-history.png)

**Active** is the default tab. To permanently retire a saved workflow, open **Details → Edit workflow → Retire workflow**. Save pending edits first. Enter an audit reason and type `retire/` followed by the exact saved name. This cannot be undone. Any active parent that references the child in its saved draft or any published version blocks retirement. Retiring a parent leaves children active.

The **Retired** tab keeps read-only access to the workflow and history. You can duplicate a retired workflow into a new draft and export its published releases. Existing runs can finish. See [the retirement rules](../../../docs/json-contract.md#permanently-retire-a-workflow).

[Confirmation dialog](docs/images/permanent-retirement.png) · [Retired workflows](docs/images/retired-workflows.png)

Dashboard regression checks live in `tests/workflow-dashboard.test.mjs` and `tests/dashboard.browser.mjs`. `npm test` runs the filtering checks. Run the browser script against a federated development host using `RUNLOOM_UI_URL`, `RUNLOOM_PLAYWRIGHT_MODULE` and optionally `RUNLOOM_CHROME`; the repository's `make test-ui-browser` includes it. With `RUNLOOM_DASHBOARD_LIVE_LOGIN=1`, it can also verify a local production build using the public local admin defaults, then mock workflow APIs for isolated interaction checks. It never saves definitions or starts runs.

Independent Angular application for workflow authoring, versions, schedules and run inspection. This directory is a complete repository boundary: it owns its dependencies, lockfile, tests, Angular/TypeScript/Webpack configuration, Dockerfile and output directory. It imports no host or management source.

## Custom Code editor

Use **Expand editor** on a Custom Code node to work with JavaScript, test a temporary input and inspect the output together. See [the editor guide](../../../docs/custom-code.md#edit-and-test-on-the-canvas) for shortcuts, run samples, Lumi and draft saving.

![Expanded Custom Code editor over the workflow canvas](docs/images/custom-code-editor.png)

## Try a workflow example

Open a project where you can create workflows. Choose an **Example**, check **Setup and sample data** and select **Try a new workflow**. Standalone examples open as new, unsaved drafts with test input filled in. Review the steps and save before testing. A test can call external services and incur model charges.

![Document summary selected on the Workflows dashboard](docs/images/workflow-examples.png)

**Invoice discrepancy review** saves a draft for your chosen review group. **Parallel child workflows** asks before publishing a new greeting child and saving the parent draft. These guided actions use reviewed, bundled definitions. For other releases that need dependency mapping, ask a team administrator to use **Import release**.

Studio starts with a local list of example names and descriptions. Choose **Refresh examples** to fetch the [public catalogue](https://github.com/itsneel/runloom-workflows/blob/master/catalog.json) after contributors add or update examples. Studio keeps the refreshed list in memory across project visits. Reloading the page starts from the local list again. A failed refresh leaves the existing list in place.

Only **Invoice discrepancy review** and **Parallel child workflows** include their workflow definitions and test inputs for use when GitHub is unreachable. For other examples, **Try a new workflow** downloads the selected release and test input and checks both against the catalogue. The **Try an example** shortcut in an empty project downloads the greeting. Studio still needs its own services to save and test workflows.

The bundled examples come from [runloom-workflows at 71fddc30](https://github.com/itsneel/runloom-workflows/tree/71fddc30f1ffb9015445bddd3b5f90b7c53eaa3a) under the [Apache License 2.0](LICENSE). To update the local list and the two offline copies, run `node scripts/sync-guided-examples.mjs /path/to/runloom-workflows` here against a reviewed library checkout, inspect the generated changes and run `npm test`. Adding ordinary public examples requires no Studio changes.

## Commands

Use Node.js 26.14.0 (`nvm install` and `nvm use`). From this directory:

```sh
npm ci
npm test
npm run build
npm start
docker build -t runloom-workflows-ui:local .
```

The development server defaults to port 4201. Output is `dist/browser/`, including `remoteEntry.json`. Neither the host, management project nor platform library source is needed for any command. `npm test` checks independent source/configuration boundaries, external HTML/SCSS files and nested graph helpers.

The canvas supports free node positioning, background panning, pointer-centred zoom, fit to view and automatic arrangement. Positions save as optional `layout.positions` authoring metadata; moving a card does not change execution order. Nested Parallel paths and Decision routes, branch management, explicit execution-path moves and subtree duplication use the structured JSON contract, not arbitrary edges or cycles. Graph logic, template and styles live separately in `src/app/features/builder/components/canvas/workflow-graph.component.ts`, `src/app/features/builder/components/canvas/workflow-graph.component.html` and `src/app/features/builder/components/canvas/workflow-graph.component.scss`. Upgrade the API before deploying this UI so saved layout metadata is accepted. When working in the full Runloom checkout, `make test-ui-browser` includes graph interaction and save/reopen checks against a development host with mocked APIs.

## Source hierarchy

```text
src/
  main.ts, index.html
  app/
    bootstrap.ts
    federation/entry.ts
    core/
      api/workflow-api.service.ts
      models/workflow.types.ts, prompt.types.ts
    features/
      dashboard/
        workflow-dashboard.component.{ts,html,scss}
        workflow-dashboard.model.ts
      builder/
        workflow-builder.component.{ts,html,scss}
        model/workflow-tree.ts
        components/
          canvas/
          code-editor/
          prompt-editor/
      runs/components/run-costs/
    shared/components/variable-editor/
tests/
```

The builder feature owns authoring and its private editors/canvas. Domain contracts and API access live in core. The typed-variable editor is app-shared UI; the run-cost component belongs to run inspection. All component folders contain separate `.component.ts`, `.component.html` and `.component.scss` files. Tests remain in this project's `tests/`, not mixed into production source.

`app/federation/entry.ts` preserves the public `./Application` export. This is a standalone-component application, not an NgModule tree. The host owns navigation; no duplicate remote router or empty route/module files are introduced. Lazy-loading changes are separate from this source-layout change. Core/shared must not import features, and features must not import host/layout implementations. `npm test` checks these boundaries and resolves relative imports.

## Runtime integration and releases

The runtime host loads `./Application` from this application's Native Federation entry after authenticating. The direct URL shows an Angular availability screen; authenticated workflow features require the host-provided session/context. Requests use relative `/api` URLs on the host origin. Publish this asset server independently; the host maps `/remotes/workflows/` to it through a reverse proxy. Missing assets return 404, never SPA HTML. The container listens on 8080 and exposes `/healthz`.

The only first-party package dependency is the compiled `@runloom/studio-platform` release vendored inside this repository. Install an updated tarball explicitly and commit its manifest, lockfile and artifact. Never link another project's source or invoke the library build during application builds. The same package can be installed from an npm registry when available.

Angular/RxJS/platform singletons and the exported numeric contract version are runtime compatibility requirements, not build-time project references. Preserve compatible public contracts for independent deployment; breaking changes require coordination. Only the host initializes authentication. Tokens and one-time secrets are not persisted in browser storage.

Build and push this image alone to release it. Retain old hashed chunks for active sessions. Use end-to-end host/remote tests before promoting a new version; local tests do not establish integration compatibility. No build publishes packages or deploys automatically.
