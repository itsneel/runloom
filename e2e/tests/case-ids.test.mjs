import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { identify } from "../case-ids.mjs";
import { filter } from "../results.mjs";

const tests = [
  { name: "One", group: "auth" },
  { name: "Two", group: "auth" },
];
const registry = "API-LGN-01 One\nAPI-LGN-100 Two\n";

test("RUN-IDS-01 case IDs survive reordering and gaps", () => {
  const entries = identify("api", tests.toReversed(), registry);
  assert.deepEqual(
    entries.map((t) => [t.suiteId, t.caseId]),
    [
      ["API-LGN", "API-LGN-100"],
      ["API-LGN", "API-LGN-01"],
    ],
  );
});
test("RUN-IDS-02 reject missing, duplicate, invalid or mismatched mappings before selection", () => {
  for (const bad of [
    "API-LGN-01 One",
    registry + "API-LGN-02 Extra",
    registry + "API-LGN-02 One",
    registry.replace("100", "01"),
    registry.replace("100", "00"),
    registry.replace("API", "UI"),
    registry.replace("LGN", "MCP"),
  ]) {
    assert.throws(() => identify("api", tests, bad));
  }
  assert.throws(() => identify("api", [...tests, tests[0]], registry));
});
test("RUN-IDS-03 select an exact case or suite within a profile", () => {
  const select = (id) => filter("e2e-smoke", "all", "", id);
  const args = ["api", "One", "auth", true, true, "API-LGN-01", "API-LGN"];
  assert(select("API-LGN-01")(...args));
  assert(select("API-LGN")(...args));
  for (const id of ["UI-LGN", "API-LGN-0", "API-LGN-010"])
    assert(!select(id)(...args));
  args[3] = false;
  assert(!select("API-LGN-01")(...args));
});
test("RUN-IDS-04 failed-only selection supports renamed cases and legacy records", (t) => {
  const dir = mkdtempSync(join(tmpdir(), "case-ids-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  writeFileSync(
    join(dir, "last.json"),
    JSON.stringify([
      { caseId: "API-LGN-01", id: "api/Old", ok: false },
      { id: "ui/Two", ok: false },
      { caseId: "UI-LGN-03", id: "ui/Three", ok: true },
    ]),
  );
  const pick = filter("e2e-failed", "all", dir);
  assert(pick("api", "Renamed", "auth", false, false, "API-LGN-01", "API-LGN"));
  assert(pick("ui", "Two", "auth", false, false, "UI-LGN-02", "UI-LGN"));
  assert(!pick("ui", "Three", "auth", false, false, "UI-LGN-03", "UI-LGN"));
});
