// Synthetic session and API, using the real Angular host and both federated applications.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.RUNLOOM_CHROME || undefined,
});
const page = await browser.newPage({ viewport: { width: 1440, height: 920 } });
page.setDefaultTimeout(10000);
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
page.on('console', (m) => {
  if (m.type() === 'error' && m.text().startsWith('ERROR')) errors.push(m.text());
});
const workflow = {
  schema_version: '1.0',
  id: 'payments',
  name: 'Invoice processing',
  kind: 'main',
  version: 0,
  trigger: { type: 'manual' },
  input_schema: { type: 'object' },
  steps: [
    {
      id: 'validate',
      name: 'Validate invoice',
      type: 'activity',
      activity: 'runloom.echo',
      with: {},
    },
    { id: 'send', name: 'Send invoice', type: 'activity', activity: 'runloom.echo', with: {} },
  ],
  output: null,
};
const connection = { id: 'ledger', name: 'Invoice database', provider: 'postgres', enabled: true };
const items = [
  { type: 'workflow', id: workflow.id, name: workflow.name, project: 'finance', status: 'draft' },
  { type: 'project', id: 'finance', name: 'Finance' },
  ...workflow.steps.map((s) => ({
    type: 'node',
    workflow: workflow.id,
    id: s.id,
    name: s.name,
    detail: s.type,
  })),
  { type: 'connection', id: connection.id, name: connection.name, detail: connection.provider },
  { type: 'variable', id: 'BILLING_URL', name: 'BILLING_URL' },
];
const run = {
  workflow_id: 'invoice-12837',
  temporal_status: 'failed',
  definition_id: 'payments',
  tags: ['invoice-123', 'priority'],
  created_at: '2026-12-18T12:00:00Z',
};
let tag;
await page.route('**/api/**', (route) => {
  const req = route.request(),
    { pathname: path, searchParams: q } = new URL(req.url());

  const reply = (json) => route.fulfill({ json });
  if (path.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
  if (path.endsWith('/health')) return reply({ temporal: true, database: true });
  if (path === '/api/v1/studio/spotlight') {
    if (req.headers()['x-runloom-team'] === 'other') return reply({ items: [] });
    if (q.get('scope') === 'runs') {
      tag = q.get('custom_tag');
      return reply({
        items:
          tag === 'invoice-123' || q.get('search') === 'invoice'
            ? [
                {
                  type: 'run',
                  id: run.workflow_id,
                  name: run.workflow_id,
                  tags: run.tags,
                  status: 'failed',
                  date: run.created_at,
                },
              ]
            : [],
      });
    }
    return reply({ items: q.get('scope') === 'catalog' ? items : [] });
  }
  if (path.endsWith('/edit-lock')) return reply({ locked: false });
  if (path.endsWith('/projects'))
    return reply([
      { id: 'finance', name: 'Finance' },
      { id: 'default', name: 'General' },
    ]);
  if (path.endsWith('/definitions'))
    return reply([
      {
        id: workflow.id,
        name: workflow.name,
        latest_version: 0,
        has_draft: true,
        project_id: 'finance',
      },
    ]);
  if (path.endsWith('/definitions/payments')) return reply(workflow);
  if (path.endsWith('/environment')) return reply({ BILLING_URL: 'https://example.invalid' });
  if (path.endsWith('/connections')) return reply({ configured: true, items: [connection] });
  if (path.endsWith('/storage-connections') || path.endsWith('/secrets'))
    return reply({ items: [] });
  if (path.endsWith('/runs')) return reply({ runs: [run], items: [run] });
  if (path.endsWith('/runs/invoice-12837/history')) return reply({ run, events: [] });
  return reply([]);
});
try {
  await page.goto(process.env.RUNLOOM_UI_URL || 'http://localhost:4200');
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate(() => {
    const auth = window.ng.getComponent(document.querySelector('app-root')).auth;
    auth.bearer = async () => 'synthetic-token';
    auth.profile.set({
      user: { id: 'tester', name: 'Alex Morgan', email: 'alex@example.test' },
      organizations: [
        {
          id: 'org',
          name: 'Acme workspace',
          role: 'owner',
          teams: [
            { id: 'team', name: 'Product', role: 'admin' },
            { id: 'other', name: 'Sales', role: 'viewer' },
          ],
        },
      ],
    });
    auth.organizationId.set('org');
    auth.teamId.set('team');
    auth.signedIn.set(true);
  });
  const panel = page.locator('#spotlight'),
    field = panel.getByRole('combobox', { name: 'Search this team' });

  const openSpotlight = async (text) => {
    await page.keyboard.press('Control+k');
    await field.fill(text);
    await panel.locator('.hit').first().waitFor();
  };
  await page.getByRole('button', { name: 'Spotlight' }).waitFor();
  await openSpotlight('invoice');
  await panel.getByText('invoice-123 · priority').waitFor();
  assert.match(await panel.locator('.hit').first().innerText(), /Invoice processing/);
  if (process.env.SPOTLIGHT_SCREENSHOT) {
    await page.screenshot({ path: process.env.SPOTLIGHT_SCREENSHOT });
    await page.evaluate(() =>
      window.ng.getComponent(document.querySelector('app-root')).theme.setPreference('dark'),
    );
    await page.screenshot({ path: process.env.SPOTLIGHT_SCREENSHOT.replace('.png', '-dark.png') });
    await page.evaluate(() =>
      window.ng.getComponent(document.querySelector('app-root')).theme.setPreference('light'),
    );
  }
  await page.setViewportSize({ width: 390, height: 844 });
  assert.equal(await panel.evaluate((el) => el.scrollWidth <= el.clientWidth), true);
  await page.setViewportSize({ width: 1440, height: 920 });
  await field.press('Tab');
  assert.equal(await field.inputValue(), 'invoice processing');
  const popup = page.waitForEvent('popup');
  await field.press('Control+Enter');
  const tab = await popup;
  await tab.waitForURL('**/workflows/definitions/payments?spotlight_team=team');
  await tab.close();
  await openSpotlight('type:node invoice');
  await field.press('ArrowDown');
  await field.press('Space');
  await panel.locator('article').waitFor();
  await field.press('Escape');
  await field.press('Enter');
  await page.locator('[data-node-id="send"].spotlight-target').waitFor();

  const center = (selector) =>
    page.locator(selector).evaluate((el) => {
      const rect = el.getBoundingClientRect();
      return [rect.x + rect.width / 2, rect.y + rect.height / 2];
    });
  const canvas = await center('.graph-viewport');
  const node = await center('[data-node-id="send"]');
  assert.ok(node.every((pos, i) => Math.abs(pos - canvas[i]) < 4));
  await openSpotlight('type:node validate');
  await field.press('Enter');
  await page.locator('[data-node-id="validate"].spotlight-target').waitFor();
  await openSpotlight('type:run tag:invoice-123 status:failed');
  assert.equal(tag, 'invoice-123');
  if (process.env.SPOTLIGHT_SCREENSHOT) {
    await page.screenshot({ path: process.env.SPOTLIGHT_SCREENSHOT.replace('.png', '-tag.png') });
  }
  await field.press('Enter');
  await page.waitForURL('**/management/runs/invoice-12837?history_team=team');
  await page.locator('dialog[open]').waitFor();
  await page.keyboard.press('Escape');
  await page.locator('dialog[open]').waitFor({ state: 'hidden' });
  await openSpotlight('type:connection postgres');
  await field.press('Enter');
  await page.locator('runloom-connections dialog[open]').waitFor();
  await page.keyboard.press('Escape');
  await page.locator('dialog[open]').waitFor({ state: 'hidden' });
  await openSpotlight('type:variable billing');
  await field.press('Enter');
  await page.locator('runloom-workflow-variables tr:focus').waitFor();
  await openSpotlight('');
  await panel.getByText('Recently visited').waitFor();
  await panel.getByRole('combobox', { name: 'Spotlight team' }).selectOption('other');
  await panel.getByText(/Search by name/).waitFor();
  assert.equal(await panel.locator('.hit').count(), 0);
  await field.press('Escape');
  await page.keyboard.press('Control+Shift+k');
  await page.locator('#assistant-panel[open]').waitFor();
  assert.deepEqual(errors, []);
  console.log('Spotlight smoke passed');
} catch (e) {
  console.error(
    page.url(),
    errors.slice(0, 3),
    (await page.locator('body').innerText()).slice(-480),
  );
  throw e;
} finally {
  await browser.close();
}
