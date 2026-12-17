// Runs from TestInvoiceReviewJourneyLive against a local Angular dev server.
// The fixture supplies the identity. Tasks, claims, draft answers and decisions
// go through the Go API and a real Temporal worker.
import assert from "node:assert/strict";
const { chromium } = await import(
  process.env.RUNLOOM_PLAYWRIGHT_MODULE || "playwright"
);
const [ui, api, team] = process.argv.slice(2);
for (const url of [ui, api]) assert.equal(new URL(url).hostname, "127.0.0.1");
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME
    ? { executablePath: process.env.RUNLOOM_CHROME }
    : {}),
});
const page = await browser.newPage({ viewport: { width: 1440, height: 1050 } });
try {
  page.setDefaultTimeout(9000);
  await page.route("**/api/v1/auth/config", (route) =>
    route.fulfill({ status: 503, body: "Test identity" }),
  );
  await page.route("**/api/v1/review/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/v1/review/me")
      return route.fulfill({
        json: {
          teams: [
            { id: team, name: "Finance", role: "reviewer", group: "finance" },
          ],
          subject: "finance-reviewer",
          user: { name: "Demo Reviewer", email: "finance@example.test" },
        },
      });
    await route.fulfill({
      response: await route.fetch({
        url: api + path + new URL(route.request().url()).search,
      }),
    });
  });
  await page.goto(new URL("/review/", ui).href);
  const signIn = async () => {
    await page.getByText("Sign-in configuration is unavailable.").waitFor();
    await page.evaluate(async () => {
      const desk = window.ng.getComponent(document.querySelector("rl-review"));
      desk.session.signIn = async () => {};
      desk.session.client = {
        authenticated: true,
        token: "reviewer",
        updateToken: async () => false,
        createAccountUrl: () => undefined,
      };
      await desk.ngOnInit();
    });
  };
  await signIn();
  const views = page.getByRole("navigation", { name: "Task views" });
  const runs = views.getByRole("button", { name: "Workflow runs" });
  assert.equal(
    await page
      .getByRole("navigation", { name: "Review navigation" })
      .getByRole("button", { name: /^(Inbox|Cases|Run history|Workflow runs)$/ })
      .count(),
    0,
  );
  const colors = [];
  for (const name of ["Available", "Mine", "Reminders", "Completed"]) {
    colors.push(
      await views
        .getByRole("button", { name, exact: true })
        .evaluate(
          (button) => getComputedStyle(button, "::before").backgroundColor,
        ),
    );
  }
  assert.equal(new Set(colors).size, 4);
  await runs.click();
  await page.getByRole("region", { name: "Runs", exact: true }).waitFor();
  await views.getByRole("button", { name: "Available", exact: true }).click();
  await page
    .getByRole("button", { name: /Reconcile invoice INV-1042/ })
    .click();
  await page.getByRole("button", { name: "Claim review" }).click();
  const amount = page.getByRole("spinbutton", { name: /Verified total/ });
  assert.equal(await amount.inputValue(), "120");
  await amount.fill("100");
  const note = page.getByRole("textbox", { name: /Explain the correction/ });
  await note.waitFor();
  await page
    .getByRole("combobox", { name: /Discrepancy category/ })
    .selectOption("Incorrect charge");
  await page.getByRole("button", { name: "Save draft" }).click();
  await page.getByText(/Draft saved\./).waitFor();
  await page.getByText("Saved draft", { exact: true }).first().waitFor();
  await page.reload();
  await signIn();
  await runs.click();
  const list = page.getByRole("region", { name: "Runs", exact: true });
  await list.locator(".run").first().click();
  await page.getByText(/Review activity ·/).click();
  await page.getByText("Draft saved", { exact: true }).first().waitFor();
  if (process.env.RUNLOOM_REVIEW_SCREENSHOTS) {
    await page.screenshot({
      path: process.env.RUNLOOM_REVIEW_SCREENSHOTS + "/cases.png",
      fullPage: true,
    });
  }
  const review = page.getByRole("button", {
    name: /Review Reconcile invoice INV-1042/,
  });
  const dialog = page.getByRole("dialog", { name: "Review task" });
  const openSavedDraft = async () => {
    await review.click();
    await dialog.getByText("Saved draft", { exact: true }).waitFor();
    // The badge can appear while the draft is loading and Escape is disabled.
    await dialog
      .getByRole("button", { name: "Close review", disabled: false })
      .waitFor();
    const restored = dialog.getByRole("spinbutton", { name: /Verified total/ });
    assert.equal(await restored.inputValue(), "100");
  };
  await openSavedDraft();
  await page.keyboard.press("Escape");
  await dialog.waitFor({ state: "hidden" });
  await openSavedDraft();
  await page.getByRole("button", { name: "Approve", exact: true }).click();
  await dialog.getByText(/Complete the required fields/).waitFor();
  await note.fill("Duplicate fee removed");
  await page.getByText("View run progress", { exact: true }).click();
  await dialog.getByRole("region", { name: "Run timeline" }).waitFor();
  if (process.env.RUNLOOM_REVIEW_SCREENSHOT)
    await page.screenshot({
      path: process.env.RUNLOOM_REVIEW_SCREENSHOT,
      fullPage: true,
    });
  await page.getByRole("button", { name: "Approve", exact: true }).click();
  await page.getByText("Decision recorded.").waitFor();
  await page.getByRole("button", { name: "My performance" }).click();
  await page.getByLabel("Include tests").check();
  await page.getByText("First report pending").waitFor();
  assert.equal(
    await page.getByRole("cell", { name: "Approved", exact: true }).count(),
    0,
  );
} finally {
  await page.unrouteAll({ behavior: "wait" });
  await browser.close();
}
