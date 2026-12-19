import { test } from "node:test";
import assert from "node:assert/strict";
import { loginAction } from "../session.mjs";

test("RUN-SES-01 only submit the local Keycloak login form", () => {
  const form = (url) => '<form id="kc-form-login" action="' + url + '">';
  assert.equal(
    loginAction(
      form("/auth/realms/runloom/login-actions/authenticate?a=1&amp;b=2"),
    ),
    "http://localhost:4200/auth/realms/runloom/login-actions/authenticate?a=1&b=2",
  );
  for (const url of [
    "//outside.invalid/auth/realms/runloom/login-actions/authenticate",
    "/api/v1/runs",
    "http://localhost:4201/auth/realms/runloom/login-actions/authenticate",
  ]) {
    assert.throws(() => loginAction(form(url)));
  }
});
import { filter } from "../results.mjs";
test("RUN-SES-02 smoke and module filters intersect", () => {
  const use = filter("e2e-smoke", "workflows", "");
  assert(use("api", "publish", "workflows", true));
  assert(!use("api", "publish", "workflows", false));
  assert(!use("api", "secret", "management", true));
});

test("RUN-SES-03 quick includes the smoke subset and excludes regression-only scenarios", () => {
  const use = filter("e2e-quick", "all", "");
  assert(use("ui", "Open", "auth", true));
  assert(use("api", "Create", "auth", false, true));
  assert(!use("api", "Rotate", "auth", false, false));
});
