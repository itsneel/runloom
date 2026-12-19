import { randomBytes, createHash } from "node:crypto";
import { readFileSync, writeFileSync, existsSync } from "node:fs";
import assert from "node:assert/strict";

export const base = "http://localhost:4200";
const realm = "/auth/realms/runloom";
const oidc = realm + "/protocol/openid-connect";
export const email = "admin@runloom.test";
// Only the public development bootstrap account, on the verified local deployment.
export const password = () =>
  process.env.RUNLOOM_E2E_LOCAL_PASSWORD || "RunloomLocal!123";

export function loginAction(html) {
  const action = html.match(/<form\b[^>]*\baction="([^"]+)"/i)?.[1];
  if (!action) throw Error("Expected a Keycloak login form");
  const target = new URL(action.replaceAll("&amp;", "&"), base);
  if (
    target.origin !== base ||
    !target.pathname.startsWith(realm + "/login-actions/")
  )
    throw Error("Unexpected identity provider");
  return target.href;
}

// Use the same authorization code flow as Studio. Direct password grants stay off.
async function login(client) {
  const state = randomBytes(24).toString("hex");
  const verifier = randomBytes(48).toString("base64url");
  const params = {
    client_id: "runloom",
    redirect_uri: base + "/",
    response_type: "code",
    scope: "openid",
    state,
    code_challenge_method: "S256",
    code_challenge: createHash("sha256").update(verifier).digest("base64url"),
  };
  const page = await client.get(oidc + "/auth", { params });
  const signed = await client.post(loginAction(await page.text()), {
    form: { username: email, password: password(), credentialId: "" },
  });
  if (signed.status() !== 302)
    throw Error("Local sign-in failed. Check the development account.");
  const redirect = new URL(signed.headers().location);
  if (
    redirect.origin !== base ||
    redirect.searchParams.get("state") !== state ||
    !redirect.searchParams.get("code")
  )
    throw Error("Invalid login redirect");
  const result = await client.post(oidc + "/token", {
    form: {
      client_id: params.client_id,
      redirect_uri: params.redirect_uri,
      grant_type: "authorization_code",
      code_verifier: verifier,
      code: redirect.searchParams.get("code"),
    },
  });
  if (!result.ok()) throw Error("Keycloak refused the code exchange");
  const { access_token } = await result.json();
  if (!access_token) throw Error("Missing Studio access token");
  return "Bearer " + access_token;
}

export async function session(directory) {
  // Offline catalog generation and discovery need only Node.
  const { request } = await import("@playwright/test");
  const client = await request.newContext({
    baseURL: base,
    maxRedirects: 0,
    timeout: 20000,
  });
  try {
    const health = await (await client.get("/api/v1/health")).json();
    assert(health.temporal && health.database, "Deployment is not healthy");
    const authorization = await login(client);
    const headers = { authorization };
    const profile = async () =>
      (await client.get("/api/v1/studio/me", { headers })).json();
    const orgOf = (me) =>
      me.organizations.find((o) => o.name === "Runloom" && o.role === "owner");
    const org = orgOf(await profile());
    assert(org, "Local Runloom owner required");
    const file = directory + "/team.json";
    const name =
      "Runloom E2E " +
      (existsSync(file)
        ? JSON.parse(readFileSync(file)).suffix
        : randomBytes(6).toString("hex"));
    const previous = existsSync(file) ? JSON.parse(readFileSync(file)) : null;
    let team = org.teams.find((t) => t.id === previous?.id);
    if (!team) {
      const res = await client.post(
        "/api/v1/studio/orgs/" + org.id + "/teams",
        { headers, data: { name } },
      );
      if (!res.ok())
        throw Error("Test team creation failed with HTTP " + res.status());
      const { id } = await res.json();
      team = orgOf(await profile()).teams.find((t) => t.id === id);
      assert(
        team && team.name === name && team.role === "admin",
        "Test team not provisioned",
      );
      writeFileSync(
        file,
        JSON.stringify({ id, suffix: name.split(" ").pop() }),
        { mode: 0o600 },
      );
    }
    assert(
      team.name === name &&
        team.role === "admin" &&
        /^Runloom E2E [a-f0-9]{12}$/.test(name),
      "Unexpected test team",
    );
    return {
      E2E_AUTH: authorization,
      E2E_ORG: org.id,
      E2E_TEAM: team.id,
      E2E_TEAM_NAME: name,
    };
  } finally {
    await client.dispose();
  }
}
