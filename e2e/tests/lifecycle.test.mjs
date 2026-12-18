import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, rmSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { cleanup, withSuite } from "../lifecycle.mjs";

const owner = "e2e-abcdef01-2345-ui-example";
function ledger(t, rows) {
  const dir = mkdtempSync(join(tmpdir(), "runloom-fixture-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const file = join(dir, "pending");
  writeFileSync(file, rows.join("\n") + "\n");
  return file;
}
const auth = { E2E_ORG: "org", E2E_TEAM: "team", E2E_AUTH: "Bearer fixture" };

test("teardown runs on test failure and cleanup failures block progress", async () => {
  const actions = [];
  const attempt = (fail, dirty) =>
    withSuite(
      "fixture",
      async () => {
        actions.push("ready");
        return auth;
      },
      async (env) => {
        assert.equal(env, auth);
        actions.push("test");
        if (fail) throw Error("test failed");
      },
      async (env) => {
        assert.equal(env, auth);
        actions.push("clean");
        if (dirty) throw Error("cleanup failed");
        return 1;
      },
    );
  await assert.rejects(attempt(true, false), /test failed/);
  await assert.rejects(attempt(false, true), /cleanup failed/);
  assert.deepEqual(actions, [
    "ready",
    "test",
    "clean",
    "ready",
    "test",
    "clean",
  ]);
});

test("failed setup never starts tests", async () => {
  await assert.rejects(
    withSuite(
      "fixture",
      async () => {
        throw Error("wrong team");
      },
      assert.fail,
      assert.fail,
    ),
    /wrong team/,
  );
});

test("journal skips finished resources and cleans dependencies before their owners", async (t) => {
  const file = ledger(t, [
    owner,
    "connection " + owner + " abc",
    "-connection " + owner + " abc",
    "variable " + owner + " E2E_ABCDEF01_2345_UI_EXAMPLE",
    "schedule " + owner + " calendar",
  ]);
  const calls = [];
  assert.equal(
    await cleanup(file, auth, async (url, options) => {
      assert.equal(options.headers["X-Runloom-Team"], "team");
      calls.push(options.method + " " + url.split("/studio/")[1]);
      return new Response(null, { status: url.endsWith(owner) ? 409 : 200 });
    }),
    3,
  );
  assert.deepEqual(calls, [
    "DELETE schedules/calendar",
    "DELETE definitions/" + owner,
    "POST definitions/" + owner + "/retire",
    "DELETE environment/E2E_ABCDEF01_2345_UI_EXAMPLE",
  ]);
  assert.equal(await cleanup(file, auth, assert.fail), 0);
});

test("failed removals survive for next setup without repeating successful removals", async (t) => {
  const file = ledger(t, [owner, owner + "-child"]);
  await assert.rejects(
    cleanup(file, auth, async (url) => {
      if (url.endsWith(owner)) throw Error("network");
      return new Response(null, { status: 404 });
    }),
    /Cleanup incomplete/,
  );
  assert.equal(readFileSync(file, "utf8"), owner + "\n");
  assert.equal(
    await cleanup(file, auth, async () => new Response(null, { status: 204 })),
    1,
  );
  assert.equal(readFileSync(file, "utf8"), "");
});

test("invalid resource paths and keys fail closed before any requests", async (t) => {
  for (const entry of [
    "../outside",
    "variable " + owner + " OTHER",
    "connection " + owner + " ../access",
    "secret " + owner + " real",
  ]) {
    const file = ledger(t, [owner, entry]);
    await assert.rejects(
      cleanup(file, auth, assert.fail),
      /Invalid E2E journal/,
    );
  }
});
