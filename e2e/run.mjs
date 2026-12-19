import { randomUUID } from "node:crypto";
import { existsSync, mkdirSync, readFileSync } from "node:fs";
import { session } from "./session.mjs";
import { withSuite, cleanup } from "./lifecycle.mjs";
import { identify } from "./case-ids.mjs";
import { filter, report } from "./results.mjs";

const [target = "e2e", module = "all", browser = "chromium"] =
  process.argv.slice(2);
const state = process.env.E2E_STATE;
const id = "e2e-" + randomUUID().slice(0, 13);
const dir = state + "/" + id;
const results = [];
async function main() {
  const select = filter(target, module, state, process.env.TEST_ID);
  const suites = [];
  for (const suite of ["api", "ui"]) {
    if (
      (target === "e2e-api" && suite !== "api") ||
      (target === "e2e-ui" && suite !== "ui") ||
      target === "e2e-cleanup"
    )
      continue;
    if (!existsSync(suite + "/suite.mjs")) continue;
    const adapter = await import("./" + suite + "/suite.mjs");
    const registry = readFileSync(suite + "/case-ids.txt", "utf8");
    const cases = identify(suite, adapter.tests, registry).filter((t) =>
      select(suite, t.name, t.group, t.smoke, t.quick, t.caseId, t.suiteId),
    );
    if (cases.length) suites.push({ suite, adapter, cases });
  }
  if (!suites.length && target !== "e2e-cleanup" && target !== "e2e-check")
    throw Error("No matching tests");
  if (target === "e2e-list") {
    for (const { suite, cases } of suites) {
      for (const t of cases)
        console.log(
          t.caseId,
          suite + "/" + t.name,
          t.group,
          t.smoke ? "smoke" : t.quick ? "quick" : "regression",
        );
      console.log(suite, cases.length + " cases");
    }
    return;
  }
  let team;
  async function prepare() {
    const auth = await session(state);
    team ??= auth.E2E_TEAM;
    if (team !== auth.E2E_TEAM) throw Error("Test team changed during run");
    return {
      ...process.env,
      ...auth,
      E2E_RUN: id,
      E2E_DIR: dir,
      E2E_LEDGER: state + "/pending-" + team,
      E2E_BROWSER: browser,
    };
  }
  async function setup() {
    const env = await prepare();
    const recovered = await cleanup(env.E2E_LEDGER, env);
    if (recovered) console.log("Recovered", recovered, "pending fixtures");
    return env;
  }
  if (target === "e2e-check") {
    await prepare();
    return console.log(
      "Ready. Keycloak, Studio, health and test team verified.",
    );
  }
  if (target === "e2e-cleanup") {
    await setup();
    return;
  }
  let interrupted = false;
  for (const signal of ["SIGINT", "SIGTERM", "SIGHUP"])
    process.on(signal, () => {
      interrupted = true;
      process.exitCode = 1;
    });
  mkdirSync(dir);
  try {
    for (const { suite, adapter, cases } of suites) {
      if (interrupted) break;
      await withSuite(
        suite,
        setup,
        async (env) => {
          if (interrupted) return;
          const started = Date.now();
          let observed = [];
          try {
            console.log("Running", cases.length, suite, "scenarios");
            observed = await adapter.run(cases, env);
            const names = new Set(cases.map((c) => c.name));
            if (observed.some((r) => !names.delete(r.name))) {
              observed = [];
              throw Error("Unexpected or duplicate results");
            }
          } catch (error) {
            console.error(suite + " runner failed (" + error.name + ").");
          }
          for (const t of cases) {
            const actual = observed.find((r) => r.name === t.name) ?? {
              ok: false,
              issue: "Test did not finish",
            };
            const r = {
              ...actual,
              id: suite + "/" + t.name,
              suiteId: t.suiteId,
              caseId: t.caseId,
              group: t.group,
              start: actual.start ?? started,
              stop: actual.stop ?? Date.now(),
            };
            console.log(r.ok ? "PASS" : "FAIL", r.caseId, r.id, r.issue || "");
            results.push(r);
          }
        },
        async (env) => {
          // Obtain a fresh session for cleanup even if a long suite expired its own.
          const auth = await prepare();
          return cleanup(env.E2E_LEDGER, auth);
        },
      );
    }
  } finally {
    if (results.length) report(state, id, results);
  }
  console.log(
    results.filter((t) => t.ok).length + "/" + results.length + " passed",
  );
  if (results.some((r) => !r.ok)) process.exitCode = 1;
}
main().catch((error) => {
  console.error(
    "E2E failed:",
    error.message.split("\n")[0].replace(/https?:\S+/g, "[URL]"),
  );
  process.exitCode = 1;
});
