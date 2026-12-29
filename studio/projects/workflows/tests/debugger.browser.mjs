// Real federated Angular UI, synthetic session and mocked APIs; no live workflow effects.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const base = process.env.RUNLOOM_UI_URL || 'http://127.0.0.1:4300';
assert(['localhost', '127.0.0.1'].includes(new URL(base).hostname));
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
const page = await browser.newPage({ viewport: { width: 1600, height: 1000 } });
page.setDefaultTimeout(20000);
let definition = {
  schema_version: '1.0',
  id: 'pay-first',
  name: 'Pay First',
  kind: 'main',
  version: 0,
  trigger: { type: 'manual' },
  input_schema: { type: 'object' },
  steps: [
    {
      id: 'charge',
      type: 'http',
      name: 'Charge payment',
      http: { method: 'POST', url: 'https://payments.example.test/charge' },
    },
    { id: 'wait', name: 'Delivery delay', type: 'wait', seconds: 1 },
  ],
};
let writes = 0,
  publishes = 0;
const errors = [];
let state;
let tests = 0;
let commands = [];
let blocked = true;
const charge = {
  id: 's/charge#1',
  path: 's/charge',
  node_id: 'charge',
  attempt: 1,
  type: 'http',
  status: 'pending',
};
const waiting = {
  id: 's/wait#1',
  path: 's/wait',
  node_id: 'wait',
  attempt: 1,
  type: 'wait',
  status: 'waiting',
  preview: { seconds: 1 },
};
const sample = {
  method: 'POST',
  url: 'https://payments.example.test/charge',
  headers: { Authorization: '••••••' },
  body: { invoice_id: 'INV-1' },
  variable: 'PAYMENTS_API_URL',
};
const issue = {
  category: 'destinations',
  severity: 'error',
  code: 'denied',
  message: 'PAYMENTS_API_URL resolves to a private address.',
  action: 'Ask a team admin to enable private access.',
  node_path: 'charge',
  field: 'http.url',
};
page.on('pageerror', (error) => errors.push(error.message));
try {
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname;

    const reply = (json) => route.fulfill({ json });
    if (path.endsWith('/connections') || path.endsWith('/storage-connections'))
      return reply({ items: [], connections: [] });
    if (path.endsWith('/definitions/checks'))
      return reply({
        status: blocked ? 'blocked' : 'passed',
        diagnostics: blocked ? [issue] : [],
        fingerprint: 'fp',
      });
    if (path.endsWith('/debug-capabilities')) return reply({ live_http: true });
    if (path.endsWith('/definitions/test-node')) {
      if (++tests > 8) throw Error('Preview storm');
      const body = route.request().postDataJSON();
      return reply({
        preview: sample,
        simulated: true,
        policy: { status: 'blocked', message: issue.message },
        fingerprint: 'fp',
        result: body.mock,
        error: body.mock ? undefined : 'Supply a mock response.',
      });
    }
    if (path.endsWith('/debug-sessions')) {
      const body = route.request().postDataJSON();
      state = {
        id: 's',
        status: 'paused',
        current: charge.id,
        current_node: charge.node_id,
        revision: 1,
        ready: [charge],
        history: [],
        mode: body.mode,
        breakpoints: body.breakpoints,
        fingerprint: 'fp',
      };
      return reply(state);
    }
    if (path.endsWith('/debug-sessions/s')) return reply(state);
    if (path.endsWith('/debug-sessions/s/commands')) {
      const body = route.request().postDataJSON();
      commands.push(body.action);
      state.revision++;
      if (body.action === 'mock') {
        state.history = [
          { ...charge, status: 'completed', preview: sample, result: body.value, origin: 'mock' },
        ];
        state.ready = [waiting];
        state.status = 'waiting';
        state.current = waiting.id;
        state.current_node = 'wait';
        state.waiting_for = 'wait';
        // Drop the acknowledgement after the server accepted the mock.
        return route.abort();
      }
      if (body.action === 'provide') {
        state.history.push({ ...waiting, status: 'completed', result: { waited_seconds: 1 } });
        state.ready = [];
        state.current = '';
        state.current_node = '';
        state.status = 'completed';
      }
      if (body.action === 'authorize') state.status = 'uncertain';
      return reply(state);
    }
    if (path.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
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
      return reply({
        locked: route.request().method() !== 'GET',
        owner: 'tester',
        ttl_seconds: 60,
      });
    }
    if (path.endsWith('/definitions/pay-first')) return reply(definition);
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

  const authenticate = async () => {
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
  };
  await authenticate();
  await page.getByRole('button', { name: 'Details for Pay First', exact: true }).click();
  const name = page.getByLabel('Workflow name', { exact: true });
  assert(await name.isDisabled());

  const button = (name, container = page) =>
    container.getByRole('button', { name, exact: typeof name === 'string' });

  const verify = async (selector) => {
    for (const [width, height, theme] of [
      [1560, 960, 'light'],
      [1280, 800, 'dark'],
      [390, 844, 'light'],
      [390, 844, 'dark'],
    ]) {
      await page.setViewportSize({ width, height });
      await page.emulateMedia({ colorScheme: theme });
      await page.waitForFunction(
        (theme) => document.documentElement.dataset.theme === theme,
        theme,
      );
      const el = page.locator(selector);
      const dimensions = await el.evaluate((el) => ({
        bounds: el.getBoundingClientRect().toJSON(),
        scroll: el.scrollWidth,
        width: el.clientWidth,
        overflow: [...el.querySelectorAll('section,header,footer,main')]
          .filter((e) => e.scrollWidth > e.clientWidth + 2)
          .map((e) => [e.tagName, e.className, e.scrollWidth, e.clientWidth]),
      }));
      console.log(selector, width, theme, dimensions.width, dimensions.scroll, dimensions.overflow);
      if (
        dimensions.scroll > dimensions.width + 2 ||
        dimensions.bounds.left < 0 ||
        dimensions.bounds.right > width + 2 ||
        dimensions.overflow.length > 0
      )
        errors.push('Overflow ' + selector + ' ' + width + ' ' + theme);
    }
    await page.setViewportSize({ width: 1560, height: 960 });
    await page.emulateMedia({ colorScheme: 'light' });
  };
  await page.keyboard.press('e');
  await button('Check').click();
  await page.getByText('Ask a team admin to enable private access.').waitFor();
  await verify('runloom-publish-checks dialog');
  await button('Open node').click();
  await button('Test node').click();
  const tester = page.locator('runloom-debug-node dialog');
  await tester.getByRole('combobox').selectOption({ label: 'Approved' });
  await button('Run node').click();
  const output = tester.locator('pre').filter({ hasText: /approved/ });
  await output.waitFor();
  await tester.getByText(/Destination blocked/).waitFor();
  await verify('runloom-debug-node dialog');
  const input = tester.getByLabel('Sample input', { exact: true });
  await input.fill('{"amount":2}');
  await output.waitFor({ state: 'detached' });
  await button('Reset').click();
  await page.waitForFunction(
    () => document.querySelector('runloom-debug-node textarea')?.value === '{}',
  );
  await page.keyboard.press('Escape');
  await tester.waitFor({ state: 'detached' });
  if (!(await button('Test node').evaluate((el) => el === document.activeElement)))
    errors.push('Focus lost after Test node close');
  await page.keyboard.press('Escape');
  await button('Debug').click();
  const dock = page.locator('runloom-debugger .dock');
  await button('Breakpoint on charge').click();
  const divider = dock.getByRole('separator');
  await divider.press('ArrowDown');
  await dock.locator('[aria-valuenow="420"]').waitFor();
  await button('Start debugging').click();
  await button('Test with mock').waitFor();
  await verify('runloom-debugger .dock');
  await button('Test with mock').click();
  await button('Run node').click();
  await button('Pin output').click();
  await button(/Back to debugger/).click();
  await button(/Step with pin/).click();
  await button('Reconnect').click();
  await button('Advance simulated time').click();
  await button('Collapse debugger').click();
  await button('Reopen debugger').click();
  await button('Close debugger').click();
  assert.equal(writes, 0);
  await button('Publish').click();
  await button('Publish', page.getByRole('dialog', { name: 'Publish workflow' })).click();
  const checks = page.getByRole('dialog', { name: 'Publish checks' });
  await checks.getByText(issue.action).waitFor();
  assert(await button('Publish', checks).isDisabled());
  assert.equal(publishes, 0);
  blocked = false;
  await button('Check again', checks).click();
  const publishing = page.waitForResponse((response) =>
    new URL(response.url()).pathname.endsWith('/publish'),
  );
  await button('Publish', checks).click();
  await checks.waitFor({ state: 'detached' });
  await publishing;
  assert.equal(publishes, 1);
  await page.reload();
  await authenticate();
  await button('Debug').click();
  await dock.getByRole('combobox').selectOption({ label: 'Hybrid' });
  await button('Start debugging').click();
  await button('Review live request').click();
  await button('Cancel', page.getByRole('dialog', { name: /Send a real/ })).click();
  assert.equal(commands.length, 2);
  await button('Review live request').click();
  await button('Send once').click();
  await page.getByText(/The request may have completed/).waitFor();
  assert(await button(/Restart/).isDisabled());
  console.log('commands', commands, 'errors', errors);
  assert.deepEqual(commands, ['mock', 'provide', 'authorize']);
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}
