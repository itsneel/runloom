// Real federated Angular components with synthetic APIs. No external side effects.
import assert from 'node:assert/strict';
import { exerciseCodeEditor } from './helpers/code-editor.mjs';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const base = process.env.RUNLOOM_UI_URL || 'http://127.0.0.1:4300';
assert(['localhost', '127.0.0.1'].includes(new URL(base).hostname));
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
const page = await browser.newPage({ viewport: { width: 1600, height: 1100 } });
page.setDefaultTimeout(20000);
const errors = [];
page.on('pageerror', (error) => errors.push(error.message));
let catalogFails = true;
let secretRequests = 0;
const request = {
  method: 'POST',
  url: 'https://api.example.com/invoices',
  body: { id: '${input.id}' },
  handled_statuses: [409],
  headers: { Accept: 'application/json' },
};
let definition = {
  schema_version: '1.0',
  id: 'building',
  name: 'Building nodes',
  kind: 'main',
  version: 0,
  trigger: { type: 'manual' },
  input_schema: { type: 'object' },
  output: null,
  steps: [
    {
      id: 'map',
      name: 'Map fields',
      type: 'transform',
      data: {
        operation: 'map',
        source: '${input}',
        fields: [{ name: 'name', value: '${item.name}' }],
      },
    },
    {
      id: 'each',
      name: 'Each item',
      type: 'foreach',
      foreach: { items: '${input.items}', output: '${loop.item}', concurrency: 2 },
      branches: [{ id: 'body', steps: [{ id: 'pause-item', type: 'wait', seconds: 1 }] }],
    },
    {
      id: 'ai',
      name: 'AI task',
      type: 'llm',
      prompt: 'Classify this message',
      model: 'test-model',
    },
    {
      id: 'send',
      name: 'Send message',
      type: 'integration',
      integration: { operation: '', secret: '', parameters: {} },
    },
    { id: 'call', name: 'Fetch invoices', type: 'http', http: request },
    {
      id: 'retry',
      name: 'Retry request',
      type: 'repeat',
      repeat: {
        until: { left: '${loop.index}', operator: 'equals', right: 1 },
        max_iterations: 3,
        output: '${loop.index}',
      },
      branches: [{ id: 'body', steps: [{ id: 'attempt', type: 'wait', seconds: 1 }] }],
    },
    {
      id: 'parallel',
      name: 'Check routes',
      type: 'parallel',
      branches: ['east', 'west'].map((id) => ({
        id,
        steps: [{ id: 'wait-' + id, type: 'wait', seconds: 1 }],
      })),
    },
    {
      id: 'route-invoice',
      name: 'Route invoice',
      type: 'code',
      with: { amount: 1 },
      code: {
        runtime: 'quickjs-ng-0.11.0-v1',
        source:
          '// Route invoices above the review limit.\nconst limit=10000; const amount=Number(input.amount); if(!Number.isFinite(amount)){throw new Error("Invalid invoice amount");} const route=amount>limit?"manual":"automatic"; return {invoice:input.invoice,amount,route};',
      },
    },
  ],
};
try {
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname;

    const reply = (json) => route.fulfill({ json });
    if (path.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
    if (path === '/api/v1/studio/orgs/org/teams/team/secrets') {
      secretRequests++;
      return reply({ items: [{ name: 'billing-api' }, { name: 'billing-backup' }] });
    }
    if (path.endsWith('/definitions/building/test'))
      return reply({ workflow_id: 'parent', run_id: 'parent-execution' });
    if (path.includes('/runs/')) {
      if (path.endsWith('/history')) return reply({ run: { input: {} }, events: [], steps: [] });
      const id = path.split('/').at(-1);
      const relation =
        id === 'parent'
          ? { child_workflows: { invoices: 'child', legacy: 'legacy' } }
          : { parent_workflow_id: 'parent' };
      return reply({
        workflow_id: id,
        run_id: id === 'legacy' ? undefined : id + '-execution',
        temporal_status: 'completed',
        state: { status: 'completed', is_test: true, ...relation },
      });
    }
    if (path.endsWith('/projects')) return reply([{ id: 'default', name: 'General' }]);
    if (path.endsWith('/connections'))
      return reply({
        items: [{ id: 'team-slack', name: 'Team Slack', provider: 'slack', enabled: true }],
      });
    if (path === '/api/v1/studio/definitions' && route.request().method() === 'POST') {
      definition = route.request().postDataJSON();
      return reply(definition);
    }
    if (path === '/api/v1/studio/definitions')
      return reply([
        {
          id: 'building',
          name: 'Building nodes',
          project_id: 'default',
          latest_version: 0,
          has_draft: true,
        },
      ]);
    if (path.endsWith('/edit-lock'))
      return reply({
        locked: route.request().method() === 'POST',
        owner: 'tester',
        owner_name: 'Tester',
        ttl_seconds: 60,
      });
    if (path.endsWith('/definitions/building')) return reply(definition);
    if (path.endsWith('/validate'))
      return reply({ valid: true, definition: route.request().postDataJSON() });
    if (path.endsWith('/health')) return reply({ temporal: true, database: true });
    if (path.endsWith('/catalog'))
      return catalogFails
        ? reply({})
        : reply({
            integrations: [
              {
                id: 'slack-send',
                provider: 'Slack',
                name: 'Send message',
                description: 'Send text',
                mutates: true,
                documentation: 'https://docs.slack.dev/reference/methods/chat.postMessage/',
                parameters: [
                  { name: 'channel', label: 'Channel', type: 'string', required: true },
                  { name: 'text', label: 'Message', type: 'string', required: true },
                ],
              },
            ],
          });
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
  await page.getByRole('button', { name: 'Details for Building nodes', exact: true }).click();

  const select = (name) =>
    page.getByRole('button', { name: `Edit ${name}`, exact: true }).dispatchEvent('click');
  const panel = page.getByRole('dialog', { name: 'Node configuration' });

  const save = async () => {
    await panel.getByRole('button', { name: 'Save', exact: true }).click();
    await panel.waitFor({ state: 'detached' });
  };
  await exerciseCodeEditor(page, select, () => definition);
  await select('Map fields');
  assert(await page.getByLabel('Mapping name 1', { exact: true }).isEnabled());
  await page.getByLabel('Mapping name 1', { exact: true }).fill('customer');
  await page.getByRole('button', { name: 'Add field', exact: true }).click();
  await page.getByLabel('Mapping name 2', { exact: true }).waitFor();
  assert.equal(await page.getByLabel('Mapping name 2', { exact: true }).count(), 1);
  await save();
  await select('Each item');
  await panel.getByText(/"status":"completed","output":42/).waitFor();
  await page.getByLabel('For Each concurrency').fill('3');
  await page.getByRole('button', { name: 'Add node to loop body' }).click();
  assert((await page.getByText('Transform', { exact: true }).count()) > 0);
  await page.getByRole('button', { name: 'Close node library' }).click();
  if (await panel.isVisible()) await save();
  await select('AI task');
  await page.getByLabel('LLM task', { exact: true }).selectOption('classify');
  await page.getByLabel('Classification labels').fill('normal\nurgent');
  await save();
  await select('Send message');
  await page.getByText('Could not load integrations.', { exact: false }).waitFor();
  catalogFails = false;
  await page.locator('runloom-integration-editor').getByRole('button', { name: 'Retry' }).click();
  await page.getByLabel('Integration operation').selectOption('slack-send');
  await page.getByLabel('Slack connection').selectOption('team-slack');
  await page.getByLabel('Channel', { exact: true }).fill('C123');
  await page.getByLabel('Message', { exact: true }).fill('${input.message}');
  await page.getByText('This operation changes an external system', { exact: false }).waitFor();
  for (const theme of ['light', 'dark']) {
    await page.evaluate(
      (theme) => document.documentElement.setAttribute('data-theme', theme),
      theme,
    );
    if (process.env.RUNLOOM_SCREENSHOT_DIR)
      await page.screenshot({
        path: `${process.env.RUNLOOM_SCREENSHOT_DIR}/building-${theme}.png`,
      });
  }
  const draft = await page.evaluate(
    () => window.ng.getComponent(document.querySelector('runloom-studio')).definition,
  );
  assert.equal(draft.steps[0].data.fields[0].name, 'customer');
  assert.equal(draft.steps[1].foreach.concurrency, 3);
  assert.deepEqual(draft.steps[2].llm_task.labels, ['normal', 'urgent']);
  assert.equal(draft.steps[3].integration.connection_id, 'team-slack');
  assert.equal(draft.steps[3].integration.secret, undefined);
  assert.equal(draft.steps[3].integration.parameters.text, '${input.message}');
  await save();
  await select('Retry request');
  await panel.getByText('${input.retry_limit}', { exact: true }).waitFor();
  assert.match(await panel.innerText(), /0–86,400/);
  await save();
  await select('Check routes');
  assert.match(await panel.innerText(), /"status":"failed","steps":\[\]/);
  await save();

  await select('Fetch invoices');
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
  const disclosure = panel.getByText('Run expressions', { exact: true });
  await disclosure.press('Enter');
  for (const expression of ['${run.workflow_id}', '${run.root_workflow_id}', '${run.run_id}']) {
    await panel.getByRole('button', { name: 'Copy ' + expression, exact: true }).press('Enter');
    await panel.getByText('Copied ' + expression, { exact: true }).waitFor();
    assert.equal(await page.evaluate(() => navigator.clipboard.readText()), expression);
  }

  const capture = async (locator, name) => {
    if (process.env.RUNLOOM_SCREENSHOT_DIR) {
      await locator.screenshot({ path: process.env.RUNLOOM_SCREENSHOT_DIR + '/' + name + '.png' });
    }
  };
  await disclosure.evaluate((node) => node.closest('dialog').focus());
  await capture(panel.locator('runloom-run-expressions details'), 'run-expressions');
  await disclosure.press('Enter');

  const field = (name) => panel.getByLabel(name, { exact: true });
  const json = field('API request configuration');
  const secret = field('Allowed secrets for Authorization 1');
  const header = field('Response headers 1');
  const visible = field('Visible response keys 1');
  const options = panel.locator('runloom-http-options');
  await field('API secret name').fill('${input.api_secret}');
  await options.getByText(/Choose at least one/).waitFor();
  await options.locator('option[value="billing-api"]').waitFor({ state: 'attached' });
  assert.equal(secretRequests, 1);
  await secret.fill('billing-api');
  await header.pressSequentially('X-Message-Id');
  await panel.getByText('${steps.call.output.headers.x-message-id}', { exact: true }).waitFor();
  await visible.fill('access_token');
  await options.getByText(/must stay masked/).waitFor();
  await visible.fill('page_tokens');
  await field('Response headers 2').fill('x-message-id');
  await options.getByText(/duplicate/).waitFor();
  await panel.getByRole('button', { name: 'Remove Response headers 2' }).press('Enter');
  await options.getByRole('alert').waitFor({ state: 'detached' });
  const expected = {
    ...request,
    secret_headers: {
      Authorization: {
        secret: '${input.api_secret}',
        prefix: 'Bearer ',
        allowed_secrets: ['billing-api'],
      },
    },
    response_headers: ['X-Message-Id'],
    unredacted_keys: ['page_tokens'],
  };
  assert.deepEqual(JSON.parse(await json.inputValue()), expected);
  await options.scrollIntoViewIfNeeded();
  await json.focus();
  await capture(options, 'api-options');
  await page.setViewportSize({ width: 390, height: 844 });
  assert(await options.evaluate((node) => node.scrollWidth <= node.clientWidth));
  await page.setViewportSize({ width: 1600, height: 1100 });
  await json.fill('{"method":');
  assert(
    (await secret.isDisabled()) && (await header.isDisabled()) && (await visible.isDisabled()),
  );
  assert.equal(await json.inputValue(), '{"method":');
  await json.fill(
    JSON.stringify({
      ...expected,
      response_headers: Array.from({ length: 17 }, (_, i) => 'X-' + i),
    }),
  );
  await options.getByText(/limit is 16/).waitFor();
  await json.fill(JSON.stringify({ ...expected, response_headers: ['Link'] }));
  assert.equal(await header.inputValue(), 'Link');
  await save();
  await select('Fetch invoices');
  assert.deepEqual(JSON.parse(await json.inputValue()), {
    ...expected,
    response_headers: ['Link'],
  });
  await save();

  await page.getByRole('button', { name: 'Test workflow', exact: true }).click();
  await page.getByRole('button', { name: 'Start new test' }).click();
  const ids = page.locator('.run-ids');
  await page.getByRole('button', { name: /Open child: invoices/ }).waitFor();
  assert.deepEqual(await ids.locator('dt, dd').allTextContents(), [
    'Workflow ID',
    'parent',
    'Temporal Run ID',
    'parent-execution',
  ]);
  await page.getByRole('button', { name: /Open child: invoices/ }).click();
  await ids.getByText('child-execution').waitFor();
  await capture(ids, 'child-run');
  assert.deepEqual(await ids.locator('dd').allTextContents(), ['child', 'child-execution']);
  await page.getByRole('button', { name: /Open parent run/ }).click();
  await ids.getByText('parent-execution').waitFor();
  await page.getByRole('button', { name: /Open child: legacy/ }).click();
  await page.getByRole('button', { name: /Open parent run/ }).waitFor();
  assert.deepEqual(await ids.locator('dt, dd').allTextContents(), ['Workflow ID', 'legacy']);
  await page.getByRole('button', { name: 'Close test panel' }).click();
  const before = secretRequests;
  await page.evaluate(() => {
    const studio = window.ng.getComponent(document.querySelector('runloom-studio'));
    studio.edit.editLost = true;
    window.ng.applyChanges(studio);
  });
  await select('Fetch invoices');
  await options.waitFor();
  assert(
    (await header.isDisabled()) && (await secret.isDisabled()) && (await visible.isDisabled()),
  );
  assert.equal(secretRequests, before);
  await disclosure.press('Enter');
  assert(await panel.getByRole('button', { name: 'Copy ${run.run_id}' }).isEnabled());
  await panel.getByRole('button', { name: 'Close node settings' }).click();
  await select('Route invoice');
  await page.getByText('Expand editor', { exact: false }).first().click();
  const reader = page.locator('.code-workspace');
  await reader.getByText('Read-only', { exact: true }).waitFor();
  assert.equal(
    await reader.getByLabel('JavaScript source', { exact: true }).getAttribute('contenteditable'),
    'false',
  );
  for (const name of ['Test code', 'Save', 'Load output', 'Beautify code', 'Lumi']) {
    assert(await reader.getByRole('button', { name }).isDisabled());
  }
  await reader.getByRole('button', { name: 'Close editor' }).click();
  await reader.waitFor({ state: 'detached' });
  assert.deepEqual(errors, []);
  console.log(
    'PASS building controls: Custom Code editing, save recovery, read-only access, edit on open, mapping, loop body, typed LLM, catalog retry, integration configuration, run identities and HTTP settings. APIs mocked.',
  );
} finally {
  await browser.close();
}
