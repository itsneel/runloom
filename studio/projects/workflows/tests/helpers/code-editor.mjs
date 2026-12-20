import assert from 'node:assert/strict';

export async function exerciseCodeEditor(page, select, getDefinition) {
  const run = { workflow_id: 'example', definition_id: 'building', created_at: '2026-12-20' };
  let tested, prompt;
  await page.route('**/api/v1/studio/assistant/**', (route) => {
    const url = new URL(route.request().url());
    if (url.pathname.endsWith('/config')) return route.fulfill({ json: { configured: true } });
    if (url.pathname.endsWith('/conversations')) return route.fulfill({ json: {} });
    const body = route.request().postDataJSON();
    prompt = { body, team: url.searchParams.get('team_id') };
    return route.fulfill({
      json: {
        jobs: [{ request_id: body.request_id, id: 'answer', status: 'completed' }],
        messages: [
          {
            job_id: 'answer',
            role: 'assistant',
            content: '```javascript\nreturn { accepted: true };\n```',
          },
        ],
      },
    });
  });
  await page.route('**/api/v1/studio/code/test', (route) => {
    tested = route.request().postDataJSON();
    return route.fulfill({
      json: {
        output: { invoice: tested.input.invoice, amount: tested.input.amount, route: 'manual' },
      },
    });
  });
  await page.route('**/api/v1/studio/runs?**', (route) => route.fulfill({ json: [run] }));
  await page.route('**/api/v1/studio/runs/example/history', (route) =>
    route.fulfill({
      json: {
        run,
        trace: {
          nodes: [
            {
              step_id: 'prior',
              status: 'completed',
              output: { invoice: 'INV-2048', amount: 12500, currency: 'USD' },
            },
          ],
        },
      },
    }),
  );
  await select('Route invoice');

  const button = (name) => page.getByRole('button', { name, exact: true });
  const quick = page.getByLabel('JavaScript code', { exact: true });
  const original = await quick.inputValue();
  await button('Beautify code').click();
  await button('Undo format').click();
  await button('Undo format').waitFor({ state: 'detached' });
  assert.equal(await quick.inputValue(), original);
  await page.getByText('Expand editor', { exact: false }).first().click();
  const dialog = page.locator('.code-workspace');
  await dialog.waitFor();
  const source = dialog.getByLabel('JavaScript source', { exact: true });
  await source.waitFor();
  await button('Maximize').click();
  await button('Restore').click();
  await dialog.getByText('Beautify code').click();
  await page.waitForFunction(() =>
    document.querySelector('.source .cm-content')?.innerText.includes('const limit = 10000;'),
  );
  await button('Load output').click();
  await page.getByRole('combobox', { name: 'Run', exact: true }).selectOption('example');
  await button('Replace sample').click();
  await source.press('ControlOrMeta+Enter');
  await dialog.getByText(/Passed ·/).waitFor();
  assert.equal(tested.input.amount, 12500);
  assert.match(tested.code.source, /const amount = Number\(input.amount\)/);
  await dialog
    .getByText(/manual/)
    .last()
    .waitFor();
  if (process.env.RUNLOOM_SCREENSHOT_DIR) {
    await page.screenshot({ path: process.env.RUNLOOM_SCREENSHOT_DIR + '/custom-code-editor.png' });
  }
  const size = page.viewportSize();
  await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'dark'));
  assert.equal(await dialog.evaluate((el) => getComputedStyle(el).colorScheme), 'dark');
  await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'light'));
  await page.setViewportSize({ width: 390, height: 780 });
  assert(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth));
  await page.setViewportSize(size);

  const text = () => source.innerText();
  const previous = await text();
  await dialog.getByText('✦ Lumi').click();
  await page.getByRole('combobox', { name: 'Action' }).selectOption('Fix');
  await button('Ask Lumi').click();
  await button('Apply suggestion').waitFor();
  assert.equal(await text(), previous);
  assert.equal(prompt.team, 'team');
  assert.equal(prompt.body.workflow_id, undefined);
  assert.equal(prompt.body.save_draft, false);
  assert.ok(!prompt.body.content.includes('12500'));
  await button('Apply suggestion').click();
  assert.match(await text(), /accepted/);
  await dialog.getByText(/Passed ·/).waitFor({ state: 'detached' });
  await source.press('ControlOrMeta+z');
  assert.equal(await text(), previous);
  await button('Find and replace').click();
  await dialog.locator('.cm-search').waitFor();
  await page.keyboard.press('Escape');
  await dialog.locator('.cm-search').waitFor({ state: 'detached' });
  assert.ok(await dialog.isVisible());
  const sample = dialog.getByLabel('Sample input JSON', { exact: true });
  await sample.press('ControlOrMeta+a');
  await page.keyboard.insertText('[]');
  await sample.press('ControlOrMeta+Enter');
  await dialog.getByText(/Sample input must be a JSON object/).waitFor();
  await source.press('Escape');
  await button('Keep editing').click();
  await button('Close editor').click();
  await button('Discard').click();
  assert.equal(await quick.inputValue(), original);
  await page.getByText('Expand editor', { exact: false }).first().click();
  await source.waitFor();
  await source.press('ControlOrMeta+a');
  await page.keyboard.insertText('return input.');
  await source.press('Control+Space');
  await dialog.locator('.cm-tooltip-autocomplete').getByText('amount', { exact: true }).waitFor();
  await source.press('Escape');
  await dialog.locator('.cm-tooltip-autocomplete').waitFor({ state: 'detached' });
  assert.ok(await dialog.isVisible());
  await source.press('ControlOrMeta+a');
  await page.keyboard.insertText('return {approved:true};');
  await page.route(
    '**/api/v1/studio/definitions',
    (route) => route.fulfill({ status: 503, json: { detail: 'Draft unavailable' } }),
    { times: 1 },
  );
  await source.press('ControlOrMeta+s');
  await dialog.getByText(/Draft unavailable|Could not save/).waitFor();
  assert.match(await text(), /approved/);
  assert.equal(
    getDefinition().steps.find((step) => step.id === 'route-invoice').code.source,
    original,
  );
  await source.press('ControlOrMeta+s');
  await page.locator('dialog.node-settings-panel').waitFor({ state: 'detached' });
  assert.equal(
    getDefinition().steps.find((step) => step.id === 'route-invoice').code.source,
    'return {approved:true};',
  );
}
