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
  await row.getByRole('button', { name: 'Duplicate to…' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Destination team').selectOption(fixture.other_team);
  await dialog.getByLabel('Destination workflow ID').fill('copy-for-production');
  await dialog.getByRole('button', { name: 'Preview changes' }).click();
  await dialog.getByRole('button', { name: 'Save draft' }).click();
  await dialog.waitFor({ state: 'hidden' });
  const copy = await fetch(api + '/api/v1/studio/definitions/copy-for-production?version=0', {
    headers: { authorization: 'Bearer admin', 'X-Runloom-Team': fixture.other_team },
  });
  assert.equal(copy.status, 200);
  await row.getByRole('button', { name: 'Export release' }).click();
  const file = page.waitForEvent('download');
  await dialog.getByRole('button', { name: 'Download release' }).click();
  const bytes = await readFile(await (await file).path());
  assert.equal(JSON.parse(bytes).root.version, 1);
  await page.getByRole('button', { name: 'Import release' }).click();
  await page.getByRole('dialog', { name: 'Import release' }).waitFor();
  await dialog
    .getByLabel('Release file')
    .setInputFiles({ name: 'release.json', mimeType: 'application/json', buffer: bytes });
  await dialog.getByLabel('Destination workflow ID').fill('imported-workflow');
  await dialog.getByRole('button', { name: 'Preview changes' }).click();
  await dialog.getByRole('button', { name: 'Save draft' }).click();
  await dialog.waitFor({ state: 'hidden' });
  await page.getByText('imported-workflow', { exact: true }).waitFor();
  await page.getByRole('button', { name: 'Shared workflows', exact: true }).click();
  await page.getByText(/Publish a child workflow here/).waitFor();
  await page.getByRole('button', { name: 'New workflow', exact: true }).click();
  await page.getByRole('button', { name: 'Test child workflow', exact: true }).waitFor();
  console.log(
    'PASS Studio duplicate across teams, release download and import, and shared child creation.',
  );
} finally {
  await browser.close();
  await fetch(api + '/done');
}
