// Use the Angular development host and Management remote. All team and recovery requests use synthetic data.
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
const corrected = process.env.RUNLOOM_TEST_CORRECT === '1';
const sample = {
  can_correct: true,
  workflow_id: 'run-2201',
  run_id: '9e9838e3-12b1-4225-b601-204819acd621',
  definition_id: 'invoice',
  name: 'Invoice reconciliation',
  version: 3,
  step: 'normalize',
  error: 'Transform step failed',
  failed_at: '2026-12-18T14:11:00Z',
  status: 'unresolved',
  first: 'normalize',
  effects: [],
  attempt_count: 0,
  history: [],
  can_resolve: true,
  policy: {
    enabled: true,
    max_attempts: 3,
    window_days: 7,
    operators: [],
    revision: 2,
  },
  viewers: [{ user_id: 'operator', email: 'sam@example.test' }],
};
const payment = {
  ...sample,
  workflow_id: 'run-2200',
  name: 'Payment collection',
  status: 'verification',
  step: 'charge',
  error: 'HTTP step failed',
  retry_blocked: 'Payment outcome unknown',
  blocked: 'Verify the payment outcome before manual resolution.',
  effects: ['charge · http'],
};
let submissions = 0,
  batchConfirmations = 0,
  batch;

await page.route('**/api/**', (route) => {
  const req = route.request(),
    { pathname: path } = new URL(req.url());

  const reply = (json) => route.fulfill({ json });
  if (path.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
  const run = {
    ...sample,
    temporal_run_id: sample.run_id,
    definition_version: 3,
    trigger_type: 'manual',
    temporal_status: 'failed',
    created_at: sample.failed_at,
    updated_at: sample.failed_at,
  };
  if (path.endsWith('/runs/run-2201/history'))
    return reply({ run, events: [], trace: { nodes: [] } });
  if (path.endsWith('/runs')) return reply([run]);
  if (path.endsWith('/run-counts')) return reply({ total: 1, failed: 1 });
  if (path.includes('/operations')) assert.equal(req.headers()['x-runloom-team'], 'team');
  if (path.endsWith('/operations')) return reply({ items: [sample, payment], next: '' });
  if (path.endsWith('/run-2200')) return reply(payment);
  if (path.endsWith('/run-2201')) return reply(sample);
  if (path.endsWith('/preview') && req.postDataJSON().batch_id) {
    batch = req.postDataJSON().batch_id;
    if (path.includes('run-2200')) return route.fulfill({ status: 409, json: {} });
  }
  if (path.endsWith('/preview'))
    return reply({
      plan:
        req.postDataJSON().method === 'correct'
          ? { ...sample, input_changes: { added: 0, changed: 1, removed: 0 } }
          : sample,
      method: req.postDataJSON().method,
      preview: 'plan',
      expires: '2026-12-19T10:00:00Z',
    });
  if (path.endsWith('/confirm')) {
    const body = req.postDataJSON();
    assert.equal(body.preview, 'plan');
    assert.equal(body.reason, 'Dependency restored');
    if (body.batch_id) {
      assert.equal(body.batch_id, batch);
      assert.equal(body.method, 'retry');
      batchConfirmations++;
      if (batchConfirmations === 1) return route.abort();
      return reply({ status: 'running' });
    }
    if (corrected) {
      assert.equal(body.method, 'correct');
      assert.deepEqual(body.input, { name: 'fixed-value' });
    }
    submissions++;
    sample.attempt_count = 1;
    sample.status = 'completed';
    sample.blocked = 'Already recovered';
    sample.history = [
      {
        id: 'plan',
        workflow_id: 'recovery-22',
        run_id: 'abc',
        created: sample.failed_at,
        actor: 'tester',
        reason: body.reason,
        status: 'completed',
      },
    ];
    return reply(sample.history[0]);
  }
  return reply([]);
});
const origin = new URL(process.env.RUNLOOM_UI_URL || 'http://localhost:4200').origin;

async function openStudio(path) {
  await page.goto(origin + path);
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
}
try {
  const button = (name) => page.getByRole('button', { name });
  const operations = page.locator('runloom-management runloom-operations');
  const sidebar = page.getByRole('button', { name: 'Operations', exact: true });
  await openStudio('/operations?failure=run-2201&team=other');
  await operations.getByText('Select the original team to open this failure.').waitFor();
  assert.equal(await operations.getByText('Original run ↗').count(), 0);
  assert.equal(await sidebar.getAttribute('aria-current'), 'page');
  await sidebar.click();
  await page.waitForURL(origin + '/operations');
  await operations.getByRole('alert').waitFor({ state: 'hidden' });
  await page.getByLabel('Select run-2201').check();
  await page.getByLabel('Select run-2200').check();
  await button('Preview node retries').click();
  const bulk = page.getByRole('dialog');
  await bulk.getByLabel('Reason for all ready items').fill('Dependency restored');
  await button('Confirm recovery (1)').click();
  await button('Retry unknown confirmations (1)').click();
  await bulk.getByText('Recorded · Recovering').waitFor();
  assert.equal(batchConfirmations, 2);
  await button('Done').click();
  await button(/Payment collection/).click();
  await page.getByText('Verify the payment outcome before manual resolution.').waitFor();
  assert.equal(await button(/^Preview restart$/).count(), 0);
  await button(/Invoice reconciliation/).click();
  await button(/^Preview restart$/).waitFor();
  if (process.env.RUNLOOM_CAPTURE)
    await page.screenshot({
      path: process.env.RUNLOOM_CAPTURE.replace('.png', '-queue.png'),
    });
  const failureURL = new URL(page.url());
  assert.equal(failureURL.pathname, '/operations');
  assert.equal(failureURL.searchParams.get('failure'), sample.workflow_id);
  assert.equal(failureURL.searchParams.get('team'), 'team');
  await openStudio(failureURL.pathname + failureURL.search);
  await operations.getByText('Original run ↗').click();
  await page.waitForURL((url) => url.pathname === '/management/runs/run-2201');
  await page.getByRole('dialog').getByText('Operations', { exact: true }).click();
  await page.waitForURL(failureURL.href);
  await operations.waitFor();
  if (corrected) {
    await button('Restart with corrected input').click();
    const field = page.getByLabel('Replacement input');
    await field.fill('[]');
    await button('Preview changes').click();
    await page.getByText('Enter a complete JSON object.').waitFor();
    await field.fill('{"name":"fixed-value"}');
    await button('Preview changes').click();
    await page.getByText(/1 changed/).waitFor();
    assert.equal(await page.getByText('fixed-value').count(), 0);
  } else await button(/^Preview restart$/).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByText(/No outputs are reused/).waitFor();
  assert.ok(await button('Restart workflow').isDisabled());
  await dialog.getByLabel('Reason').fill('Dependency restored');
  await page.keyboard.press('Escape');
  await button('Keep editing').click();
  assert.equal(await dialog.getByLabel('Reason').inputValue(), 'Dependency restored');
  if (process.env.RUNLOOM_CAPTURE) await page.screenshot({ path: process.env.RUNLOOM_CAPTURE });
  await button('Restart workflow').click();
  await page.getByText('Recovery run ↗').waitFor();
  await button('Recovery history').click();
  await page.getByText(/1 recovered/).waitFor();
  assert.equal(submissions, 1);
  assert.match(
    await page.getByText('Recovery run ↗').getAttribute('href'),
    /management\/runs\/recovery-22/,
  );
  await page.setViewportSize({ width: 390, height: 844 });
  assert.ok(
    await page.locator('runloom-operations').evaluate((el) => el.scrollWidth <= el.clientWidth),
  );
  assert.deepEqual(errors, []);
  console.log(
    'PASS Operations preview, blocked actions, reason, recovery tracking and mobile layout',
  );
} catch (e) {
  console.error(errors.slice(0, 3), (await page.locator('body').innerText()).slice(-550));
  throw e;
} finally {
  await browser.close();
}
