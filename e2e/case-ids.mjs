// The committed registry assigns the numbers. Discovery order and test filters
// must never change a case ID or give a removed case's number to a new test.
const codes = {
  auth: "LGN",
  health: "HLT",
  workflows: "WFL",
  "workflow-builder": "BLD",
  consumer: "CON",
  management: "MGT",
  mcp: "MCP",
  schedules: "SCH",
  webhooks: "WHK",
  connections: "CNN",
  files: "FIL",
  signals: "SIG",
  reviews: "REV",
  ai: "AIM",
  execution: "EXE",
  http: "HTP",
};

export function identify(suite, tests, registry) {
  const ids = new Set();
  const byName = new Map();
  for (const row of registry.trim().split(/\r?\n/)) {
    const [id, name, ...extra] = row.trim().split(/\s+/);
    if (
      !/^[A-Za-z][A-Za-z0-9_]*$/.test(name ?? "") ||
      extra.length ||
      !/^(API|UI)-[A-Z]{3}-(?:0[1-9]|[1-9][0-9]+)$/.test(id) ||
      ids.has(id) ||
      byName.has(name)
    )
      throw Error("Invalid or duplicate E2E mapping: " + row);
    ids.add(id);
    byName.set(name, id);
  }
  const cases = tests.map((t) => {
    const caseId = byName.get(t.name);
    const suiteId = suite.toUpperCase() + "-" + codes[t.group];
    if (!caseId?.startsWith(suiteId + "-"))
      throw Error(
        "Missing, duplicate or mismatched E2E case: " + suite + "/" + t.name,
      );
    byName.delete(t.name);
    return { ...t, suiteId, caseId };
  });
  if (byName.size)
    throw Error("Stale E2E mapping for " + byName.keys().next().value);
  return cases;
}
