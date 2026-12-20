// Federated Studio with synthetic team, workflow, and history responses.
import assert from 'node:assert/strict';

const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const origin = process.env.RUNLOOM_UI_URL || 'http://localhost:4200';
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
const page = await browser.newPage({ viewport: { width: 1600, height: 1000 } });
page.setDefaultTimeout(15000);
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
const definition = {
  id: 'icons',
  name: 'Order review',
  schema_version: '1.0',
  version: 1,
  kind: 'main',
  trigger: { type: 'webhook', method: 'POST', path: 'orders' },
  steps: [
    {
      id: 'fetch',
      type: 'http',
      name: 'Fetch order',
      http: { method: 'GET', url: 'https://example.com/orders' },
    },
    { id: 'review', type: 'approval', name: 'Review order', prompt: 'Approve order?' },
    { id: 'notify', type: 'email', name: 'Send decision', email: { subject: 'Order reviewed' } },
  ],
};
const run = {
  workflow_id: 'example-run',
  temporal_run_id: 'example-run',
  definition_id: definition.id,
  definition_version: 1,
  temporal_status: 'failed',
  trigger_type: 'webhook',
  created_at: '2026-01-01T00:00:00Z',
};
const nodes = [
  { sequence: 1, step_id: 'fetch', type: 'http', status: 'failed', error: 'Service unavailable' },
  { sequence: 2, step_id: 'legacy-step', status: 'completed' },
];

async function openPage(path) {
  await page.goto(origin + path);
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate(() => {
    const auth = window.ng.getComponent(document.querySelector('app-root')).auth;
    auth.bearer = async () => 'synthetic';
    auth.profile.set({
      user: { id: 'tester', email: 'tester@example.test' },
      organizations: [
        {
          id: 'org',
          name: 'Example',
          role: 'owner',
          teams: [{ id: 'team', name: 'Example', role: 'admin' }],
        },
      ],
    });
    auth.organizationId.set('org');
    auth.teamId.set('team');
    auth.signedIn.set(true);
  });
}

const inspect = (locator) =>
  locator.locator('runloom-workflow-node-icon').evaluate((el) => ({
    color: getComputedStyle(el).color,
    shape: el.querySelector('svg').innerHTML.replace(/<!--.*?-->| _ngcontent-[^= ]+=""/gs, ''),
  }));

const theme = (name) =>
  page.evaluate((name) => (document.documentElement.dataset.theme = name), name);

try {
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname;

    const reply = (json) => route.fulfill({ json });
    if (path.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
    if (path.endsWith('/projects')) return reply([{ id: 'default', name: 'General' }]);
    if (path.endsWith('/definitions'))
      return reply([
        {
          id: 'icons',
          name: definition.name,
          project_id: 'default',
          has_draft: true,
          latest_version: 1,
        },
      ]);
    if (path.endsWith('/definitions/icons')) return reply(definition);
    if (path.endsWith('/edit-lock'))
      return reply({
        locked: route.request().method() === 'POST',
        owner: 'tester',
        ttl_seconds: 90,
      });
    if (path.endsWith('/runs')) return reply([run]);
    if (path.endsWith('/example-run/history')) return reply({ run, events: [], trace: { nodes } });
    return reply([]);
  });
  await openPage('/workflows');
  await page.getByRole('button', { name: 'Details for Order review' }).click();
  const card = page.locator('[data-node-id="fetch"] .node-select');
  await card.waitFor();
  const samples = {};
  for (const mode of ['dark', 'light']) {
    await theme(mode);
    samples[mode] = await inspect(card);
    assert.notDeepEqual(
      samples[mode],
      await inspect(page.locator('[data-node-id="review"] .node-select')),
    );
    if (process.env.RUNLOOM_SCREENSHOT_DIR)
      await page.locator('.graph-viewport').screenshot({
        path: process.env.RUNLOOM_SCREENSHOT_DIR + '/workflow-nodes-' + mode + '.png',
      });
  }
  assert.notEqual(samples.light.color, samples.dark.color);
  await page.getByRole('button', { name: 'Edit workflow', exact: true }).click();
  await page.getByRole('button', { name: 'Add node', exact: true }).click();
  const picker = page.locator('.picker-row');
  assert.equal(await picker.count(), 25);
  assert.deepEqual(await inspect(picker.filter({ hasText: 'External API' })), samples.light);
  const icons = [];
  for (const item of await picker.all()) icons.push(await inspect(item));
  assert.equal(new Set(icons.map((x) => x.color)).size, 25);
  assert.equal(new Set(icons.map((x) => x.shape)).size, 25);
  await page.getByRole('button', { name: 'Close node library' }).click();
  await card.dispatchEvent('click');
  assert.deepEqual(await inspect(page.locator('.inspector-title').first()), samples.light);

  await openPage('/management/runs');
  await page.getByRole('button', { name: 'Open run example-run' }).click();
  const timeline = page.locator('runloom-execution-timeline');
  const row = timeline.getByRole('button').filter({ hasText: 'fetch' });
  for (const mode of ['light', 'dark']) {
    await theme(mode);
    assert.deepEqual(await inspect(row), samples[mode]);
    assert.deepEqual(await inspect(timeline.locator('h4')), samples[mode]);
    assert.equal(await timeline.locator('.heading b').innerText(), 'failed');
  }
  await timeline.getByRole('button').filter({ hasText: 'legacy-step' }).click();
  assert.equal(await timeline.locator('h4 svg rect').count(), 1);
  assert.deepEqual(errors, []);
  console.log(
    'PASS all 25 picker icons and colors, theme switching, canvas, inspector, execution status and legacy history fallback',
  );
} finally {
  await browser.close();
}
