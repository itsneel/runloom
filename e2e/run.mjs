import { randomUUID } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { session, base } from "./session.mjs";
import { filter, report } from "./results.mjs";

const [target = "e2e", module = "all", browser = "chromium"] =
  process.argv.slice(2);
const state = process.env.E2E_STATE;
const id = "e2e-" + randomUUID().slice(0, 13);
const dir = state + "/" + id;
const results = [];
async function main() {
  const select = filter(target, module, state);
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
    const names = new Set();
    for (const t of adapter.tests) {
      if (!/^[A-Za-z][A-Za-z0-9_]*$/.test(t.name) || names.has(t.name))
        throw Error("Invalid or repeated test ID in " + suite + ": " + t.name);
      names.add(t.name);
    }
    const cases = adapter.tests.filter((t) =>
      select(suite, t.name, t.group, t.smoke, t.quick),
    );
    if (cases.length) suites.push({ suite, adapter, cases });
  }
  if (!suites.length && target !== "e2e-cleanup" && target !== "e2e-check")
    throw Error("No matching tests");
  if (target === "e2e-list") {
    for (const { suite, cases } of suites) {
      for (const t of cases)
        console.log(
          suite + "/" + t.name,
          t.group,
          t.smoke ? "smoke" : t.quick ? "quick" : "regression",
        );
      console.log(suite, cases.length + " cases");
    }
    return;
  }
  const auth = await session(state);
  let signedAt = Date.now();
  async function renew(force = false) {
    if (!force && Date.now() - signedAt < 120000) return;
    const fresh = await session(state);
    if (fresh.E2E_TEAM !== auth.E2E_TEAM)
      throw Error("Test team changed during run");
    headers.Authorization = auth.E2E_AUTH = fresh.E2E_AUTH;
    signedAt = Date.now();
  }
  const headers = {
    Authorization: auth.E2E_AUTH,
    "X-Runloom-Team": auth.E2E_TEAM,
    "Content-Type": "application/json",
  };
  if (target === "e2e-check")
    return console.log(
      "Ready. Keycloak, Studio, health and test team verified.",
    );
  const ledger = state + "/pending-" + auth.E2E_TEAM;
  // Only IDs journaled by these tests are eligible. Never scan or purge another team.
  async function cleanup() {
    if (!existsSync(ledger)) return;
    await renew();
    const pending = [];
    for (const entry of new Set(
      readFileSync(ledger, "utf8").split("\n").filter(Boolean),
    )) {
      if (!/^e2e-[a-f0-9-]{13}-[a-z0-9-]+$/.test(entry))
        throw Error("Invalid E2E journal entry");
      const url = base + "/api/v1/studio/definitions/" + entry;
      const send = (method, suffix = "", body) =>
        fetch(url + suffix, {
          method,
          headers,
          body,
          redirect: "error",
          signal: AbortSignal.timeout(15000),
        });
      const deleted = await send("DELETE");
      if (deleted.ok || deleted.status === 404) continue;
      // The API preserves immutable releases. Retire only the first test release.
      if (
        deleted.status === 409 &&
        (await send("POST", "/retire", JSON.stringify({ through_version: 1 })))
          .ok
      )
        continue;
      pending.push(entry);
    }
    writeFileSync(ledger, pending.join("\n") + (pending.length ? "\n" : ""));
    if (pending.length)
      throw Error(
        "Cleanup incomplete. Retry make e2e-cleanup when test locks expire.",
      );
  }
  if (target === "e2e-cleanup") return cleanup();
  mkdirSync(dir);
  const env = {
    ...process.env,
    ...auth,
    E2E_RUN: id,
    E2E_DIR: dir,
    E2E_LEDGER: ledger,
    E2E_BROWSER: browser,
  };
  try {
    for (const { suite, adapter, cases } of suites) {
      const started = Date.now();
      let observed = [];
      try {
        // Each suite starts with a fresh token, independent of the previous suite duration.
        await renew(results.length > 0);
        console.log("Running", cases.length, suite, "scenarios");
        observed = await adapter.run(cases, { ...env, ...auth });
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
          group: t.group,
          start: actual.start ?? started,
          stop: actual.stop ?? Date.now(),
        };
        console.log(r.ok ? "PASS" : "FAIL", r.id, r.issue || "");
        results.push(r);
      }
    }
  } finally {
    try {
      await cleanup();
    } finally {
      report(state, id, results);
    }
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
