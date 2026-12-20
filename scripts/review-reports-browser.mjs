import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const url = new URL('/review/', process.env.RUNLOOM_REVIEW_URL || 'http://127.0.0.1:4205');
assert(['localhost', '127.0.0.1'].includes(url.hostname));
const browser = await chromium.launch({ executablePath: process.env.RUNLOOM_CHROME || undefined });
try {
  const page = await browser.newPage({
    viewport: { width: 1450, height: 1030 },
    reducedMotion: 'reduce',
  });
  page.setDefaultTimeout(5000);
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.route('**/api/v1/auth/config', (r) => r.fulfill({ status: 503, json: {} }));
  await page.goto(url.href);
  await page.getByRole('alert').waitFor();
  await page.evaluate(async () => {
    const desk = window.ng.getComponent(document.querySelector('rl-review'));
    const team = {
      id: 'finance',
      name: 'Finance',
      role: 'reviewer',
      group: 'Invoices',
      groups: ['Invoices', 'Returns'],
    };
    const end = Date.parse('2026-12-15T18:29:59.999Z');

    const at = (minutes) => new Date(end + minutes * 60_000).toISOString();

    const make = (i, age, outcome) => ({
      run: 'run-' + i,
      task: 'verify:' + i,
      definition: i % 3 ? 'invoice-review' : 'travel-expenses',
      workflow: 'order-' + i,
      group: 'Invoices',
      opened: at(-age - 20),
      first_claim: at(-age - 14),
      reviewer: 'You',
      due: at(-age + (i % 5 ? 20 : -3)),
      ended: outcome ? at(-age) : undefined,
      outcome,
      queue_ms: 360000,
      resolution_ms: outcome ? 1200000 : undefined,
      on_time: outcome ? !!(i % 5) : undefined,
      overdue: !outcome && i % 5 === 0,
    });
    const rows = [
      ...Array.from({ length: 18 }, (_, i) => make(i + 1, i * 458, i % 5 ? 'approve' : 'reject')),
      { ...make(20, 0), draft: true },
      make(21, 0),
      make(22, 0),
      { ...make(23, 0, 'confirm'), test: true },
    ];
    window.reportTeam = team;
    desk.session.signIn = async () => {};
    desk.session.call = async (path) => {
      if (path === 'me')
        return {
          subject: 'sam',
          teams: [{ ...team }],
          user: { name: 'Sam Rivera', email: 'sam@example.test' },
        };
      if (path.includes('/tasks?')) return { tasks: [], next: '' };
      if (path.includes('/runs?offset=')) return { runs: [], next: 0 };
      const run = rows.find((r) => path.endsWith('/runs/' + r.workflow + '?run=' + r.run));
      if (run)
        return {
          summary: { ...run, version: 1, status: 'completed', started_at: run.opened },
          tasks: [],
          nodes: [],
          decisions: [],
        };
      if (path.includes('/reports?')) {
        if (window.deny) throw new Error('Access denied');
        const data = path.includes('scope=team')
          ? rows.map((r, i) => ({
              ...r,
              group: i % 3 ? 'Invoices' : 'Returns',
              draft: i !== 18 && r.draft,
              reviewer:
                i === 18
                  ? ''
                  : ['sam@example.test', 'alex@example.test', 'lee@example.test'][i % 3],
            }))
          : desk.session.reviewGroup === 'Invoices'
            ? rows
            : [];
        return {
          ready: !window.pending,
          generated_at: at(6),
          stale: !!window.stale,
          rows: path.endsWith('offset=0') ? data.slice(0, 10) : data.slice(9),
          next: path.endsWith('offset=0') ? 50 : 0,
          partial: false,
          as_of: at(0),
        };
      }
      throw new Error('Unexpected ' + path);
    };
    await desk.ngOnInit();
  });

  const button = (name) => page.getByRole('button', { name, exact: true });

  const metric = (name) =>
    page.locator('.metrics article').filter({ hasText: name }).locator('strong').innerText();
  const sidebar = page.getByRole('complementary', { name: 'Review sidebar' });
  assert.equal((await sidebar.boundingBox()).width, 268);
  await button('Collapse sidebar').click();
  await button('Expand sidebar').waitFor();
  assert.equal((await sidebar.boundingBox()).width, 64);
  assert(await button('My performance').locator('runloom-icon').isVisible());
  await button('My performance').focus();
  await page.getByRole('tooltip', { name: 'My performance' }).waitFor();
  await page.keyboard.press('Escape');
  await page.getByRole('tooltip').waitFor({ state: 'hidden' });
  await button('Tasks').hover();
  await page.getByRole('tooltip', { name: 'Tasks' }).waitFor();
  await button('My performance').click();
  await page
    .getByRole('button', { name: /^Open run / })
    .first()
    .click();
  await page.getByRole('region', { name: 'Run timeline' }).waitFor();
  assert.equal(await button('Tasks').getAttribute('aria-current'), 'page');
  assert.equal(await button('Workflow runs').getAttribute('aria-pressed'), 'true');
  await button('My performance').click();
  await page.getByLabel('Period').selectOption('30');
  assert.equal(await button('My performance').getAttribute('aria-current'), 'page');
  await button('Expand sidebar').click();
  await button('Collapse sidebar').waitFor();
  assert.equal((await sidebar.boundingBox()).width, 268);
  assert.equal(await metric('Open reviews'), '3');
  assert.equal(await metric('Completed'), '18');
  assert.equal(await metric('Avg. resolution'), '20m 0s');
  assert.equal(await metric('On time'), '83%');
  assert.equal(await button('Team performance').count(), 0);
  await page.getByLabel('Period').selectOption('7');

  const capture = async (name) => {
    if (process.env.RUNLOOM_REVIEW_SCREENSHOTS)
      await page.screenshot({
        path: process.env.RUNLOOM_REVIEW_SCREENSHOTS + '/' + name + '.png',
        fullPage: true,
      });
  };
  await page.getByText(/Through Dec 15, 2026/).waitFor();
  await capture('my-performance');
  await page.getByLabel('Include tests').check();
  await page.locator('.metrics strong').filter({ hasText: /^19$/ }).waitFor();
  assert.equal(await metric('Completed'), '19');
  const [download] = await Promise.all([
    page.waitForEvent('download'),
    button('Export CSV').click(),
  ]);
  const { readFile } = await import('node:fs/promises');
  assert.equal((await readFile(await download.path(), 'utf8')).split('\r\n').length, 23);
  await page.getByLabel('Review group').selectOption('Returns');
  await page.getByText('No reviews in this selection').waitFor();
  await page.getByLabel('Review group').selectOption('Invoices');
  assert.equal(await metric('Open reviews'), '3');
  await page.evaluate(() => (window.stale = true));
  await button('Refresh').click();
  await page.getByText(/latest report is delayed/).waitFor();
  await page.evaluate(() => (window.pending = true));
  await button('Refresh').click();
  await page.getByText('First report pending').waitFor();
  await page.evaluate(() => (window.deny = true));
  await button('Refresh').click();
  await page.getByRole('alert').waitFor();
  assert.equal(await page.locator('tbody tr').count(), 0);
  await page.evaluate(() => {
    window.pending = false;
    window.deny = false;
    window.stale = false;
    Object.assign(window.reportTeam, { role: 'review_manager', manage: true });
  });
  await button('Tasks').click();
  await button('Team performance').click();
  await page.getByText('Team workload', { exact: true }).first().waitFor();
  const table = page.getByRole('table', { name: 'Team workload' });
  assert.equal(await table.locator('tbody tr').count(), 4);
  await capture('team-performance');
  await page.getByLabel('Group by').selectOption('group');
  await table.getByText('Returns').waitFor();
  assert.equal(await table.locator('tbody tr').count(), 2);
  await page.getByLabel('Group', { exact: true }).selectOption('Returns');
  await page.getByText('Group only').first().waitFor();
  assert.equal(await page.getByRole('button', { name: /Open run / }).count(), 0);
  await button('Collapse sidebar').click();
  await button('Expand sidebar').waitFor();
  const icons = await sidebar
    .getByRole('navigation')
    .locator('runloom-icon svg path')
    .evaluateAll((paths) => paths.map((path) => path.getAttribute('d')));
  assert.equal(icons.length, 4);
  assert.equal(new Set(icons).size, 4);
  await sidebar.getByRole('button', { name: /^Appearance:/ }).click();
  await page.getByRole('group', { name: 'Color theme' }).waitFor();
  await page.keyboard.press('Escape');
  await button('My account').click();
  await button('Close profile').click();
  await page.setViewportSize({ width: 390, height: 844 });
  const toggle = button('Toggle workspace sidebar');
  await toggle.waitFor();
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await toggle.click();
  await button('Close sidebar').waitFor();
  await page.keyboard.press('Escape');
  await button('Close sidebar').waitFor({ state: 'hidden' });
  assert(await toggle.evaluate((el) => el === document.activeElement));
  await toggle.click();
  await button('My performance').click();
  await table.waitFor({ state: 'detached' });
  await button('Close sidebar').waitFor({ state: 'hidden' });
  await page.setViewportSize({ width: 900, height: 720 });
  await button('Expand sidebar').waitFor();
  assert.equal((await sidebar.boundingBox()).width, 64);
  assert.deepEqual(errors, []);
  console.log(
    'PASS: personal metrics, pagination, filters, CSV, group changes revoked access and team workload',
  );
} finally {
  await browser.close();
}
