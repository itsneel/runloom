// Real federated UI; synthetic workflow APIs. No persisted workflows or runs.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
const base = process.env.RUNLOOM_UI_URL || 'http://localhost:4200';
assert(
  ['localhost', '127.0.0.1'].includes(new URL(base).hostname),
  'Local browser verification only',
);
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
page.setDefaultTimeout(15000);
const errors = [];
page.on('pageerror', (error) => errors.push(error.message));
let historyReads = 0,
  failHistory = false,
  locked = false;
let detailReads = 0,
  lockReads = 0,
  releases = 0,
  failList = false,
  failDetails = false;
const summaries = [
  {
    id: 'billing',
    name: 'Billing approval',
    project_id: 'default',
    latest_version: 3,
    published_kind: 'main',
    has_draft: true,
  },
  {
    id: 'onboarding',
    name: 'Customer onboarding',
    project_id: 'default',
    latest_version: 0,
    has_draft: true,
  },
  {
    id: 'child',
    name: 'Send confirmation',
    project_id: 'second',
    latest_version: 1,
    published_kind: 'child',
    has_draft: false,
  },
];
const definitions = Object.fromEntries(
  summaries.map((item) => [
    item.id,
    {
      schema_version: '1.0',
      id: item.id,
      name: item.name,
      kind: item.published_kind || 'main',
      version: 0,
      description: '',
      trigger: { type: 'manual' },
      input_schema: { type: 'object' },
      steps: [],
      output: null,
    },
  ]),
);
try {
  if (process.env.RUNLOOM_DASHBOARD_LIVE_LOGIN === '1') {
    await page.goto(base);
    await page.locator('#username').fill('admin@runloom.test');
    await page.locator('#password').fill('RunloomLocal!123');
    await page.locator('#kc-login').click();
    await page.getByRole('heading', { name: 'Workflows', exact: true }).waitFor();
    assert.equal(
      await page.locator('runloom-workflow-graph').count(),
      0,
      'Real login must land on the dashboard',
    );
  }
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname,
      method = route.request().method();

    const reply = (json) => route.fulfill({ json });
    if (path === '/api/v1/auth/config' && process.env.RUNLOOM_DASHBOARD_LIVE_LOGIN !== '1')
      return route.fulfill({ status: 503, json: {} });
    if (path === '/api/v1/studio/projects')
      return reply([
        { id: 'default', name: 'General' },
        { id: 'second', name: 'Messaging' },
        { id: 'empty', name: 'Empty project' },
      ]);
    if (path === '/api/v1/studio/definitions')
      return failList
        ? route.fulfill({ status: 503, json: { error: 'Unavailable' } })
        : reply(summaries);
    if (path.endsWith('/history')) {
      historyReads++;
      if (failHistory) return route.fulfill({ status: 503, json: {} });
      const id = path.split('/').at(-2);
      const publishes =
        id === 'billing'
          ? [
              {
                published_version: 1,
                message: 'Publish the initial billing review',
                actor: 'Alex Morgan',
                commit_id: 'e2c7d10',
                created_at: '2026-12-01T09:10:00Z',
              },
              {
                published_version: 2,
                message: 'Send a reminder after 24 hours',
                actor: 'Sam Rivera',
                commit_id: '720abf4',
                created_at: '2026-12-03T11:00:00Z',
              },
              {
                published_version: 3,
                message: 'Route high-value invoices to finance review',
                actor: 'Alex Morgan',
                commit_id: 'f836a05',
                created_at: '2026-12-07T08:45:00Z',
              },
            ].map((commit) => ({ ...commit, kind: 'publish' }))
          : [];
      return reply({
        definition_id: id,
        retired: !!summaries.find((item) => item.id === id)?.retired,
        latest_version: publishes.length,
        published_versions: publishes.map((c) => c.published_version),
        commits: [],
        publishes,
      });
    }
    if (path.endsWith('/edit-lock')) {
      lockReads++;
      if (locked && method === 'GET')
        return reply({ locked: true, owner_name: 'Alex Morgan', ttl_seconds: 60 });
      if (method === 'DELETE') releases++;
      return reply({
        locked: method === 'POST',
        owner: 'tester',
        owner_name: 'Tester',
        ttl_seconds: 60,
        writing: false,
      });
    }
    if (path.endsWith('/validate')) return reply({ valid: true, definition: definitions.billing });
    const match = path.match(/^\/api\/v1\/studio\/definitions\/([^/]+)$/);
    if (match) {
      detailReads++;
      return failDetails
        ? route.fulfill({ status: 503, json: { error: 'Unavailable' } })
        : reply(definitions[match[1]]);
    }
    if (path.endsWith('/health')) return reply({ temporal: true, database: true });
    return process.env.RUNLOOM_DASHBOARD_LIVE_LOGIN === '1' ? route.continue() : reply([]);
  });

  async function enter() {
    await page.goto(base + '/workflows');
    if (process.env.RUNLOOM_DASHBOARD_LIVE_LOGIN !== '1') {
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
              name: 'Test org',
              role: 'owner',
              teams: [{ id: 'team', name: 'Test team', role: 'admin' }],
            },
          ],
        });
        auth.organizationId.set('org');
        auth.teamId.set('team');
        auth.signedIn.set(true);
      });
    }
    await page.getByRole('button', { name: 'Details for Billing approval', exact: true }).waitFor();
  }
  const dashboard = page.locator('runloom-workflow-dashboard');

  const details = (name) => page.getByRole('button', { name: `Details for ${name}`, exact: true });
  await enter();
  assert.equal(detailReads, 0, 'Landing must not fetch a definition');
  assert.equal(lockReads, 0, 'Landing must not request edit locks');
  assert.equal(await page.locator('runloom-workflow-graph').count(), 0);
  assert.equal(await dashboard.locator('tbody tr').count(), 2);
  const publishedRow = dashboard.locator('tbody tr').filter({ hasText: 'Billing approval' });
  const draftRow = dashboard.locator('tbody tr').filter({ hasText: 'Customer onboarding' });
  assert.equal((await publishedRow.locator('.badge').innerText()).trim(), 'latest → v3');
  assert.equal((await publishedRow.locator('.draft-label').innerText()).trim(), 'Draft available');
  assert.equal((await draftRow.locator('.badge').innerText()).trim(), 'Not published');
  assert.equal(historyReads, 0, 'History is fetched on demand');
  const historyButton = dashboard.getByRole('button', {
    name: 'Publish history for Billing approval',
  });
  const historyDialog = page.getByRole('dialog', { name: 'Publish history' });
  await historyButton.hover();
  await historyButton
    .getByRole('tooltip', { name: 'Publish history for Billing approval' })
    .waitFor();
  if (process.env.RUNLOOM_SCREENSHOT_DIR)
    await dashboard
      .locator('.library')
      .screenshot({ path: `${process.env.RUNLOOM_SCREENSHOT_DIR}/workflow-row-actions.png` });
  await page.mouse.move(0, 0);
  await historyButton.focus();
  await historyButton.getByRole('tooltip').waitFor();
  await page.keyboard.press('Escape');
  await historyButton.getByRole('tooltip').waitFor({ state: 'hidden' });
  await page.keyboard.press('Enter');
  await historyDialog.getByText('Route high-value invoices to finance review').waitFor();
  assert.deepEqual(await historyDialog.locator('li strong').allTextContents(), [
    'Version 3',
    'Version 2',
    'Version 1',
  ]);
  const latest = historyDialog.locator('li').first();
  assert.match(await latest.innerText(), /Latest/);
  assert.match(await latest.innerText(), /Alex Morgan/);
  assert.equal(await latest.locator('time').getAttribute('datetime'), '2026-12-07T08:45:00Z');
  assert.equal(await latest.locator('code').innerText(), 'f836a05');
  if (process.env.RUNLOOM_SCREENSHOT_DIR)
    await historyDialog.screenshot({
      path: `${process.env.RUNLOOM_SCREENSHOT_DIR}/workflow-publish-history.png`,
    });
  await page.keyboard.press('Escape');
  await historyDialog.waitFor({ state: 'hidden' });
  assert(
    await historyButton.evaluate((el) => el === document.activeElement),
    'Escape restores focus to the row action',
  );
  failHistory = true;
  await dashboard.getByRole('button', { name: 'Publish history for Customer onboarding' }).click();
  await historyDialog.getByRole('alert').waitFor();
  failHistory = false;
  await historyDialog.getByRole('button', { name: 'Try again' }).click();
  await historyDialog.getByText('No versions published yet.').waitFor();
  await historyDialog.getByRole('button', { name: 'Close publish history' }).click();
  assert.equal(lockReads, 0, 'Inspecting publish history must not take an edit lock');
  await dashboard.getByText('Billing approval', { exact: true }).click();
  assert.equal(detailReads, 0, 'Only Details opens an existing workflow');
  await page.getByLabel('Search workflows', { exact: true }).fill('onboard');
  await details('Billing approval').waitFor({ state: 'detached' });
  assert.equal(await dashboard.locator('tbody tr').count(), 1);
  await page.getByLabel('Filter workflows by status').selectOption('published');
  await page.getByRole('heading', { name: 'No matching workflows' }).waitFor();
  await page.getByRole('button', { name: 'Clear filters' }).click();
  await page.getByLabel('Browse project', { exact: true }).selectOption('second');
  await details('Send confirmation').waitFor();
  assert.equal(detailReads, 0, 'Project changes must not open a workflow');
  await page.getByLabel('Browse project', { exact: true }).selectOption('empty');
  await page.getByRole('heading', { name: 'Your project starts here' }).waitFor();
  await page.getByLabel('Browse project', { exact: true }).selectOption('default');
  await details('Billing approval').waitFor();
  failDetails = true;
  await details('Billing approval').click();
  await page.getByRole('heading', { name: 'Unable to open this page' }).waitFor();
  assert.equal(
    await page.locator('runloom-workflow-graph').count(),
    0,
    'A failed request must not open the workflow graph',
  );
  failDetails = false;
  await page.goBack();
  await details('Billing approval').click();
  await page.getByLabel('Workflow name', { exact: true }).waitFor();
  assert.equal(
    await page.getByLabel('Workflow name', { exact: true }).inputValue(),
    'Billing approval',
  );
  assert.equal(await page.getByLabel('Workflow name', { exact: true }).isDisabled(), true);
  const toolbar = page.locator('.editor-header');
  const switcher = toolbar.getByRole('button', { name: 'Switch workflow' });
  const search = page.getByRole('combobox', { name: 'Search workflows' });

  const captureHeader = async (name) => {
    if (process.env.RUNLOOM_SCREENSHOT_DIR)
      await page.screenshot({
        path: `${process.env.RUNLOOM_SCREENSHOT_DIR}/editor-${name}.png`,
        animations: 'disabled',
        clip:
          page.viewportSize().width > 640
            ? { x: 0, y: 0, width: page.viewportSize().width, height: 396 }
            : undefined,
      });
  };
  const retire = toolbar.getByRole('button', { name: 'Retire workflow' });
  assert.equal(
    await toolbar.getByRole('button', { name: /^(Undo|Redo|Save|Publish)$/ }).count(),
    0,
  );
  assert.equal(await page.locator('.edit-lock-banner').count(), 0);
  await captureHeader('preview');
  await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'dark'));
  await captureHeader('preview-dark');
  locked = true;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await toolbar.getByText('Alex Morgan is editing').waitFor();
  assert.equal(await toolbar.getByRole('button', { name: 'Edit workflow' }).count(), 0);
  await captureHeader('locked');
  await toolbar.getByRole('button', { name: 'Keyboard shortcuts' }).click();
  await page.getByRole('dialog', { name: 'Keyboard shortcuts' }).waitFor();
  await page.keyboard.press('Escape');
  locked = false;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await toolbar.getByRole('button', { name: 'Edit workflow' }).waitFor();
  assert(await retire.isDisabled());
  const settings = page.getByRole('button', { name: 'Settings', exact: true });
  assert(
    await settings.evaluate((el) => {
      const divider = el.previousElementSibling;
      return (
        divider?.classList.contains('tool-divider') &&
        divider.previousElementSibling?.getAttribute('aria-label') === 'On Signal (0)'
      );
    }),
  );
  const signals = page.getByRole('dialog', { name: 'On Signal' });
  await page.getByRole('button', { name: 'On Signal (0)' }).click();
  await signals.getByText('No signal handlers configured.').waitFor();
  assert.equal(await signals.getByRole('textbox').count(), 0);
  await page.keyboard.press('Escape');
  await signals.waitFor({ state: 'hidden' });
  assert(await page.getByLabel('Workflow name', { exact: true }).isDisabled());
  await page.getByRole('button', { name: 'On Signal (0)' }).click();
  await signals.getByRole('button', { name: 'Edit workflow' }).click();
  await signals.getByLabel('New signal handler event').waitFor();
  await signals.getByRole('button', { name: 'Close' }).click();
  await toolbar.getByRole('button', { name: 'Publish' }).waitFor();
  assert(await retire.isEnabled());
  const modifier = await page.evaluate(() =>
    /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘' : 'Ctrl',
  );
  const tips = {
    'Back to workflows': 'Back (B)',
    'Switch workflow': 'Switch workflow (W)',
    'Draft · History': 'Version history (H)',
    Undo: 'Undo (' + modifier + '+Z)',
    Redo: 'Redo (' + modifier + '+Shift+Z)',
    'Keyboard shortcuts': 'Keyboard shortcuts (?)',
    'Retire workflow': 'Retire workflow',
    JSON: 'Workflow JSON (J)',
    Save: 'Save draft (' + modifier + '+S)',
    Publish: 'Publish (Shift+P)',
    'Test workflow': 'Test workflow (T)',
  };
  for (const [name, tip] of Object.entries(tips)) {
    const button = toolbar.getByRole('button', { name, exact: true });
    await button.hover();
    assert.equal(
      await button.evaluate((el) => getComputedStyle(el, '::after').content),
      JSON.stringify(tip),
    );
    if (name === 'Save') await captureHeader('tooltip');
  }
  await page.keyboard.press('j');
  await page.getByRole('button', { name: 'Close JSON editor' }).click();
  await page.mouse.move(0, 0);
  await captureHeader('desktop');
  await page.keyboard.press('w');
  await search.waitFor();
  await captureHeader('switcher');
  await switcher.click();
  await search.waitFor({ state: 'hidden' });
  await switcher.click();
  await search.waitFor();
  assert(await search.evaluate((el) => el === document.activeElement));
  await search.press('ArrowDown');
  await page.waitForFunction(() => {
    const focused = document
      .querySelector('[aria-label="Search workflows"]')
      ?.getAttribute('aria-activedescendant');
    return focused && document.getElementById(focused)?.innerText.includes('Send confirmation');
  });
  await search.fill('no such project');
  await page.getByText('No matching workflows').waitFor();
  await page.keyboard.press('Escape');
  await search.waitFor({ state: 'hidden' });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole('button', { name: 'Toggle workspace sidebar', exact: true }).waitFor();
  assert(await page.locator('#workspace-sidebar').isHidden());
  assert((await page.locator('runloom-workflow-graph').boundingBox()).height > 300);
  await page.mouse.move(0, 0);
  const signalsButton = page.getByRole('button', { name: 'On Signal (0)' });
  assert.equal((await signalsButton.boundingBox()).y, (await settings.boundingBox()).y);
  await captureHeader('mobile-edit');
  await switcher.click();
  await search.waitFor();
  const popup = await page.getByRole('dialog', { name: 'Switch workflow' }).boundingBox();
  assert(popup.x >= 0 && popup.x + popup.width <= 390);
  await captureHeader('mobile');
  await page.keyboard.press('Escape');
  await search.waitFor({ state: 'hidden' });
  assert(await switcher.evaluate((el) => el === document.activeElement));
  if (process.env.RUNLOOM_SCREENSHOT_DIR)
    await toolbar.screenshot({
      path: process.env.RUNLOOM_SCREENSHOT_DIR + '/editor-compact.png',
      animations: 'disabled',
    });
  assert(await toolbar.evaluate((el) => el.scrollWidth <= el.clientWidth));
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.getByLabel('Workflow name', { exact: true }).fill('Unsaved edit');
  await switcher.click();
  await search.fill('Messaging');
  await search.press('Enter');
  await page.getByRole('button', { name: 'Keep editing', exact: true }).click();
  assert.equal(
    await page.getByLabel('Workflow name', { exact: true }).inputValue(),
    'Unsaved edit',
  );
  const beforeSwitch = releases;
  await switcher.click();
  await page.getByRole('option', { name: /Send confirmation/ }).click();
  await page.getByRole('button', { name: 'Discard changes', exact: true }).click();
  await page.waitForURL('**/workflows/definitions/child');
  await page.waitForFunction(
    () =>
      document.querySelector('input[aria-label="Workflow name"]')?.value === 'Send confirmation',
  );
  assert(releases > beforeSwitch, 'Switching releases the previous edit lock');
  assert(await page.getByLabel('Workflow name', { exact: true }).isDisabled());
  await switcher.click();
  await search.fill('billing');
  await search.press('Enter');
  await page.waitForURL('**/workflows/definitions/billing');
  await page.getByRole('button', { name: 'Edit workflow', exact: true }).click();
  await page.getByLabel('Workflow name', { exact: true }).fill('Unsaved edit');
  await page.getByLabel('Workflow name', { exact: true }).blur();
  await page.keyboard.press('b');
  await page.getByRole('dialog').getByRole('button', { name: 'Keep editing', exact: true }).click();
  assert.equal(
    await page.getByLabel('Workflow name', { exact: true }).inputValue(),
    'Unsaved edit',
  );
  await page.getByRole('button', { name: 'Back to workflows', exact: true }).click();
  await page
    .getByRole('dialog')
    .getByRole('button', { name: 'Discard changes', exact: true })
    .click();
  await details('Billing approval').waitFor();
  assert(releases > 0, 'Returning to dashboard must release editing');
  failList = true;
  await page.getByRole('button', { name: 'Refresh', exact: true }).click();
  await page.getByRole('heading', { name: 'Could not load workflows' }).waitFor();
  failList = false;
  await page.getByRole('button', { name: 'Try again', exact: true }).click();
  await details('Billing approval').waitFor();
  await page.getByRole('button', { name: 'New workflow', exact: true }).click();
  await page.getByLabel('Workflow name', { exact: true }).waitFor();
  assert.equal(await page.getByLabel('Workflow name', { exact: true }).isEnabled(), true);
  await page.getByRole('button', { name: 'Back to workflows', exact: true }).click();
  const readsBeforeRefresh = detailReads;
  await enter();
  assert.equal(
    detailReads,
    readsBeforeRefresh,
    'Refreshing returns to dashboard without loading a definition',
  );
  for (const theme of ['light', 'dark']) {
    await page.evaluate(
      (theme) => document.documentElement.setAttribute('data-theme', theme),
      theme,
    );
    if (process.env.RUNLOOM_SCREENSHOT_DIR)
      await page.screenshot({
        path: `${process.env.RUNLOOM_SCREENSHOT_DIR}/workflows-dashboard-${theme}.png`,
        animations: 'disabled',
      });
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole('button', { name: 'Toggle workspace sidebar', exact: true }).waitFor();
  if (process.env.RUNLOOM_SCREENSHOT_DIR)
    await page.screenshot({
      path: `${process.env.RUNLOOM_SCREENSHOT_DIR}/workflows-dashboard-mobile.png`,
      animations: 'disabled',
    });
  const mobileLayout = await dashboard.boundingBox();
  assert(
    mobileLayout.x >= 0 && mobileLayout.x + mobileLayout.width <= 390,
    'Dashboard must fit the mobile viewport',
  );
  assert(
    await details('Billing approval').evaluate(
      (el) => el.getBoundingClientRect().right <= innerWidth,
    ),
    'Details must remain visible on mobile',
  );
  await page.setViewportSize({ width: 1440, height: 1000 });
  await enter();
  const requests = [];
  await page.route('**/api/v1/studio/definitions/billing/retire', (route) => {
    requests.push(route.request().postDataJSON());
    if (requests.length === 1)
      return route.fulfill({
        status: 409,
        json: {
          parents: [
            { id: 'invoices', name: 'Invoices', version: 1 },
            { id: 'reconcile', name: 'Reconcile', version: 0 },
          ],
        },
      });
    summaries[0].retired = true;
    return route.fulfill({ status: 204 });
  });
  await details('Billing approval').click();
  await toolbar.getByRole('button', { name: 'Edit workflow' }).click();
  await retire.click();
  const dialog = page.getByRole('dialog', { name: 'Permanently retire this workflow?' });
  const submit = dialog.getByRole('button', { name: 'Retire permanently' });
  const consent = {
    confirmation: 'retire/Billing approval',
    reason: 'Replaced by invoice review',
    through_version: 3,
  };
  await dialog.locator('#retire-confirm').fill(consent.confirmation);
  assert(await submit.isDisabled());
  await dialog.locator('#retire-reason').fill(consent.reason);
  await dialog.locator('#retire-confirm').fill(consent.confirmation.toLowerCase());
  await dialog.getByRole('status').waitFor();
  assert(await submit.isDisabled());
  await page.keyboard.press('Escape');
  await dialog.waitFor({ state: 'hidden' });
  assert.equal(requests.length, 0);
  for (let attempt = 0; attempt < 2; attempt++) {
    await retire.click();
    await dialog.locator('#retire-reason').fill(consent.reason);
    await dialog.locator('#retire-confirm').fill(consent.confirmation);
    if (!attempt && process.env.RUNLOOM_SCREENSHOT_DIR)
      await dialog.screenshot({
        path: process.env.RUNLOOM_SCREENSHOT_DIR + '/permanent-retirement.png',
        animations: 'disabled',
      });
    await submit.click();
    if (!attempt) {
      const blocked = page.getByRole('dialog', { name: 'Cannot retire this workflow' });
      await blocked.getByText('Invoices', { exact: true }).waitFor();
      assert.match(await blocked.innerText(), /Published v1/);
      assert.match(await blocked.innerText(), /Reconcile.*Saved draft/);
      await blocked.getByRole('button', { name: 'Close' }).click();
    }
  }
  const banner = page.locator('.edit-lock-banner').getByText('Permanently retired · Read-only');
  await banner.waitFor();
  assert.deepEqual(requests, [consent, consent]);
  await page.getByRole('button', { name: 'Back to workflows', exact: true }).click();
  await details('Customer onboarding').waitFor();
  assert.equal(await details('Billing approval').count(), 0);
  await dashboard.getByRole('button', { name: /^Retired/ }).click();
  await details('Billing approval').waitFor();
  assert.equal(await details('Customer onboarding').count(), 0);
  await dashboard.getByText('Retired · v3').waitFor();
  await dashboard.getByRole('button', { name: /Duplicate to.*Billing approval/ }).waitFor();
  await dashboard.getByRole('button', { name: /Export release for Billing approval/ }).waitFor();
  assert.equal(await dashboard.getByRole('button', { name: /Delete/ }).count(), 0);
  if (process.env.RUNLOOM_SCREENSHOT_DIR)
    await dashboard.screenshot({
      path: process.env.RUNLOOM_SCREENSHOT_DIR + '/retired-workflows.png',
      animations: 'disabled',
    });
  await details('Billing approval').click();
  await banner.waitFor();
  assert.equal(
    await toolbar
      .getByRole('button', { name: /^(Edit workflow|Publish|Save|Retire workflow)$/ })
      .count(),
    0,
  );
  assert.deepEqual(errors, []);
  console.log(
    'PASS workflow dashboard: toolbar, switching, explicit Details, project/search/status filters, empty/error recovery, edit/discard guards, refresh, theme and mobile layout. Workflow APIs mocked; no persisted changes.',
  );
} finally {
  await browser.close();
}
