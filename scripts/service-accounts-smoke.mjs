// UI regression with synthetic credentials only; no real identity/database writes.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
const page = await browser.newPage();
const errors = [];
page.on('pageerror', (error) => errors.push(error.message));
const accounts = [];
const firstSecret = 'synthetic-create-secret-not-a-real-credential';
const rotatedSecret = 'synthetic-rotation-secret-not-a-real-credential';
const mcpScopes = [
  'drafts:read',
  'drafts:write',
  'drafts:test',
  'workflows:publish',
  'workflows:read',
  'runs:start',
  'runs:read',
  'runs:cancel',
  'variables:read',
  'variables:create',
  'variables:update',
  'variables:delete',
  'secrets:read',
  'secrets:create',
  'secrets:update',
  'secrets:delete',
  'connections:read',
  'connections:create',
  'connections:update',
  'connections:delete',
];
let createBody, updateBody;
await page.route('**/api/**', async (route) => {
  const path = new URL(route.request().url()).pathname;
  const method = route.request().method();
  if (path === '/api/v1/auth/config') return route.fulfill({ status: 503, json: {} });
  if (path === '/api/v1/health') return route.fulfill({ json: { temporal: true, database: true } });
  if (path === '/api/v1/studio/projects')
    return route.fulfill({ json: [{ id: 'default', name: 'General' }] });
  if (path === '/api/v1/studio/definitions')
    return route.fulfill({
      json: [
        {
          id: 'main',
          name: 'Published main',
          latest_version: 3,
          published_versions: [1, 3],
          published_kind: 'main',
        },
        { id: 'child', name: 'Child', latest_version: 1, published_kind: 'child' },
      ],
    });
  if (path.startsWith('/api/v1/studio/definitions/'))
    return route.fulfill({
      json: {
        schema_version: '1.0',
        id: 'main',
        name: 'Published main',
        kind: 'main',
        version: 3,
        trigger: { type: 'manual' },
        steps: [],
        input_schema: { type: 'object' },
      },
    });
  if (path.endsWith('/mcp/access/status'))
    return route.fulfill({
      json: { enabled: true, connections: [], permissions: mcpScopes, events: [] },
    });
  if (path.endsWith('/service-accounts')) {
    if (method === 'GET') return route.fulfill({ json: accounts });
    createBody = route.request().postDataJSON();
    const account = {
      ...createBody,
      client_id: accounts.length ? `synthetic-client-id-${accounts.length}` : 'synthetic-client-id',
      status: 'active',
    };
    accounts.push(account);
    return route.fulfill({
      status: 201,
      json: { account, client_id: account.client_id, client_secret: firstSecret },
    });
  }
  if (path.endsWith('/service-accounts/synthetic-client-id') && method === 'PUT') {
    updateBody = route.request().postDataJSON();
    Object.assign(accounts[0], updateBody);
    return route.fulfill({ json: { updated: true } });
  }
  if (path.endsWith('/rotate'))
    return route.fulfill({
      json: { client_id: accounts[0].client_id, client_secret: rotatedSecret },
    });
  if (path.endsWith('/revoke')) {
    accounts[0].status = 'revoked';
    return route.fulfill({ json: { revoked: true, provider_disabled: true } });
  }
  return route.fulfill({ json: [] });
});

async function signIn() {
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate(() => {
    const shell = window.ng.getComponent(document.querySelector('app-root'));
    shell.auth.bearer = async () => 'synthetic-user-token';
    shell.auth.profile.set({
      user: { id: 'admin', email: 'admin@example.test' },
      organizations: [
        {
          id: 'org',
          name: 'Org',
          role: 'owner',
          teams: [{ id: 'team', name: 'Team', role: 'admin' }],
        },
      ],
    });
    shell.auth.organizationId.set('org');
    shell.auth.teamId.set('team');
    shell.auth.signedIn.set(true);
  });
  await page.getByRole('heading', { name: 'Service accounts', exact: true }).waitFor();
}
try {
  await page.goto(
    new URL('/management/service-accounts', process.env.RUNLOOM_UI_URL || 'http://localhost:4200')
      .href,
  );
  await signIn();
  const endpoint = page.locator('#consumer-api-url code');
  const copyEndpoint = page.getByRole('button', { name: 'Copy consumer API base URL' });
  await page.waitForFunction(() => document.querySelector('#consumer-api-url code')?.textContent);
  assert.equal(await endpoint.textContent(), new URL('/api/v1', page.url()).href);
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'], {
    origin: new URL(page.url()).origin,
  });
  await copyEndpoint.click();
  await page.locator('#consumer-api-url button.copied').waitFor();
  assert.equal(
    await page.evaluate(() => navigator.clipboard.readText()),
    await endpoint.textContent(),
  );
  await page.route('**/consumer-api.json', (route) =>
    route.fulfill({ json: { baseUrl: 'https://consumer.example.test/api/v1' } }),
  );
  await page.reload();
  await signIn();
  await page.waitForFunction(
    () =>
      document.querySelector('#consumer-api-url code')?.textContent ===
      'https://consumer.example.test/api/v1',
  );
  await copyEndpoint.click();
  await page.locator('#consumer-api-url button.copied').waitFor();
  assert.equal(
    await page.evaluate(() => navigator.clipboard.readText()),
    'https://consumer.example.test/api/v1',
  );
  await page.getByRole('textbox', { name: 'Service account name', exact: true }).fill('Billing');
  const cancelScope = page.getByRole('checkbox', { name: 'runs:cancel', exact: true });
  assert.equal(await cancelScope.isEnabled(), true);
  await cancelScope.check();
  await cancelScope.uncheck();
  await page.getByRole('button', { name: 'Add workflow grant', exact: true }).click();
  const picker = page.getByLabel('Published main workflow', { exact: true });
  assert.equal(await picker.locator('option[value="child"]').count(), 0);
  await picker.selectOption('main');
  await page.locator('summary').filter({ hasText: 'Allowed versions' }).click();
  await page.getByRole('checkbox', { name: 'Version 1', exact: true }).check();
  assert.equal(await page.getByRole('checkbox', { name: 'Version 2', exact: true }).count(), 0);
  await page.getByRole('button', { name: 'Create credentials', exact: true }).click();
  const secret = page.getByRole('textbox', { name: 'Service account client secret', exact: true });
  await secret.waitFor();
  assert.equal(await secret.inputValue(), firstSecret);
  assert.deepEqual(createBody.grants, [{ definition_id: 'main', versions: [1, 3] }]);
  assert(!createBody.scopes.includes('runs:cancel'));
  assert.equal(
    await page.getByRole('button', { name: 'Rotate secret', exact: true }).isDisabled(),
    true,
  );
  const persisted = await page.evaluate(() =>
    JSON.stringify({ local: { ...localStorage }, session: { ...sessionStorage } }),
  );
  assert(!persisted.includes(firstSecret));
  await page.getByRole('button', { name: 'I saved the secret — hide it', exact: true }).click();
  await secret.waitFor({ state: 'detached' });
  assert.equal(await secret.count(), 0);
  await page.reload();
  await signIn();
  assert.equal(await secret.count(), 0, 'Reload must not recover a secret');
  await page.getByRole('button', { name: 'Edit permissions', exact: true }).click();
  await page.getByText('Scopes cannot be changed after creation.', { exact: false }).waitFor();
  for (const scope of ['workflows:read', 'runs:start', 'runs:read', 'runs:cancel']) {
    const checkbox = page.getByRole('checkbox', { name: scope, exact: true });
    assert.equal(await checkbox.isDisabled(), true);
    assert.equal(await checkbox.isChecked(), createBody.scopes.includes(scope));
  }
  await page.getByLabel('Workflow access').selectOption({ label: 'All workflows in this team' });
  assert.equal(await page.getByRole('button', { name: 'Add workflow grant' }).count(), 0);
  await page
    .getByRole('textbox', { name: 'Service account name', exact: true })
    .fill('Billing updated');
  await page.getByRole('button', { name: 'Save permissions', exact: true }).click();
  await page.getByRole('heading', { name: 'Billing updated', exact: true }).waitFor();
  assert.equal(updateBody.all_workflows, true);
  assert.deepEqual(updateBody.grants, []);
  assert.deepEqual(updateBody.scopes, createBody.scopes);
  await page.getByRole('button', { name: 'Edit permissions', exact: true }).click();
  const access = page.getByLabel('Workflow access');
  await page.waitForFunction(
    () =>
      document
        .querySelector('select[name=workflowAccess]')
        ?.selectedOptions[0]?.textContent.trim() === 'All workflows in this team',
  );
  await access.selectOption({ label: 'Selected workflows' });
  await page.getByRole('button', { name: 'Save permissions' }).click();
  assert.equal(await access.getAttribute('aria-invalid'), 'true');
  assert.equal(await access.evaluate((el) => el === document.activeElement), true);
  assert.equal(updateBody.all_workflows, true);
  await page.getByRole('button', { name: 'Cancel editing' }).click();
  await page.getByRole('button', { name: 'Create credentials' }).waitFor();
  assert.equal(
    await cancelScope.isEnabled(),
    true,
    'Creation form should allow selecting scopes again',
  );
  await page.getByRole('button', { name: 'Rotate secret', exact: true }).click();
  await page.getByRole('dialog').getByTestId('dialog-cancel').click();
  await page.getByRole('dialog').waitFor({ state: 'hidden' });
  assert.equal(await secret.count(), 0, 'Canceled rotation must not reveal a new secret');
  await page.getByRole('button', { name: 'Rotate secret', exact: true }).click();
  await page.getByRole('dialog').getByTestId('dialog-confirm').click();
  await secret.waitFor();
  assert.equal(await secret.inputValue(), rotatedSecret);
  await page.getByRole('button', { name: 'I saved the secret — hide it', exact: true }).click();
  await page.getByRole('button', { name: 'Revoke account', exact: true }).click();
  await page.getByRole('dialog').getByTestId('dialog-confirm').click();
  await page.getByText(/Status: revoked/).waitFor();
  assert.equal(
    await page.getByRole('button', { name: 'Rotate secret', exact: true }).isDisabled(),
    true,
  );
  await page.getByRole('button', { name: 'MCP', exact: true }).click();
  const permissions = page.getByRole('checkbox', { name: 'Select all permissions' });
  await permissions.check();
  await page.waitForFunction(
    (count) => document.querySelectorAll('.scope-group input:checked').length === count,
    mcpScopes.length,
  );
  await page.getByLabel('drafts:write', { exact: true }).uncheck();
  await page.locator('.select-all input:indeterminate').waitFor();
  await permissions.check();
  await page.waitForFunction(
    (count) => document.querySelectorAll('.scope-group input:checked').length === count,
    mcpScopes.length,
  );
  await permissions.uncheck();
  await page.waitForFunction(
    () => document.querySelectorAll('.permissions input:checked').length === 0,
  );
  await page
    .getByRole('navigation', { name: 'MCP settings' })
    .getByRole('button', { name: 'Service accounts' })
    .click();
  await page.getByRole('link', { name: 'Create MCP service account' }).click();
  const kind = page.getByRole('combobox', { name: 'Account type' });
  assert.equal(await kind.inputValue(), 'mcp');
  assert.equal(await page.getByLabel('runs:start', { exact: true }).count(), 0);
  await kind.selectOption('consumer');
  assert.equal(await page.getByLabel('mcp:access', { exact: true }).count(), 0);
  await kind.selectOption('mcp');
  await page.getByLabel('Service account name').fill('Authoring only');
  assert.equal(await page.getByLabel('mcp:access', { exact: true }).isChecked(), true);
  await page.getByRole('button', { name: 'Create credentials' }).click();
  await secret.waitFor();
  assert.deepEqual(createBody.grants, []);
  assert.deepEqual(createBody.scopes, ['mcp:access']);
  await page.getByRole('button', { name: 'I saved the secret — hide it' }).click();
  await page.goto(new URL('/management/service-accounts', page.url()).href);
  await signIn();
  const create = page.getByRole('button', { name: 'Create credentials' });
  const accountsBefore = accounts.length;
  await page.getByRole('button', { name: 'Add workflow grant' }).click();
  await access.selectOption({ label: 'All workflows in this team' });
  await create.click();
  assert.equal(await page.getByLabel('Service account name').getAttribute('aria-invalid'), 'true');
  assert.equal(
    await page.getByLabel('Service account name').evaluate((el) => el === document.activeElement),
    true,
  );
  await page.getByLabel('Service account name').fill('Team integration');
  for (const scope of ['workflows:read', 'runs:start', 'runs:read']) {
    await page.getByRole('checkbox', { name: scope, exact: true }).uncheck();
  }
  await create.click();
  assert.equal(
    await page
      .getByRole('checkbox', { name: 'workflows:read', exact: true })
      .getAttribute('aria-invalid'),
    'true',
  );
  assert.equal(
    await page
      .getByRole('checkbox', { name: 'workflows:read', exact: true })
      .evaluate((el) => el === document.activeElement),
    true,
  );
  assert.equal(accounts.length, accountsBefore);
  await page.getByRole('checkbox', { name: 'runs:read', exact: true }).check();
  await create.click();
  await secret.waitFor();
  assert.equal(accounts.length, accountsBefore + 1);
  assert.equal(createBody.all_workflows, true);
  assert.deepEqual(createBody.grants, []);
  assert.deepEqual(createBody.scopes, ['runs:read']);
  assert.deepEqual(errors, []);
  console.log(
    'PASS published version selection, credential lifecycle, MCP scope selection, authoring-only and team-wide account creation',
  );
} catch (error) {
  console.error('Browser runtime errors:', errors);
  throw error;
} finally {
  await browser.close();
}
