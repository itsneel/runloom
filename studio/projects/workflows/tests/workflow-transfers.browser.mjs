// Loopback Go API fixture with real isolated storage and synthetic sign-in.
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const base = process.env.RUNLOOM_UI_URL || 'http://127.0.0.1:44200';
const api = process.env.RUNLOOM_PROMPT_API || 'http://127.0.0.1:17290';
for (const url of [base, api]) assert(['localhost', '127.0.0.1'].includes(new URL(url).hostname));
const fixture = await (await fetch(api + '/fixture')).json();
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
try {
  const page = await browser.newPage({ viewport: { width: 1500, height: 1024 } });
  page.setDefaultTimeout(15000);
  await page.route('**/api/**', async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
    if (url.pathname.endsWith('/health')) return route.fulfill({ json: { status: 'ok' } });
    const response = await route.fetch({
      url: api + url.pathname + url.search,
      headers: { ...route.request().headers(), authorization: 'Bearer admin' },
    });
    return route.fulfill({ response });
  });
  await page.goto(base + '/workflows');
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate((f) => {
    const auth = window.ng.getComponent(document.querySelector('app-root')).auth;
    auth.bearer = async () => 'admin';
    auth.profile.set({
      user: { id: 'admin', email: 'admin@example.test' },
      organizations: [
        {
          id: f.org,
          name: 'Example',
          role: 'owner',
          teams: [
            { id: f.team, name: 'Staging', role: 'admin' },
            { id: f.other_team, name: 'Production', role: 'admin' },
          ],
        },
      ],
    });
    auth.organizationId.set(f.org);
    auth.teamId.set(f.team);
    auth.signedIn.set(true);
  }, fixture);
  const row = page
    .getByRole('row')
    .filter({ has: page.getByRole('button', { name: 'Details for main', exact: true }) });
  // The fixture owns a saved echo node. Update it as a signed-in human, then
  // inspect its saved authorship on the actual graph with mouse and keyboard.
  const headers = {
    authorization: 'Bearer admin',
    'X-Runloom-Team': fixture.team,
    'Content-Type': 'application/json',
  };
  const definitionsURL = api + '/api/v1/studio/definitions';
  const main = await (await fetch(definitionsURL + '/main?version=0', { headers })).json();
  main.steps[0].name = 'Review incoming order';
  assert.equal(
    (await fetch(definitionsURL, { method: 'POST', headers, body: JSON.stringify(main) })).status,
    200,
  );
  assert.equal(
    (await fetch(definitionsURL + '/main/publish', { method: 'POST', headers })).status,
    200,
  );
  await row.getByRole('button', { name: 'Details for main', exact: true }).click();
  const card = page.locator('article[data-node-id="echo"]');
  await card.hover();
  const tooltip = page.getByRole('tooltip');
  await tooltip.getByText('Created by system · now', { exact: true }).waitFor();
  await tooltip.getByText('Updated by admin@example.test · now', { exact: true }).waitFor();
  await page.mouse.move(0, 0);
  await tooltip.waitFor({ state: 'hidden' });
  await card.locator('.node-select').focus();
  await tooltip.getByText('Updated by admin@example.test · now', { exact: true }).waitFor();
  await page.keyboard.press('Escape');
  await tooltip.waitFor({ state: 'hidden' });
  await page.goBack();
  await row.getByRole('button', { name: 'Duplicate to…' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Destination team').selectOption(fixture.other_team);
  assert.equal(await dialog.getByLabel('Destination workflow ID').count(), 0);
  assert.equal(await dialog.getByLabel('Duplicate action').inputValue(), 'create');
  await dialog.getByLabel('Workflow name').fill('Production copy');
  await dialog.getByRole('button', { name: 'Preview changes' }).click();
  await dialog.getByRole('button', { name: 'Save draft' }).click();
  await dialog.waitFor({ state: 'hidden' });
  const destinationHeaders = { ...headers, 'X-Runloom-Team': fixture.other_team };
  const copies = await (await fetch(definitionsURL, { headers: destinationHeaders })).json();
  const copy = copies.find((item) => item.name === 'Production copy');
  assert.ok(copy && copy.id !== 'main');
  await row.getByRole('button', { name: 'Duplicate to…' }).click();
  await dialog.getByLabel('Duplicate action').selectOption('upgrade');
  const picker = dialog.getByRole('combobox', { name: 'Existing workflow', exact: true });
  await picker.waitFor();
  await picker.locator('option[value="child"]').waitFor({ state: 'attached' });
  assert.equal(await picker.locator('option[value="main"]').count(), 0);
  await dialog.getByLabel('Destination team').selectOption(fixture.other_team);
  await picker.selectOption({ label: 'Production copy · ' + copy.id });
  await dialog.getByLabel('Workflow name').fill('Upgraded production copy');
  await dialog.getByRole('button', { name: 'Preview changes' }).click();
  await dialog.getByText('Review changes to the existing destination workflow.').waitFor();
  await dialog.getByRole('button', { name: 'Save draft' }).click();
  await dialog.waitFor({ state: 'hidden' });
  const updatedCopies = await (await fetch(definitionsURL, { headers: destinationHeaders })).json();
  assert.equal(updatedCopies.length, copies.length);
  assert.equal(updatedCopies.find((item) => item.id === copy.id).name, 'Upgraded production copy');
  await row.getByRole('button', { name: 'Export release' }).click();
  const file = page.waitForEvent('download');
  await dialog.getByRole('button', { name: 'Download release' }).click();
  const bytes = await readFile(await (await file).path());
  assert.equal(JSON.parse(bytes).root.version, 2);
  await page.getByRole('button', { name: 'Import release' }).click();
  await page.getByRole('dialog', { name: 'Import release' }).waitFor();
  await dialog
    .getByLabel('Release file')
    .setInputFiles({ name: 'release.json', mimeType: 'application/json', buffer: bytes });
  assert.equal(await dialog.getByLabel('Import action').inputValue(), 'create');
  assert.equal(await dialog.getByLabel('Destination workflow ID').count(), 0);
  await dialog.getByLabel('Workflow name').fill('Imported review');
  await dialog.getByRole('button', { name: 'Preview changes' }).click();
  await dialog.getByRole('button', { name: 'Save draft' }).click();
  await dialog.waitFor({ state: 'hidden' });
  const imported = page.getByRole('row').filter({
    has: page.getByRole('button', { name: 'Details for Imported review', exact: true }),
  });
  await imported.waitFor();
  const definitions = await (await fetch(definitionsURL, { headers })).json();
  const target = definitions.find((item) => item.name === 'Imported review');
  assert.ok(target && target.id !== 'main');
  await page.getByRole('button', { name: 'Import release' }).click();
  await dialog
    .getByLabel('Release file')
    .setInputFiles({ name: 'release.json', mimeType: 'application/json', buffer: bytes });
  await page.waitForFunction(
    () => document.querySelector('dialog[open] label input:not([type=file])')?.value === 'main',
  );
  await dialog.getByLabel('Import action').selectOption('upgrade');
  await picker.waitFor();
  assert.ok(await dialog.getByRole('button', { name: 'Preview changes' }).isDisabled());
  await dialog
    .getByRole('combobox', { name: 'Existing workflow', exact: true })
    .selectOption({ label: 'Imported review · ' + target.id });
  await dialog.getByLabel('Workflow name').fill('Upgraded review');
  await dialog.getByRole('button', { name: 'Preview changes' }).click();
  await dialog.getByText('Review changes to the existing destination workflow.').waitFor();
  await dialog.getByRole('button', { name: 'Save draft' }).click();
  await dialog.waitFor({ state: 'hidden' });
  const updated = await (await fetch(definitionsURL, { headers })).json();
  assert.equal(updated.length, definitions.length);
  assert.equal(updated.find((item) => item.id === target.id).name, 'Upgraded review');
  await page.getByRole('button', { name: 'Shared workflows', exact: true }).click();
  await page.getByText(/Publish a child workflow here/).waitFor();
  await page.getByRole('button', { name: 'New workflow', exact: true }).click();
  await page.getByRole('button', { name: 'Test child workflow', exact: true }).waitFor();
  console.log(
    'PASS node authorship on hover and keyboard focus, cross-team duplication, release import/export and shared child creation.',
  );
} finally {
  await browser.close();
  await fetch(api + '/done');
}
