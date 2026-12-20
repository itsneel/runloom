// Real federated Angular UI, synthetic session and mocked APIs; no live workflow effects.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const base = process.env.RUNLOOM_UI_URL || 'http://127.0.0.1:4300';
assert(['localhost', '127.0.0.1'].includes(new URL(base).hostname));
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.RUNLOOM_CHROME,
});
const page = await browser.newPage({ viewport: { width: 1600, height: 1000 } });
page.setDefaultTimeout(15000);
let definition = {
  schema_version: '1.0',
  id: 'autosave',
  name: 'Autosave example',
  kind: 'main',
  version: 0,
  trigger: { type: 'manual' },
  input_schema: { type: 'object' },
  steps: [
    { id: 'wait', type: 'wait', seconds: 1 },
    {
      id: 'payment',
      name: 'Wait for Signal',
      type: 'signal',
      prompt: 'Await payment',
      signal_name: 'payment.received',
      on_timeout: 'continue',
    },
  ],
};
let locked = true,
  writes = 0,
  publishes = 0,
  leases = 0;
const errors = [];
page.on('pageerror', (error) => errors.push(error.message));
let sends = 0;
try {
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname;

    const reply = (json) => route.fulfill({ json });
    if (path.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
    if (path.endsWith('/webhook-destinations/wh_test/test')) {
      sends++;
      return reply({ status: 200 });
    }
    if (path.endsWith('/webhook-destinations'))
      return reply({
        items: [
          {
            id: 'wh_test',
            name: 'Test receiver',
            status: 'active',
            authentication: { type: 'none' },
          },
          {
            id: 'wh_other',
            name: 'Other receiver',
            status: 'active',
            authentication: { type: 'none' },
          },
          {
            id: 'wh_unknown',
            name: 'Unknown settings',
            status: 'active',
            authentication: { type: 'none' },
          },
        ],
        effective_delivery: {
          wh_test: {
            maximum_attempts: 7,
            timeout_seconds: 22,
            max_age_hours: 36,
            retry_conflict: true,
          },
          wh_other: { maximum_attempts: 1, timeout_seconds: 1, max_age_hours: 1 },
        },
        events: ['run.started', 'node.started', 'node.completed', 'run.completed'],
        fields: [],
      });
    if (path.endsWith('/projects')) return reply([{ id: 'default', name: 'General' }]);
    if (path === '/api/v1/studio/definitions') {
      if (route.request().method() === 'POST') {
        writes++;
        definition = route.request().postDataJSON();
        return reply(definition);
      }
      return reply([
        {
          id: definition.id,
          name: definition.name,
          project_id: 'default',
          latest_version: 0,
          has_draft: true,
        },
      ]);
    }
    if (path.endsWith('/edit-lock')) {
      if (route.request().method() === 'POST') {
        leases++;
        if (locked)
          return route.fulfill({ status: 409, json: { detail: 'Another editor holds the lock.' } });
      }
      return reply({
        locked: route.request().method() !== 'GET',
        owner: 'tester',
        ttl_seconds: 60,
      });
    }
    if (path.endsWith('/definitions/autosave')) return reply(definition);
    if (path.endsWith('/validate'))
      return reply({ valid: true, definition: route.request().postDataJSON() });
    if (path.endsWith('/publish')) {
      publishes++;
      return reply(definition);
    }
    if (path.endsWith('/health')) return reply({ temporal: true, database: true });
    return reply([]);
  });
  await page.goto(base + '/workflows');
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate(() => {
    const auth = window.ng.getComponent(document.querySelector('app-root')).auth;
    auth.bearer = async () => 'synthetic-token';
    auth.profile.set({
      user: { id: 'tester', email: 'test@example.test' },
      organizations: [
        {
          id: 'org',
          name: 'Test',
          role: 'owner',
          teams: [{ id: 'team', name: 'Team', role: 'admin' }],
        },
      ],
    });
    auth.organizationId.set('org');
    auth.teamId.set('team');
    auth.signedIn.set(true);
  });
  await page.getByRole('button', { name: 'Details for Autosave example', exact: true }).click();
  const name = page.getByLabel('Workflow name', { exact: true });
  assert(await name.isDisabled());

  const button = (name) => page.getByRole('button', { name, exact: true });
  await button('Webhooks (0)').click();
  const panel = page.getByRole('dialog', { name: 'Workflow webhooks' });
  const add = panel.getByRole('button', { name: 'Add subscription' });
  await add.click();
  await panel.getByText(/Could not enter edit mode/).waitFor();
  assert.equal(writes, 0);
  assert(await name.isDisabled());
  locked = false;
  await add.click();
  const opt = panel.getByLabel('Send events during draft runs');
  await opt.waitFor();
  assert.equal(leases, 2);
  assert.equal(await opt.isChecked(), false);
  assert(await name.isEnabled());
  const send = panel.getByRole('button', { name: 'Send test event' });
  const confirmation = page.getByRole('dialog', { name: 'Send test event?' });
  await send.click();
  await confirmation.getByText(/Test receiver/).waitFor();
  await page.keyboard.press('Escape');
  await confirmation.waitFor({ state: 'hidden' });
  assert.equal(sends, 0);
  await send.click();
  await confirmation.getByRole('button', { name: 'Send test event' }).click();
  await panel.getByText('Test delivered · HTTP 200').waitFor();
  assert.equal(sends, 1);
  await panel.getByText('Delivery and retries', { exact: true }).click();
  const inherit = panel.getByLabel('Use default delivery and retry settings');
  assert(await inherit.isChecked());
  const values = panel.getByLabel('Inherited delivery settings').locator('dd');
  await values.filter({ hasText: '22 seconds' }).waitFor();
  assert.deepEqual(await values.allInnerTexts(), ['7', '22 seconds', '36 hours', 'Enabled']);
  if (process.env.RUNLOOM_SCREENSHOT_DIR) {
    await panel
      .locator('details')
      .filter({ hasText: 'Delivery and retries' })
      .screenshot({
        path: process.env.RUNLOOM_SCREENSHOT_DIR + '/inherited-webhook-delivery.png',
      });
  }
  const destination = panel.getByRole('combobox', { name: 'Destination', exact: true });
  await destination.selectOption('wh_other');
  await values.filter({ hasText: 'Disabled' }).waitFor();
  assert.deepEqual(await values.allInnerTexts(), ['1', '1 second', '1 hour', 'Disabled']);
  await destination.selectOption('wh_unknown');
  await panel.getByText('Delivery settings are unavailable for this destination.').waitFor();
  assert.equal(await values.count(), 0);
  await destination.selectOption('wh_test');
  await inherit.uncheck();
  await panel.getByLabel('Total attempts').waitFor();
  assert.equal(await values.count(), 0);
  await panel.getByLabel('Total attempts').fill('4');
  await inherit.check();
  await values.filter({ hasText: '22 seconds' }).waitFor();
  assert.deepEqual(await values.allInnerTexts(), ['7', '22 seconds', '36 hours', 'Enabled']);
  await inherit.uncheck();
  assert.equal(await panel.getByLabel('Total attempts').inputValue(), '4');
  await inherit.check();
  await opt.check();
  const nodes = panel.locator('section').filter({ hasText: 'node events' });
  await nodes.getByRole('button', { name: 'Select all' }).click();
  await nodes.getByRole('button', { name: 'Clear all' }).waitFor();
  assert.equal(await nodes.locator('input:checked').count(), 2);
  await nodes.getByRole('button', { name: 'Clear all' }).click();
  await nodes.getByRole('button', { name: 'Select all' }).waitFor();
  assert.equal(await nodes.locator('input:checked').count(), 0);
  await panel.getByLabel('Event preset').selectOption({ label: 'Everything' });
  await panel.getByRole('button', { name: 'Save', exact: true }).click();
  await panel.getByText(/4 events · Published \+ draft/).waitFor();
  await panel.getByRole('button', { name: 'Remove subscription' }).click();
  await page
    .getByRole('dialog', { name: 'Remove subscription?' })
    .getByRole('button', { name: 'Cancel' })
    .click();
  await panel.getByText(/4 events · Published \+ draft/).waitFor();
  await panel.getByRole('button', { name: 'Close', exact: true }).click();
  await page.waitForFunction(
    () => document.querySelector('.unsaved-indicator')?.textContent.trim() === 'Saved',
  );
  assert.equal(definition.webhooks[0].include_draft_runs, true);
  assert.equal(definition.webhooks[0].delivery.inherit_defaults, true);
  assert.equal(definition.webhooks[0].delivery.timeout_seconds, undefined);
  assert.equal(definition.webhooks[0].events.length, 4);
  assert.equal(publishes, 0);
  await button('Edit Wait for Signal').click();
  const external = page.getByRole('checkbox', { name: 'External only', exact: true });
  await external.check();
  await page
    .locator('button.test-button')
    .filter({ hasText: /^Save$/ })
    .click();
  await page.waitForFunction(
    () => document.querySelector('.unsaved-indicator')?.textContent.trim() === 'Saved',
  );
  assert.equal(definition.steps[1].external_only, true);
  assert.equal(definition.steps[1].on_timeout, 'fail');
  await page.keyboard.press('Escape');
  await button('On Signal (0)').click();
  const signals = page.getByRole('dialog', { name: 'On Signal' });
  await signals.getByRole('checkbox', { name: 'External only', exact: true }).check();
  await signals.getByLabel('New signal handler event').fill('order.updated');
  await signals.getByRole('button', { name: 'Add signal handler' }).click();
  await signals.getByLabel(/^Signal handler event /).waitFor();
  await page.keyboard.press('Escape');
  await signals.waitFor({ state: 'hidden' });
  await button('On Signal (1)').waitFor();
  await page.waitForFunction(
    () => document.querySelector('.unsaved-indicator')?.textContent.trim() === 'Saved',
  );
  assert.equal(definition.signal_handlers[0].external_only, true);
  assert.equal(definition.signal_handlers[0].signal_name, 'order.updated');
  await button('Test workflow').click();
  await page.getByText('Live webhook delivery', { exact: true }).waitFor();
  await page.getByText(/External only requires a service account/).waitFor();
  assert.deepEqual(errors, []);
  console.log(
    'PASS lock conflict, automatic editing, Everything, draft opt-in, autosave and test warning.',
  );
} finally {
  await browser.close();
}
