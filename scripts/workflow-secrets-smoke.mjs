// Real Go vault/routes and isolated file storage; synthetic authentication only.
// Start TestPromptBrowserAPI with RUNLOOM_PROMPT_BROWSER=1 RUNLOOM_SECRETS_BROWSER=1 RUNLOOM_DASHBOARD_BROWSER=1.
import assert from 'node:assert/strict';
const backend = process.env.RUNLOOM_PROMPT_API || 'http://127.0.0.1:17290';
const fixture = await (await fetch(backend + '/fixture')).json();
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
const page = await browser.newPage({ viewport: { width: 1600, height: 1050 } });
page.setDefaultTimeout(15000);
const errors = [];
page.on('pageerror', (error) => errors.push(error.message));
let failSave = true;
let token = 'admin';
const endpoint = `/api/v1/studio/orgs/${fixture.org}/teams/${fixture.team}/secrets`;
await page.route('**/api/**', async (route) => {
  const request = route.request(),
    url = new URL(request.url());
  if (url.pathname.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
  if (url.pathname.endsWith('/health'))
    return route.fulfill({ json: { temporal: true, database: true } });
  if (request.method() === 'PUT' && url.pathname.includes('/secrets/')) {
    assert.deepEqual(Object.keys(request.postDataJSON()), ['value']);
    if (failSave) {
      failSave = false;
      // Deliberately echo a synthetic credential to prove the UI does not display error bodies.
      return route.fulfill({ status: 503, json: { error: 'synthetic-do-not-echo' } });
    }
  }
  const response = await route.fetch({
    url: backend + url.pathname + url.search,
    headers: { ...request.headers(), authorization: 'Bearer ' + token },
  });
  return route.fulfill({ response });
});

const metadata = async (path = endpoint, credential = token) => {
  const response = await fetch(backend + path, {
    headers: { authorization: 'Bearer ' + credential },
  });
  assert.equal(response.status, 200);
  return response.json();
};
try {
  await page.goto(process.env.RUNLOOM_UI_URL || 'http://localhost:4420');
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate((fixture) => {
    const shell = window.ng.getComponent(document.querySelector('app-root')),
      auth = shell.auth;
    shell.error = '';
    auth.bearer = async () => 'synthetic';
    auth.profile.set({
      user: { id: 'admin', email: 'admin@example.test' },
      organizations: [
        {
          id: fixture.org,
          name: 'Test organization',
          role: 'owner',
          teams: [
            { id: fixture.team, name: 'Team', role: 'admin' },
            { id: fixture.other_team, name: 'Other team', role: 'admin' },
          ],
        },
      ],
    });
    auth.organizationId.set(fixture.org);
    auth.teamId.set(fixture.team);
    auth.signedIn.set(true);
  }, fixture);
  await page.getByRole('button', { name: 'Secrets and variables', exact: true }).click();
  const vault = page.locator('runloom-workflow-secrets');
  const add = vault.getByRole('button', { name: 'Add secret', exact: true });
  await add.click();
  const name = vault.getByLabel('Secret name', { exact: true });
  const value = vault.getByLabel('Secret value', { exact: true });
  const save = vault.getByRole('button', { name: 'Save secret', exact: true });
  assert.equal(await vault.getByLabel('Secret origin', { exact: true }).count(), 0);
  await name.fill('INVALID NAME');
  await value.fill('synthetic-do-not-echo');
  await save.click();
  assert.equal(await name.getAttribute('aria-invalid'), 'true');
  assert.equal(await name.evaluate((el) => el === document.activeElement), true);
  await name.fill('billing-api');
  await save.click();
  await vault.getByText(/Secret storage is not configured/).waitFor();
  assert.ok(!(await vault.innerText()).includes('synthetic-do-not-echo'));
  assert.equal(await value.inputValue(), '');
  assert.equal((await metadata()).items.length, 0);
  await value.fill('synthetic-first-value');
  await save.click();
  await vault.getByText('Secret saved. Its value cannot be retrieved.', { exact: true }).waitFor();
  let listed = await metadata();
  assert.equal(listed.configured, true);
  assert.deepEqual(Object.keys(listed.items[0]).sort(), ['name', 'updated_at']);
  assert.equal(listed.items[0].name, 'billing-api');
  assert.ok(!JSON.stringify(listed).includes('synthetic-first-value'));
  assert.equal(await value.inputValue(), '');
  assert.ok(
    !(await page.evaluate(() => JSON.stringify({ ...localStorage, ...sessionStorage }))).includes(
      'synthetic-first-value',
    ),
  );
  const other = endpoint.replace(`/teams/${fixture.team}/`, `/teams/${fixture.other_team}/`);
  assert.equal((await metadata(other)).items.length, 0);
  await vault.getByRole('button', { name: 'Edit secret billing-api' }).click();
  await value.fill('synthetic-replacement');
  await vault.getByRole('button', { name: 'Replace secret', exact: true }).click();
  await page.getByRole('dialog').getByTestId('dialog-confirm').click();
  await page.waitForFunction(
    () => document.querySelector('[aria-label="Secret name"]').value === '',
  );
  assert.equal((await metadata()).items.length, 1);
  const viewerWrite = await fetch(backend + endpoint + '/denied', {
    method: 'PUT',
    headers: { authorization: 'Bearer viewer', 'Content-Type': 'application/json' },
    body: JSON.stringify({ value: 'synthetic' }),
  });
  assert.equal(viewerWrite.status, 403);
  assert.equal((await metadata(endpoint, 'viewer')).items.length, 1);
  await vault.getByRole('button', { name: 'Delete secret billing-api', exact: true }).click();
  await page.getByRole('dialog').getByTestId('dialog-confirm').click();
  await vault.getByText('No workflow secrets in this team.', { exact: true }).waitFor();
  assert.equal((await metadata()).items.length, 0);
  token = 'editor';
  await page.evaluate((fixture) => {
    const { auth } = window.ng.getComponent(document.querySelector('app-root'));
    auth.profile.set({
      user: { id: 'editor', email: 'editor@example.test' },
      organizations: [
        {
          id: fixture.org,
          name: 'Test organization',
          role: 'member',
          teams: [{ id: fixture.team, name: 'Team', role: 'editor' }],
        },
      ],
    });
  }, fixture);
  await page.getByRole('button', { name: 'Secrets and variables', exact: true }).click();
  await add.click();
  const create = save;
  await name.fill('editor-key');
  await value.fill('synthetic-editor-value');
  await create.click();
  await vault.getByText('editor-key', { exact: true }).waitFor();
  assert.deepEqual(
    (await metadata()).items.map((item) => item.name),
    ['editor-key'],
  );
  await add.click();
  await name.fill('editor-key');
  await value.fill('blocked-replacement');
  await create.click();
  assert.equal(await name.getAttribute('aria-invalid'), 'true');
  assert.equal(await name.evaluate((el) => el === document.activeElement), true);
  assert.equal(await vault.getByRole('button', { name: /delete/i }).count(), 0);
  await name.fill('');
  await value.fill('');
  await page.keyboard.press('Escape');
  await page.getByRole('tab', { name: 'Variables' }).click();
  await page.getByRole('button', { name: 'Add variable' }).click();
  const variable = page.getByRole('dialog', { name: 'Add variable' });
  await variable.getByLabel('Name', { exact: true }).fill('EDITOR_VALUE');
  await variable.getByLabel('Value', { exact: true }).fill('Example text');
  await variable.getByRole('button', { name: 'Save variable' }).click();
  const variableRow = page.getByRole('row').filter({ hasText: 'EDITOR_VALUE' });
  await variableRow.getByText('Example text').waitFor();
  assert.equal(await variableRow.getByRole('button').count(), 0);
  assert.equal(
    await page.getByRole('button', { name: 'Service accounts', exact: true }).count(),
    0,
  );
  await page.getByRole('button', { name: 'Connections', exact: true }).click();
  await page.getByRole('button', { name: 'Add connection' }).click();
  const form = page.locator('.connection-form');
  await form.locator('[name="name"]').fill('Editor reporting');
  await form.locator('[name="host"]').fill('db.example.test');
  await form.locator('[name="database"]').fill('reporting');
  await form.locator('[name="username"]').fill('reporter');
  await form.locator('[name="password"]').fill('synthetic-browser-test');
  await form.getByLabel('Enabled', { exact: true }).uncheck();
  await form.getByRole('button', { name: 'Save connection' }).click();
  const connectionRow = page.getByRole('row').filter({ hasText: 'Editor reporting' });
  await connectionRow.waitFor();
  assert.equal(await connectionRow.getByRole('button', { name: /edit|delete/i }).count(), 0);
  assert.deepEqual(errors, []);
  console.log(
    'PASS real Go vault browser save/replace/delete, value-only contract, failure recovery, redaction and editor permissions for secrets, variables and connections',
  );
} finally {
  await browser.close();
  await fetch(backend + '/done', { method: 'POST' });
}
