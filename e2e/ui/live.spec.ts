import { track } from "../lifecycle.mjs";
import { expect } from "@playwright/test";
import { test, button, builder, find, post, seed } from "./fixtures";

test("TeamSession", async ({ app: p }) => {
  await button(p, "Projects").click();
  await expect(
    p.getByRole("searchbox", { name: "Search projects" }),
  ).toBeVisible();
  await button(p, "Workflows").click();
  await expect(
    p.getByRole("searchbox", { name: "Search workflows" }),
  ).toBeVisible();
  await expect(button(p, "Switch organization or team")).toContainText(
    process.env.E2E_TEAM_NAME!,
  );
});
test("FilterWorkflows", async ({ app: p }) => {
  const { details, id } = await find(p, "filter");
  const q = p.getByRole("searchbox", { name: "Search workflows" });
  await q.fill(id + "-missing");
  await expect(details).toHaveCount(0);
  await q.fill(id);
  await expect(details).toBeVisible();
});
test("NodePicker", async ({ app: p }) => {
  await builder(p, "picker");
  await button(p, "Edit workflow").click();
  await button(p, "Add node").click();
  await p.getByPlaceholder("Search nodes…").fill("External API");
  await expect(p.getByText("External API", { exact: true })).toBeVisible();
  await p.getByPlaceholder("Search nodes…").fill("Approval");
  await expect(p.getByText("External API", { exact: true })).toBeHidden();
  await expect(p.getByText("Approval", { exact: true })).toBeVisible();
  await p.keyboard.press("Escape");
  await button(p, "Workflows").click();
});
test("EditNode", async ({ app: p }) => {
  await builder(p, "edit");
  await button(p, "Edit Echo sample").click();
  const dialog = p.getByRole("dialog", { name: "Node configuration" });
  await dialog.getByLabel("Node name", { exact: true }).fill("Renamed echo");
  await dialog.getByRole("button", { name: "Save", exact: true }).click();
  await expect(button(p, "Edit Renamed echo")).toBeVisible();
  await button(p, "Undo").click();
  await expect(button(p, "Edit Echo sample")).toBeVisible();
  await button(p, "Redo").click();
  await expect(button(p, "Edit Renamed echo")).toBeVisible();
  await button(p, "Workflows").click();
});
test("CanvasControls", async ({ app: p }) => {
  await builder(p, "zoom");
  await button(p, "Zoom in").click();
  const reset = button(p, "Reset zoom to 100%");
  await expect(reset).toContainText("110%");
  await reset.click();
  await expect(reset).toContainText("100%");
});
test("Shortcuts", async ({ app: p }) => {
  await builder(p, "keys");
  await button(p, "Keyboard shortcuts").click();
  const dialog = p.getByRole("dialog");
  await expect(dialog).toContainText("Undo");
  await p.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
});
test("PublishDraft", async ({ app: p }) => {
  const id = await builder(p, "publish");
  await button(p, "Edit workflow").click();
  await button(p, "Publish").click();
  const modal = p.getByRole("dialog", { name: "Publish workflow" });
  await expect(modal.getByLabel("Commit message")).toHaveValue("Publish " + id);
  const [published] = await Promise.all([
    p.waitForResponse(
      (r) =>
        r.url().endsWith("/definitions/" + id + "/publish") &&
        r.request().method() === "POST",
    ),
    modal.getByRole("button", { name: "Publish", exact: true }).click(),
  ]);
  expect(published.ok()).toBe(true);
  await expect(modal).toBeHidden();
  await expect(button(p, "Published v1 · History")).toBeVisible();
  await button(p, "Finish editing").click();
  await expect(button(p, "Edit workflow")).toBeVisible();
  await button(p, "Workflows").click();
});
test("RunDetails", async ({ app: p }) => {
  const id = await seed(p, "history");
  await post(p, "definitions/" + id + "/publish", {});
  const { workflow_id } = await post(p, "runs", {
    definition_id: id,
    input: {},
  });
  track(id, "run", workflow_id);
  await button(p, "Run history").click();
  await button(p, "Open run " + workflow_id).click();
  await expect(p.getByRole("heading", { name: "Run details" })).toBeVisible();
  await expect(p).toHaveURL((url) =>
    url.pathname.endsWith("/runs/" + encodeURIComponent(workflow_id)),
  );
  await button(p, "Close details").click();
  await expect(p).toHaveURL(/\/runs$/);
});
test("WebhookDialog", async ({ app: p }) => {
  await button(p, "Webhooks").click();
  await button(p, "Add webhook").click();
  const modal = p.getByRole("dialog", { name: "New webhook" });
  await expect(modal.getByRole("button", { name: "Save" })).toBeDisabled();
  await modal.getByLabel("Name", { exact: true }).fill("Local fixture");
  await modal
    .getByRole("textbox", { name: "Destination URL", exact: true })
    .fill("https://example.com/e2e");
  await expect(modal.getByRole("button", { name: "Save" })).toBeEnabled();
  await modal.getByRole("button", { name: "Cancel" }).click();
  await expect(modal).toBeHidden();
});
test("ConnectionTypes", async ({ app: p }) => {
  await button(p, "Connections").click();
  for (const title of [
    /^Databases/,
    /^Other connectors/,
    /^Storage connections/,
  ])
    await expect(p.getByRole("heading", { name: title })).toBeVisible();
  await button(p, "Add storage connection").click();
  await expect(p.getByRole("dialog")).toContainText("Base path");
  await p.keyboard.press("Escape");
  await expect(p.getByRole("dialog")).toBeHidden();
});
test("VariablesTab", async ({ app: p }) => {
  await button(p, "Secrets and variables").click();
  await p.getByRole("tab", { name: "Variables" }).click();
  await expect(button(p, "Add variable")).toBeVisible();
  await expect(button(p, "Add secret")).toBeHidden();
  await p.getByRole("tab", { name: "Secrets" }).click();
  await expect(button(p, "Add secret")).toBeVisible();
});
test("ServiceAccountForm", async ({ app: p }) => {
  await button(p, "Service accounts").click();
  await button(p, "Create credentials").click();
  await expect(
    p.getByRole("textbox", { name: "Service account name" }),
  ).toBeFocused();
  await expect(
    p.getByRole("textbox", { name: "Service account name" }),
  ).toHaveValue("");
});
test("ProjectDialog", async ({ app: p }) => {
  await button(p, "Projects").click();
  await button(p, "New project").click();
  const dialog = p.getByRole("dialog", { name: "New project" });
  await dialog.getByLabel("Project name").fill(process.env.E2E_RUN!);
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  await expect(p.getByText(process.env.E2E_RUN!, { exact: true })).toHaveCount(
    0,
  );
});
test("PersonalAccess", async ({ app: p }) => {
  await button(p, "MCP").click();
  await expect(
    p.getByRole("checkbox", { name: "Select all permissions" }),
  ).toBeVisible();
  await button(p, "Audit activity").click();
  await expect(p.getByLabel("Search activity")).toBeVisible();
  await button(p, "My connections").click();
  await expect(button(p, "Create connection")).toBeDisabled();
});
test("ReviewTeam", async ({ app: p }) => {
  await p.goto("/review/");
  const team = p.getByRole("combobox", { name: "Team", exact: true });
  await team.selectOption(process.env.E2E_TEAM!);
  await expect(team).toHaveValue(process.env.E2E_TEAM!);
  await button(p, "Team members").click();
  await expect(p.getByRole("heading", { name: "Review team" })).toBeVisible();
  await expect(
    p.getByRole("textbox", { name: "Verified sign-in email" }),
  ).toHaveValue("");
  await expect(p.getByRole("combobox", { name: "Review role" })).toBeEnabled();
  await expect(button(p, "Choose a CSV file")).toBeVisible();
  await expect(button(p, "Preview import")).toBeDisabled();
  await button(p, "Tasks").click();
  await expect(
    p.getByRole("heading", { name: "Tasks", exact: true }),
  ).toBeVisible();
  await expect(team).toHaveValue(process.env.E2E_TEAM!);
});
