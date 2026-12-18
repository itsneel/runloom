import { execution } from "./execution.mjs";
import { interfaces } from "./interfaces.mjs";
import { writeFileSync } from "node:fs";
import { authoring } from "./authoring.mjs";
import { spawnSync } from "node:child_process";
export const tests = [
  ["ConsumerContract", "consumer"],
  ["ReadOnlyConnections", "connections"],
  ["DuplicateStartIsolation", "workflows"],
  ["Consumer", "consumer", true],
  ["MCP", "mcp"],
  ["Webhooks", "webhooks"],
  ["Schedule", "schedules"],
  ["Approval", "reviews"],
  ["Termination", "workflows"],
  ["Health", "health", true],
  ["AuthBoundary", "auth", true],
  ["PublishRunHistory", "workflows", true],
  ["InvalidDraft", "workflows"],
  ["EditingLease", "workflow-builder"],
  ["CallbackSignalResume", "workflows"],
  ["RetireWhilePaused", "workflows"],
  ["Projects", "management"],
  ["Variables", "management"],
  ["Secrets", "management", true],
].map(([name, group, smoke]) => ({ name, group, smoke, quick: true }));
tests.push(...authoring, ...interfaces, ...execution);
const smokeNames = new Set([
  "Approval",
  "EditingLease",
  "Termination",
  "Variables",
  "MCP",
  "Schedule",
  "Webhooks",
  "CallbackSignalResume",
  "Projects",
  "Run_Greater",
  "Run_Approval",
  "Run_Reject",
  "Code_Sum",
  "Accept_http_Basic",
  "McpContract_activity",
]);
for (const test of tests) if (smokeNames.has(test.name)) test.smoke = true;

export function run(cases, env) {
  const matrix = cases.filter((t) => t.kind);
  const plain = cases.filter((t) => !t.kind).map((t) => t.name);
  if (matrix.length) {
    env.E2E_CASES = env.E2E_DIR + "/cases.json";
    writeFileSync(env.E2E_CASES, JSON.stringify(matrix), { mode: 0o600 });
    plain.push("Matrix");
  }
  const pattern = "^Test(" + plain.join("|") + ")$";
  const child = spawnSync(
    "go",
    [
      "test",
      "-mod=readonly",
      "-count=1",
      "-json",
      "-parallel=4",
      "-run",
      pattern,
      "-timeout=5m",
      ".",
    ],
    {
      cwd: "api",
      encoding: "utf8",
      env,
      timeout: 330000,
      maxBuffer: 8 * 1024 * 1024,
    },
  );
  const data = new Map();
  for (const line of child.stdout?.trim().split("\n") || []) {
    if (!line.startsWith("{")) continue;
    const e = JSON.parse(line);
    if (!e.Test) continue;
    const nested = e.Test.startsWith("TestMatrix/");
    if (
      e.Test === "TestMatrix" ||
      (!nested && e.Test.includes("/") && e.Action !== "output")
    )
      continue;
    const name = nested ? e.Test.split("/")[1] : e.Test.slice(4).split("/")[0];
    if (e.Action === "run") data.set(name, { name, start: Date.parse(e.Time) });
    const row = data.get(name);
    if (!row) continue;
    if (e.Action === "output") {
      const msg = e.Output.trim().replace(/[^ ]*\/([a-z_]+_test\.go:)/g, "$1");
      if (/(_test\.go:\d+|^Error:)/.test(msg) && msg.length < 220)
        row.issue = (row.issue || "") + msg + " ";
    }
    if (["pass", "fail", "skip"].includes(e.Action)) {
      row.stop = Date.parse(e.Time);
      row.ok = e.Action === "pass";
      if (row.ok) delete row.issue;
    }
  }
  if (child.status !== 0 && ![...data.values()].some((t) => t.ok === false)) {
    console.error(
      "Go test failed before completion",
      child.error?.code || child.status,
    );
    throw Error("Go execution failed");
  }
  return [...data.values()].filter((t) => t.stop);
}
