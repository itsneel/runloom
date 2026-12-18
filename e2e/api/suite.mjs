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
].map(([name, group, smoke]) => ({ name, group, smoke }));

export function run(cases, env) {
  const pattern = "^Test(" + cases.map((t) => t.name).join("|") + ")$";
  const child = spawnSync(
    "go",
    [
      "test",
      "-mod=readonly",
      "-count=1",
      "-json",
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
    if (e.Test.includes("/") && e.Action !== "output") continue;
    const name = e.Test.slice(4).split("/")[0];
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
