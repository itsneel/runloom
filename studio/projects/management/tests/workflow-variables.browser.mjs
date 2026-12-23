// Exercise the real Studio forms with a synthetic team and API.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(15000);
  const variables = {
    ORDERS_API_URL: 'https://sandbox.example.com/' + 'orders/'.repeat(16),
    SETTINGS: { retries: 3, enabled: false },
    NULL_VALUE: null,
    EMPTY_TEXT: '',
    ZERO: 0,
  };
  const privateHosts = { ORDERS_API_URL: 'sandbox.example.com' };
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.route('**/api/**', async (route) => {
    const request = route.request(),
      path = new URL(request.url()).pathname;
    if (path.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
    if (path.endsWith('/secrets'))
      return route.fulfill({ json: { configured: true, items: [{ name: 'orders-token' }] } });
    if (path.includes('/studio/environment')) {
      assert.equal(request.headers()['x-runloom-team'], 'team');
      if (request.method() === 'GET')
        return route.fulfill({
          json: { $version: 1, values: variables, private_http_hosts: privateHosts },
        });
      if (path.endsWith('/check-url')) {
        assert.equal(request.postDataJSON().url, 'https://sandbox.example.com');
        return route.fulfill({ json: { requires_auth: true } });
      }
      if (request.method() === 'PUT' && path.endsWith('/ORDERS_API_URL')) {
        assert.deepEqual(request.postDataJSON().private_auth, {
          method: 'bearer',
          secret: 'orders-token',
        });
      }
      const name = decodeURIComponent(path.split('/').at(-1));
      if (request.method() === 'PUT') variables[name] = request.postDataJSON().value;
      if (request.method() === 'DELETE') delete variables[name];
      return route.fulfill({ json: { name } });
    }
    return route.fulfill({ json: [] });
  });
  await page.goto(
    new URL('/management/secrets', process.env.RUNLOOM_UI_URL || 'http://localhost:4200').href,
  );
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate(() => {
    const { auth } = window.ng.getComponent(document.querySelector('app-root'));
    auth.bearer = async () => 'synthetic';
    auth.profile.set({
      user: { id: 'admin', email: 'admin@example.test' },
      organizations: [
        {
          id: 'org',
          name: 'Example',
          role: 'owner',
          teams: [{ id: 'team', name: 'Staging', role: 'admin' }],
        },
      ],
    });
    auth.organizationId.set('org');
    auth.teamId.set('team');
    auth.signedIn.set(true);
  });
  const tabs = page.getByRole('tablist', { name: 'Workflow configuration' });
  const secretsTab = tabs.getByRole('tab', { name: 'Secrets' });
  const variablesTab = tabs.getByRole('tab', { name: 'Variables' });
  await secretsTab.press('ArrowRight');
  await tabs.getByRole('tab', { name: 'Variables', selected: true }).waitFor();
  const panel = page.getByRole('tabpanel', { name: 'Variables' });
  const table = panel.getByRole('table');

  const row = (name) =>
    table.getByRole('row').filter({ has: page.getByRole('rowheader').filter({ hasText: name }) });
  for (const [key, display] of Object.entries({
    ORDERS_API_URL: variables.ORDERS_API_URL,
    SETTINGS: JSON.stringify(variables.SETTINGS, null, 2),
    EMPTY_TEXT: '""',
    NULL_VALUE: 'null',
    ZERO: '0',
  })) {
    assert.equal(await row(key).locator('pre').textContent(), display);
  }
  assert.equal(await table.getByRole('checkbox').count(), 0);
  await row('ORDERS_API_URL').getByText('Private', { exact: true }).waitFor();
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 900 });
    if (process.env.RUNLOOM_SCREENSHOT_DIR) {
      await page
        .locator('.configuration-card')
        .screenshot({ path: process.env.RUNLOOM_SCREENSHOT_DIR + '/variables-' + width + '.png' });
    }
    assert(await table.evaluate((el) => el.getBoundingClientRect().right <= innerWidth));
    assert(
      await row('ORDERS_API_URL')
        .locator('pre')
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
    );
  }
  await variablesTab.press('Home');
  await tabs.getByRole('tab', { name: 'Secrets', selected: true }).waitFor();
  await variablesTab.click();
  await panel.getByRole('button', { name: 'Edit ORDERS_API_URL', exact: true }).click();
  const editor = page.getByRole('dialog', { name: /variable/i });
  const value = editor.getByLabel('Value', { exact: true });
  await page.waitForFunction(
    (expected) => document.querySelector('dialog[open] textarea')?.value === expected,
    variables.ORDERS_API_URL,
  );
  await editor.getByText(/Private destination/).waitFor();
  assert.equal(await page.locator('select[name="authentication"]').count(), 1);
  assert.ok(await editor.getByRole('button', { name: 'Save variable' }).isDisabled());
  await editor.getByLabel('Team secret').selectOption('orders-token');
  await editor.getByRole('button', { name: 'Save variable' }).click();
  await editor.waitFor({ state: 'hidden' });
  await panel.getByRole('button', { name: 'Add variable', exact: true }).click();
  await editor.getByLabel('Name', { exact: true }).fill('BATCH_SIZE');
  await editor.getByLabel('Value format').selectOption('json');
  await value.fill('5');
  await editor.getByRole('button', { name: 'Save variable' }).click();
  await panel.getByText('Variable saved.').waitFor();
  assert.equal(variables.BATCH_SIZE, 5);
  assert.equal(await row('BATCH_SIZE').locator('pre').textContent(), '5');
  await panel.getByRole('button', { name: 'Edit BATCH_SIZE' }).click();
  await value.fill('100');
  await editor.getByRole('button', { name: 'Save variable' }).click();
  await editor.waitFor({ state: 'hidden' });
  assert.equal(await row('BATCH_SIZE').locator('pre').textContent(), '100');
  assert.equal(variables.BATCH_SIZE, 100);
  await panel.getByRole('button', { name: 'Edit BATCH_SIZE' }).click();
  await editor.getByRole('button', { name: 'Delete variable' }).click();
  await page.getByRole('dialog').getByTestId('dialog-confirm').click();
  await panel.getByText('Variable deleted.').waitFor();
  assert.equal(variables.BATCH_SIZE, undefined);
  assert.equal(await row('BATCH_SIZE').count(), 0);
  assert.deepEqual(errors, []);
  console.log('PASS Studio team variable create, edit, delete, plaintext display and typed JSON');
} finally {
  await browser.close();
}
