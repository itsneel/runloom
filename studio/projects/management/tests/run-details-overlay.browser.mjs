// Read-only browser test for a local Studio team with at least one stored run.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
const origin = process.env.RUNLOOM_UI_URL || 'http://localhost:4200';
try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 800 } });
  await page.goto(origin + '/management/runs');
  await page.locator('#username').fill(process.env.RUNLOOM_USERNAME);
  await page.locator('#password').fill(process.env.RUNLOOM_PASSWORD);
  await page.locator('#kc-login').click();
  if (process.env.RUNLOOM_ORG_ID) {
    await page.getByRole('button', { name: 'Switch organization or team' }).click();
    await page
      .getByRole('combobox', { name: 'Organization', exact: true })
      .selectOption(process.env.RUNLOOM_ORG_ID);
    const team = page.getByRole('combobox', { name: 'Team', exact: true });
    if (process.env.RUNLOOM_TEAM_ID && (await team.count()))
      await team.selectOption(process.env.RUNLOOM_TEAM_ID);
    await page.keyboard.press('Escape');
  }
  await page.goto(origin + '/management/runs');
  const layout = page.getByRole('group', { name: 'Run layout' });
  await layout.waitFor();
  assert.deepEqual(await layout.getByRole('button').allTextContents(), ['Tree', 'List']);
  assert.equal(
    await layout.getByRole('button', { name: 'Tree' }).getAttribute('aria-pressed'),
    'true',
  );
  await layout.getByRole('button', { name: 'List' }).click();
  await page.waitForURL((url) => url.searchParams.get('view') === 'list');
  await page.reload();
  const button = page
    .locator('runloom-run-history table')
    .getByRole('button', { name: /^Open run / })
    .first();
  const dialog = page.getByRole('dialog', { name: 'Run details' });
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 800 });
    await button.scrollIntoViewIfNeeded();
    await button.focus();
    const before = await button.boundingBox();
    // Hold the first response to verify the overlay also owns the loading state.
    let release;
    const gate = new Promise((resolve) => (release = resolve));
    await page.route(
      '**/history?trace=true',
      async (route) => {
        await gate;
        await route.continue();
      },
      { times: 1 },
    );
    try {
      await page.keyboard.press('Enter');
      await dialog.getByText('Loading run details…').waitFor();
      assert(await dialog.evaluate((el) => el.matches(':modal')));
    } finally {
      release();
    }
    await dialog.getByRole('heading', { name: 'Execution timeline' }).waitFor();
    const box = await dialog.boundingBox();
    assert(box.x >= 0 && box.y >= 0 && box.x + box.width <= width && box.y + box.height <= 801);
    const close = dialog.getByRole('button', { name: 'Close details' });
    const header = await close.boundingBox();
    await dialog.locator('.dialog-content').evaluate((el) => (el.scrollTop = el.scrollHeight));
    assert.equal((await close.boundingBox()).y, header.y);
    if (width === 390) await close.click();
    else await page.keyboard.press('Escape');
    await dialog.waitFor({ state: 'hidden' });
    assert(await button.evaluate((el) => el === document.activeElement));
    assert.deepEqual(await button.boundingBox(), before, 'Run list position must be preserved');
  }
  // A slow child must not collapse the dialog or discard the family's loaded rows.
  const family = ['parent', 'child', 'grandchild'].map((id, i, ids) => ({
    workflow_id: id,
    definition_id: id,
    temporal_run_id: 'execution-' + id,
    temporal_status: 'completed',
    created_at: '2026-12-18T00:00:00Z',
    metadata: { root_execution_id: ids[0] },
    state: {
      parent_workflow_id: ids[i - 1],
      child_workflows: ids[i + 1] ? { next: ids[i + 1] } : {},
    },
  }));
  let familyRequests = 0;
  await page.route('**/runs?*', (route) => {
    if (new URL(route.request().url()).searchParams.has('tag_key')) familyRequests++;
    return route.fulfill({ json: family });
  });
  const { promise, resolve } = Promise.withResolvers();
  await page.route('**/runs/*/history?trace=true', async (route) => {
    const id = new URL(route.request().url()).pathname.split('/').at(-2);
    if (id === 'child') await promise;
    await route.fulfill({ json: { run: family.find((r) => r.workflow_id === id), events: [] } });
  });
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'], { origin });
  await layout.getByRole('button', { name: 'Tree' }).click();
  await page.getByRole('button', { name: 'Open run parent' }).click();
  const related = dialog.getByRole('region', { name: 'Related runs' });

  const open = (id) => related.getByRole('button', { name: 'Open run ' + id, exact: true });
  await open('grandchild').waitFor();
  await related.getByRole('button', { name: 'Collapse child' }).click();
  const original = await related.elementHandle();
  const bounds = await dialog.boundingBox();
  try {
    await open('child').click();
    await dialog.getByText('Loading run details…').waitFor();
    assert(await original.evaluate((el) => el.closest('dialog')?.matches(':modal')));
    assert.deepEqual(await dialog.boundingBox(), bounds);
    assert(await dialog.getByRole('button', { name: 'Download all files' }).isDisabled());
  } finally {
    resolve();
  }
  await dialog.locator('.run-link').getByText('child', { exact: true }).waitFor();
  await related.getByRole('button', { name: 'Expand child' }).click();
  await open('grandchild').click();
  await dialog.locator('.run-link').getByText('grandchild', { exact: true }).waitFor();
  assert(await original.evaluate((el) => el.isConnected));
  assert.equal(familyRequests, 1);
  await dialog.getByRole('button', { name: 'Copy run link' }).click();
  await dialog.getByRole('button', { name: 'Copied' }).waitFor();
  const copied = new URL(await page.evaluate(() => navigator.clipboard.readText()));
  assert.equal(copied.pathname, '/management/runs/grandchild');
  assert.ok(copied.searchParams.get('history_team'));
  await open('parent').click();
  await dialog.locator('.run-link').getByText('parent', { exact: true }).waitFor();
  await dialog.getByRole('button', { name: 'Copy run link' }).waitFor();
  await page.keyboard.press('Escape');
  await dialog.waitFor({ state: 'hidden' });
  await page.goto(copied.href);
  await dialog.locator('.run-link').getByText('grandchild', { exact: true }).waitFor();
  await open('parent').waitFor();
  console.log(
    'PASS run details overlay, loading state, fixed close control, focus and scroll restoration on desktop and mobile',
  );
} finally {
  await browser.close();
}
