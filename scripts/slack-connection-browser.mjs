// Real Studio forms and canvas using isolated API responses.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.RUNLOOM_CHROME || undefined,
});
const page = await browser.newPage({ viewport: { width: 1520, height: 1000 } });
const base = process.env.RUNLOOM_UI_URL || 'http://127.0.0.1:4200';
assert(['127.0.0.1', 'localhost'].includes(new URL(base).hostname));
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
page.setDefaultTimeout(12000);
let connection,
  tests = 0;
let d = {
  schema_version: '1.0',
  id: 'slack-demo',
  name: 'Slack demo',
  kind: 'main',
  version: 0,
  trigger: { type: 'manual' },
  input_schema: { type: 'object' },
  steps: [],
};
await page.route('**/api/**', (r) => {
  const req = r.request(),
    p = new URL(req.url()).pathname,
    reply = (json) => r.fulfill({ json });
  if (p.endsWith('/auth/config')) return r.fulfill({ status: 503, json: {} });
  if (/\/connections\/conn-[a-f0-9-]+$/.test(p) && req.method() === 'PUT') {
    connection = req.postDataJSON();
    assert.equal(connection.password, 'xoxb-synthetic');
    delete connection.password;
    return reply({ ok: true });
  }
  if (connection && p.endsWith('/connections/' + connection.id + '/test')) {
    tests++;
    return reply({ ok: true });
  }
  if (p.endsWith('/connections'))
    return reply({ configured: true, items: connection ? [connection] : [] });
  if (p.endsWith('/projects')) return reply([{ id: 'default', name: 'General' }]);
  if (p.endsWith('/definitions')) {
    if (req.method() === 'POST') {
      d = req.postDataJSON();
      return reply(d);
    }
    return reply([
      { id: d.id, name: d.name, project_id: 'default', latest_version: 0, has_draft: true },
    ]);
  }
  if (p.endsWith('/edit-lock'))
    return reply({
      locked: req.method() === 'POST',
      owner: 'tester',
      owner_name: 'Tester',
      ttl_seconds: 60,
    });
  if (p.endsWith('/definitions/slack-demo')) return reply(d);
  if (p.endsWith('/catalog'))
    return reply({
      integrations: [
        {
          id: 'slack-send',
          provider: 'Slack',
          name: 'Send message',
          description: 'Send a message',
          mutates: true,
          documentation: 'https://docs.slack.dev/reference/methods/chat.postMessage/',
          parameters: [
            { name: 'channel', label: 'Channel ID', type: 'string', required: true },
            { name: 'text', label: 'Message', type: 'string', required: true },
          ],
        },
      ],
    });
  if (p.endsWith('/validate')) return reply({ valid: true, definition: req.postDataJSON() });
  if (p.endsWith('/health')) return reply({ temporal: true, database: true });
  return reply([]);
});

async function open(path) {
  await page.goto(base + path);
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate(() => {
    const a = window.ng.getComponent(document.querySelector('app-root')).auth;
    a.bearer = async () => 'synthetic';
    a.profile.set({
      user: { id: 'tester', email: 'example@example.test' },
      organizations: [
        {
          id: 'org',
          name: 'Org',
          role: 'owner',
          teams: [{ id: 'team', name: 'Team', role: 'admin' }],
        },
      ],
    });
    a.organizationId.set('org');
    a.teamId.set('team');
    a.signedIn.set(true);
  });
}
try {
  await open('/management/connections');
  await page.getByRole('button', { name: 'Add connection' }).click();
  const form = page.getByRole('dialog', { name: 'New connection' });
  assert(await form.evaluate((el) => el.matches(':modal')));
  await form.getByLabel('Provider').selectOption('slack');
  await form.locator('[name=name]').fill('Team Slack');
  assert.equal(await form.locator('[name=id]').count(), 0);
  await form.locator('[name=botToken]').fill('xoxb-synthetic');
  await form.getByRole('button', { name: 'Save connection' }).click();
  const savedRow = page
    .getByRole('row')
    .filter({ has: page.getByText('Team Slack', { exact: true }) });
  await savedRow.waitFor();
  await savedRow.getByText(connection.id, { exact: true }).waitFor();
  await form.waitFor({ state: 'hidden' });
  assert.equal(tests, 1);
  const editButton = savedRow.getByRole('button', { name: 'Edit connection Team Slack' });
  await editButton.click();
  const editDialog = page.getByRole('dialog', { name: 'Edit connection', exact: true });
  assert(await editDialog.evaluate((el) => el.matches(':modal')));
  await editDialog.getByLabel('Name', { exact: true }).fill('Unsaved rename');
  await page.keyboard.press('Escape');
  const discard = page.getByRole('dialog', { name: 'Discard connection changes?' });
  await discard.getByRole('button', { name: 'Cancel' }).click();
  assert.equal(await editDialog.getByLabel('Name', { exact: true }).inputValue(), 'Unsaved rename');
  await page.keyboard.press('Escape');
  await discard.getByRole('button', { name: 'Discard', exact: true }).click();
  await editDialog.waitFor({ state: 'hidden' });
  await page.waitForFunction(
    () => document.activeElement?.getAttribute('aria-label') === 'Edit connection Team Slack',
  );
  await open('/workflows');
  await page.getByRole('button', { name: 'Details for Slack demo' }).click();
  await page.getByRole('button', { name: 'Edit workflow', exact: true }).click();
  await page.getByRole('button', { name: 'Add node', exact: true }).click();
  await page
    .locator('.picker-row')
    .filter({ hasText: 'Send a message to a Slack channel' })
    .click();
  const panel = page.getByRole('dialog', { name: 'Node configuration' });
  await panel.getByLabel('Slack connection', { exact: true }).selectOption(connection.id);
  await panel.getByLabel('Channel ID', { exact: true }).fill('C123');
  await panel.getByLabel('Message', { exact: true }).fill('${input.message}');
  await panel.getByRole('button', { name: 'Save', exact: true }).click();
  await panel.waitFor({ state: 'detached' });
  assert.deepEqual(d.steps[0].integration, {
    operation: 'slack-send',
    connection_id: connection.id,
    parameters: { channel: 'C123', text: '${input.message}' },
  });
  assert.equal(JSON.stringify(d).includes('xoxb'), false);
  assert.deepEqual(errors, []);
  console.log(
    'PASS real Studio connection create/test, Slack picker and saved workflow; isolated HTTP fixtures.',
  );
} catch (e) {
  console.error((await page.locator('body').innerText()).slice(-3200));
  throw e;
} finally {
  await browser.close();
}
