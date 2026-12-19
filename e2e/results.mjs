import { createHash, randomUUID } from "node:crypto";
import {
  existsSync,
  mkdirSync,
  writeFileSync,
  copyFileSync,
  readFileSync,
  renameSync,
} from "node:fs";
import { execFileSync } from "node:child_process";
import { join } from "node:path";

export function filter(target, module, state, selector = "") {
  const retry = target === "e2e-failed";
  const last = state + "/last.json";
  if (retry && !existsSync(last)) throw Error("No previous run");
  const failed = retry
    ? JSON.parse(readFileSync(last))
        .filter((t) => !t.ok)
        .map((t) => t.caseId ?? t.id)
    : [];
  if (retry && !failed.length) throw Error("No failed tests to rerun");
  return (suite, name, group, smoke, quick, caseId, suiteId) =>
    (!selector || selector === caseId || selector === suiteId) &&
    (!retry ||
      failed.includes(caseId) ||
      failed.includes(suite + "/" + name)) &&
    (module === "all" || group === module) &&
    (target !== "e2e-smoke" || smoke) &&
    (target !== "e2e-quick" || smoke || quick);
}

export function report(state, id, results) {
  const dir = join(state, id),
    raw = join(dir, "results");
  mkdirSync(raw, { recursive: true });
  for (const r of results) {
    const uuid = randomUUID();
    const historyId = createHash("sha256").update(r.id).digest("hex");
    const attachments = [];
    if (r.screenshot && existsSync(r.screenshot)) {
      const source = uuid + ".png";
      copyFileSync(r.screenshot, join(raw, source));
      attachments.push({
        name: "Failure screenshot",
        source,
        type: "image/png",
      });
    }
    const [suite, name] = r.id.split("/");
    const entry = {
      uuid,
      name: r.caseId + " " + name,
      historyId,
      fullName: r.id,
      testCaseId: r.caseId,
      status: r.ok ? "passed" : "failed",
      stage: "finished",
      start: r.start,
      stop: r.stop,
      labels: [
        { name: "suite", value: suite },
        { name: "subSuite", value: r.suiteId + " " + r.group },
        { name: "suiteId", value: r.suiteId },
        { name: "caseId", value: r.caseId },
      ],
      attachments,
      statusDetails: { message: r.issue || "" },
    };
    writeFileSync(join(raw, uuid + "-result.json"), JSON.stringify(entry));
  }
  writeFileSync(
    join(raw, "environment.properties"),
    "cluster=kind-runloom-local\nimages=" +
      JSON.parse(process.env.E2E_IMAGES)
        .map((i) => i.image)
        .join(", ") +
      "\n",
  );
  writeFileSync(join(dir, "images.json"), process.env.E2E_IMAGES);
  writeFileSync(
    join(state, "last.json"),
    JSON.stringify(
      results.map(({ id, suiteId, caseId, ok }) => ({
        id,
        suiteId,
        caseId,
        ok,
      })),
    ),
  );
  execFileSync(
    "node_modules/.bin/allure",
    [
      "generate",
      raw,
      "-c",
      "allurerc.mjs",
      "-o",
      dir + "/report",
      "--history-limit",
      "30",
    ],
    { stdio: "inherit" },
  );
  const html = [
    dir + "/report/index.html",
    dir + "/report/awesome/index.html",
  ].find(existsSync);
  if (!html) throw Error("Allure did not produce the HTML report");
  mkdirSync(state + "/latest", { recursive: true });
  copyFileSync(html, state + "/latest/new.html");
  renameSync(state + "/latest/new.html", state + "/latest/index.html");
  console.log("Report saved. Use make e2e-report to retrieve it.");
}
