// The real Management UI with an isolated team and synthetic API fixtures.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.RUNLOOM_CHROME || undefined,
});
const page = await browser.newPage({
  viewport: { width: 1560, height: 1000 },
  timezoneId: 'Asia/Kolkata',
});
const runs = [1, 2].map((i) => ({
  workflow_id: 'invoice-processing-' + i,
  temporal_run_id: 'execution-' + i,
  definition_id: 'invoice-processing',
  definition_version: i === 2 ? 0 : 4,
  temporal_status: 'completed',
  trigger_type: 'manual',
  created_at: '2026-12-16T09:10:00Z',
  updated_at: '2026-12-16T09:10:01Z',
  completed_at: '2026-12-16T09:10:01Z',
  input: { invoice: 'INV-1042' },
  output: { approved: true },
}));
const requests = [];

async function checkBackdrop(dialog) {
  assert.equal(
    await dialog.evaluate((el) => getComputedStyle(el, '::backdrop').backdropFilter),
    'blur(6px)',
  );
}

async function capture(name) {
  if (!process.env.DEST) return;
  await page.mouse.move(4, 4);
  await page.evaluate(() => document.fonts.ready);
  await page.screenshot({ path: process.env.DEST + '/' + name + '.png', animations: 'disabled' });
}

page.setDefaultTimeout(10000);
const team = { id: 'team', name: 'Operations', role: 'admin' };
const org = { id: 'org', name: 'Runloom', role: 'owner', teams: [team] };
let created;
const errors = [],
  writes = [];
page.on('pageerror', (error) => errors.push(error.message));
await page.route('**/api/**', (route) => {
  const path = new URL(route.request().url()).pathname;
  if (path.endsWith('/environment/check-url'))
    return route.fulfill({ json: { requires_auth: true } });
  if (route.request().method() !== 'GET') writes.push(path);
  if (path.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
  if (path.endsWith('/webhook-destinations') && route.request().method() === 'POST') {
    created = route.request().postDataJSON();
    return route.fulfill({ json: { signing_key: 'example-one-time-key' } });
  }
  if (path.endsWith('/webhook-destinations/wh_finance/test'))
    return route.fulfill({ json: { status: 204 } });
  let json = [];
  if (path.endsWith('/webhook-destinations'))
    json = {
      items: [
        {
          name: 'Operations',
          id: 'wh_01234567-89ab-cdef-0123-456789abcdef',
          status: 'suspended',
          authentication: { type: 'api_key' },
          unsigned: true,
          delivery: {},
        },
        {
          name: 'Finance notifications',
          id: 'wh_finance',
          status: 'active',
          authentication: { type: 'bearer', secret: 'identity' },
          headers: { 'X-Source': 'Finance' },
          secret_headers: { 'X-Key': { secret: 'identity' } },
          delivery: {},
          url: 'https://example.org/events',
        },
      ],
      usage: { wh_finance: { invoice: 'Invoice processing' } },
      limit: 512,
    };
  if (path.endsWith('/runs')) json = runs;
  if (path.endsWith('/run-counts')) json = { completed: 2, total: 2, open: 0, failed: 0 };
  if (path.endsWith('/history')) {
    const linkedId = 'older run+#1';
    const run = path.endsWith('/' + encodeURIComponent(linkedId) + '/history')
      ? { ...runs[0], workflow_id: linkedId }
      : runs.find((r) => path.endsWith('/' + r.workflow_id + '/history'));
    json = {
      run,
      events: [],
      trace: {
        nodes: [
          {
            sequence: 1,
            step_id: 'validate',
            type: 'activity',
            status: 'completed',
            started_at: run.created_at,
            finished_at: run.completed_at,
          },
        ],
      },
    };
  }
  if (path.endsWith('/webhook-deliveries')) {
    const q = new URL(route.request().url()).searchParams;
    const run_id = q.get('run_id');
    requests.push({ run_id, method: route.request().method(), id: q.get('id') });
    const data = [
      ['run.completed', 'finance', 'delivered', [503, 503, 204]],
      ['node.completed', 'finance', 'failed', [503, 503, 503]],
      ['node.scheduled', 'ops', 'delivered', [200]],
      ['run.started', 'ops', 'delivered', [202]],
    ];
    const rows =
      run_id === 'execution-1'
        ? data.map(([event, dest, status, codes], i) => {
            const created = Date.parse('2026-12-16T09:10:01Z') - i * 300;
            return {
              id: 'del_' + i,
              run_id,
              event,
              event_id: 'evt_demo_' + i,
              destination_id: dest,
              status,
              created_at: new Date(created).toISOString(),
              error: status === 'failed' ? 'HTTP 503' : '',
              attempts: codes.map((code, n) => ({
                at: new Date(created + [0, 30000, 90000][n]).toISOString(),
                status: code,
                duration_ms: [341, 244, 112][n],
              })),
            };
          })
        : [];
    const delivery = rows.find((d) => d.id === q.get('id'));
    const items = rows.filter((d) => !q.get('status') || q.get('status') === d.status);
    json = delivery
      ? { delivery, payload: { event_type: delivery.event, invoice: 'INV-1042' } }
      : {
          items,
          total: items.length,
          counts: rows.length ? { delivered: 3, failed: 1 } : {},
          destinations: rows.length
            ? { finance: 'Finance notifications', ops: 'Operations alerts' }
            : {},
        };
    if (route.request().method() === 'POST') {
      requests.at(-1).body = route.request().postDataJSON();
      json = { results: { del_1: 'accepted' } };
    }
  }
  if (path.endsWith('/hierarchy')) json = { root: org, children: [], max_children: 3 };
  if (path.endsWith('/orgs/creation'))
    json = { can_create: true, can_create_root: true, parents: [], max_children: 3 };
  if (path.endsWith('/environment')) json = {};
  if (path.endsWith('/connections') || path.endsWith('/secrets'))
    json = { configured: true, items: [] };
  if (path.endsWith('/definitions'))
    json = [{ id: 'main', name: 'Main', latest_version: 1, published_kind: 'main' }];
  if (path.endsWith('/secrets')) json = { configured: true, items: [{ name: 'identity' }] };
  return route.fulfill({ json });
});

async function open(section) {
  await page.goto(
    new URL('/management/' + section, process.env.RUNLOOM_UI_URL || 'http://localhost:4200').href,
  );
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate((org) => {
    const auth = window.ng.getComponent(document.querySelector('app-root')).auth;
    auth.bearer = async () => 'synthetic';
    auth.profile.set({
      user: { id: 'user', name: 'Alex Morgan', email: 'alex@example.org' },
      organizations: [org],
    });
    auth.organizationId.set(org.id);
    auth.teamId.set(org.teams[0].id);
    auth.signedIn.set(true);
  }, org);
}

const button = (name) => page.getByRole('button', { name, exact: true });
try {
  await open('webhooks');
  await page.getByText('Finance notifications').waitFor();
  const table = page.getByRole('table', { name: 'Webhook destinations' });
  const destinations = table.getByRole('rowheader');
  const operations = table.getByRole('group', { name: 'Actions for Operations' });
  assert.match(await destinations.first().innerText(), /Finance notifications/);
  assert.ok(await operations.getByRole('button', { name: 'Send test event' }).isDisabled());
  assert.ok(await button('Resume').isVisible());
  assert.equal(await table.locator('summary').count(), 1);
  assert.equal(await table.getByText('API key').count(), 1);
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'], {
    origin: new URL(page.url()).origin,
  });

  const clipboard = () => page.evaluate(() => navigator.clipboard.readText());
  await destinations.first().getByRole('button', { name: 'Copy destination ID' }).click();
  await destinations.first().getByRole('button', { name: 'Copied' }).waitFor();
  assert.equal(await clipboard(), 'wh_finance');
  await capture('destinations');
  await button('Sort by name').click();
  await table.locator('th[aria-sort=descending]').waitFor();
  assert.match(await destinations.first().innerText(), /Operations/);
  await page.setViewportSize({ width: 390, height: 844 });
  await table.evaluate((el) => el.scrollIntoView({ block: 'center' }));
  await capture('destinations-mobile');
  assert.ok(
    await table.evaluate(
      (el) =>
        el.parentElement.scrollWidth <= el.parentElement.clientWidth &&
        el.getBoundingClientRect().right <= window.innerWidth,
    ),
  );
  await page.setViewportSize({ width: 1560, height: 1000 });
  const status = page.getByLabel('Filter by status');
  await status.selectOption('active');
  await operations.waitFor({ state: 'hidden' });
  assert.equal(await destinations.count(), 1);
  assert.ok(await button('Send test event').isEnabled());
  const confirmTest = page.getByRole('dialog', { name: 'Send test event?' });
  await button('Send test event').click();
  await confirmTest.getByText(/Finance notifications/).waitFor();
  await confirmTest.getByRole('button', { name: 'Cancel' }).click();
  await confirmTest.waitFor({ state: 'hidden' });
  assert.deepEqual(writes, []);
  await button('Send test event').click();
  await confirmTest.getByRole('button', { name: 'Send test event' }).click();
  await page.getByRole('status').filter({ hasText: 'Test delivered · HTTP 204' }).waitFor();
  assert.deepEqual(writes, ['/api/v1/studio/webhook-destinations/wh_finance/test']);
  assert.equal(await button('Previous').count(), 0);
  await button('Add webhook').click();
  await checkBackdrop(page.getByRole('dialog'));
  await page.getByLabel('Name', { exact: true }).fill('Invoice processing');
  await page.getByLabel('Destination URL', { exact: true }).fill('https://example.org/events');
  const editor = page.getByRole('dialog');
  await button('Copy destination URL').click();
  await editor.getByRole('button', { name: 'Copied' }).waitFor();
  assert.equal(await clipboard(), 'https://example.org/events');
  const format = editor.getByLabel('Signed content');
  assert.equal(await format.inputValue(), 'id_timestamp_body');
  assert.equal(await editor.getByLabel('Signature encoding').inputValue(), 'hex');
  const signatureHeader = editor.getByLabel('Signature header');
  assert.equal(await signatureHeader.inputValue(), 'Webhook-Signature');
  assert.equal(await editor.getByLabel('Signature prefix').inputValue(), 'sha256=');
  await editor.getByText(/d26437ff05f88b726f/).waitFor();
  await format.selectOption('timestamp_body');
  await editor.getByLabel('Signature encoding').selectOption('base64');
  await format.selectOption('body');
  await signatureHeader.fill('X-Event-MAC');
  await editor.getByText(/Only the body is signed/).waitFor();
  await editor.getByLabel('Sign with HMAC-SHA256').uncheck();
  await format.waitFor({ state: 'detached' });
  await editor.getByLabel('Sign with HMAC-SHA256').check();
  assert.equal(await format.inputValue(), 'body');
  await editor.getByText(/Private destination/).waitFor();
  assert.equal(await editor.locator('input[name="private"]').count(), 0);
  assert.ok(await button('Save').isDisabled());
  await editor.locator('select[name="authentication"]').selectOption('bearer');
  await editor.locator('select[name="secret"]').selectOption({ label: 'identity' });
  await button('+ Add header').click();
  await editor.getByPlaceholder('X-Source').fill('x-event-mac');
  await editor.getByText(/Runloom sets X-Event-MAC/).waitFor();
  assert.ok(await button('Save').isDisabled());
  await editor.getByPlaceholder('X-Source').fill('X-Source');
  await editor.getByPlaceholder('Runloom').fill('Finance');
  await button('+ Add secret header').click();
  await editor.getByPlaceholder('X-API-Key').fill('x-source');
  await editor
    .getByRole('combobox', { name: 'Team secret', exact: true })
    .selectOption({ label: 'identity' });
  await editor.getByText(/Each header name must be unique/).waitFor();
  assert.ok(await button('Save').isDisabled());
  await editor.getByPlaceholder('X-API-Key').fill('X-Key');
  await button('+ Add header').click();
  await button('Remove header 2').click();
  await page.setViewportSize({ width: 390, height: 844 });
  assert.ok(
    await editor.evaluate(
      (d) =>
        d.scrollWidth <= d.clientWidth &&
        d.querySelector('.hook-body').scrollWidth <= d.querySelector('.hook-body').clientWidth,
    ),
  );
  await editor.locator('.hook-body').evaluate((el) => (el.scrollTop = 0));
  if (process.env.WEBHOOK_SCREENSHOT)
    await page.screenshot({ path: process.env.WEBHOOK_SCREENSHOT + '.mobile.png' });
  await page.setViewportSize({ width: 1560, height: 1000 });
  await editor.locator('.hook-body').evaluate((el) => (el.scrollTop = 0));
  if (process.env.WEBHOOK_SCREENSHOT)
    await page.screenshot({ path: process.env.WEBHOOK_SCREENSHOT });
  await button('Save').click();
  const reveal = page.getByRole('dialog').filter({ hasText: 'Save your signing key' });
  await reveal.getByRole('button', { name: 'Copy signing key' }).click();
  await reveal.getByRole('button', { name: 'Copied' }).waitFor();
  assert.equal(await clipboard(), 'example-one-time-key');
  await button('Done').click();
  await page.getByText('example-one-time-key', { exact: true }).waitFor({ state: 'detached' });
  await editor.waitFor({ state: 'hidden' });
  assert.equal(created.private, undefined);
  assert.deepEqual(created.authentication, { type: 'bearer', secret: 'identity' });
  assert.deepEqual(created.signing, {
    content: 'body',
    encoding: 'base64',
    header: 'X-Event-MAC',
    prefix: 'sha256=',
  });
  assert.deepEqual(created.headers, { 'X-Source': 'Finance' });
  assert.deepEqual(created.secret_headers, { 'X-Key': { secret: 'identity' } });
  await button('Edit destination').click();
  assert.equal(await editor.getByPlaceholder('Runloom').inputValue(), 'Finance');
  assert.equal(
    await editor.getByRole('combobox', { name: 'Team secret', exact: true }).inputValue(),
    'identity',
  );
  await page.waitForFunction(
    () => document.querySelector('input[name=name]')?.value === 'Finance notifications',
  );
  await editor.getByText(/This destination uses Standard Webhooks/).waitFor();
  await button('Configure signing').click();
  await format.waitFor();
  await button('Keep Standard Webhooks').click();
  await format.waitFor({ state: 'detached' });
  assert.equal(
    await page.getByLabel('Name', { exact: true }).inputValue(),
    'Finance notifications',
  );
  await button('Cancel').click();
  assert.equal(await button('Deliveries').count(), 0);
  assert.equal(await button('Failed deliveries').count(), 0);
  assert.deepEqual(requests, []);
  await open('runs');
  const modal = page.getByRole('dialog', { name: 'Run details' });

  const tab = (name) => modal.getByRole('button', { name, exact: true });
  const listUrl = page.url();
  await button('Open run invoice-processing-1').click();
  await tab('Execution').waitFor();
  const linkedUrl = page.url();
  assert.equal(linkedUrl, listUrl + '/invoice-processing-1');
  await page.goBack();
  await modal.waitFor({ state: 'hidden' });
  assert.equal(page.url(), listUrl);
  await page.goForward();
  await tab('Execution').waitFor();
  assert.equal(page.url(), linkedUrl);
  await page.keyboard.press('Escape');
  await modal.waitFor({ state: 'hidden' });
  assert.equal(page.url(), listUrl);
  await button('Open run invoice-processing-1').click();
  await tab('Execution').waitFor();
  assert.equal(await tab('Execution').getAttribute('aria-pressed'), 'true');
  assert.deepEqual(requests, []);
  await checkBackdrop(modal);
  await capture('run-execution');
  await tab('Webhooks').click();
  await modal.getByLabel('Select del_1').check();
  assert.ok(await tab('Replay selected (1)').isEnabled());
  await capture('run-webhooks');
  await tab('Inspect delivery').first().click();
  await page.getByText(/HTTP 204/).waitFor();
  await page.getByText(/"invoice"/).waitFor();
  await checkBackdrop(page.getByRole('dialog', { name: 'Delivery details' }));
  await capture('run-attempts');
  await button('Close').click();
  await modal.getByLabel('Delivery status').selectOption('failed');
  await tab('Apply filters').click();
  await modal.getByText(/1 matching deliver/).waitFor();
  await modal.getByLabel('Select del_1').check();
  assert.equal(await tab('Inspect delivery').count(), 1);
  const replay = page.getByRole('dialog', { name: 'Replay webhook events?' });
  await tab('Replay selected (1)').click();
  await replay.getByText(/send 1 webhook request/).waitFor();
  await replay.getByRole('button', { name: 'Cancel' }).click();
  assert.equal(
    requests.some((r) => r.method === 'POST'),
    false,
  );
  await tab('Replay selected (1)').click();
  await replay.getByRole('button', { name: 'Replay' }).click();
  await modal.getByText(/1 accepted/).waitFor();
  assert.deepEqual(requests.find((r) => r.method === 'POST').body.ids, ['del_1']);
  assert.ok(requests.every((r) => r.run_id === 'execution-1'));
  await tab('Execution').click();
  await modal.getByRole('heading', { name: 'Execution timeline' }).waitFor();
  await tab('Close details').click();
  await modal.waitFor({ state: 'hidden' });
  assert.equal(page.url(), listUrl);
  await page.setViewportSize({ width: 390, height: 800 });
  await button('Open run invoice-processing-2').click();
  await tab('Webhooks').click();
  await modal.getByText(/Draft runs require/).waitFor();
  assert.equal(requests.at(-1).run_id, 'execution-2');
  const bounds = await modal.boundingBox();
  assert(
    bounds.x >= 0 &&
      bounds.x + bounds.width <= 390 &&
      bounds.y >= 0 &&
      bounds.y + bounds.height <= 801,
  );
  assert.ok(await tab('Replay selected (0)').isDisabled());
  await tab('Close details').click();
  await modal.waitFor({ state: 'hidden' });
  assert.equal(page.url(), listUrl);
  // Direct entry has no in-app list entry to pop. Keep unrelated parameters when closing.
  await open('runs/older%20run%2B%231?source=test');
  await modal.getByText('older run+#1', { exact: true }).first().waitFor();
  await modal.getByRole('heading', { name: 'Execution timeline' }).waitFor();
  await tab('Close details').click();
  await modal.waitFor({ state: 'hidden' });
  assert.equal(page.url(), listUrl + '?source=test');
  assert.deepEqual(writes, [
    '/api/v1/studio/webhook-destinations/wh_finance/test',
    '/api/v1/studio/webhook-destinations',
    '/api/v1/studio/webhook-deliveries',
  ]);
  assert.deepEqual(errors, []);
  console.log('PASS destinations, execution toggle, run isolation, details and scoped replay');
} finally {
  await browser.close();
}
