// Run against the development review app with a synthetic session.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const url = new URL('/review/', process.env.RUNLOOM_REVIEW_URL || 'http://127.0.0.1:4205');
assert(['localhost', '127.0.0.1'].includes(url.hostname));
const browser = await chromium.launch({ executablePath: process.env.RUNLOOM_CHROME || undefined });
try {
  const page = await browser.newPage({
    reducedMotion: 'reduce',
    viewport: { width: 1440, height: 920 },
  });
  const errors = [];
  page.setDefaultTimeout(5000);
  page.on('pageerror', (error) => errors.push(error.message));
  page.on('console', (msg) => {
    if (msg.type() === 'error' && !msg.text().includes('503')) errors.push(msg.text());
  });
  await page.route('**/api/v1/auth/config', (route) => route.fulfill({ status: 503, json: {} }));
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

    const time = (minutes) => new Date(Date.now() + minutes * 60000).toISOString();

    const task = (run, definition, prompt, data) => ({
      workflow: 'order-' + run,
      run,
      task_id: 'check',
      definition,
      prompt,
      ...data,
    });
    const tasks = [
      task('1', 'invoice-review', 'Review invoice discrepancy', {
        tags: ['INV-2048', 'Priority'],
        due_at: time(-15),
      }),
      task('2', 'vendor-onboarding', 'Verify supplier bank details', {
        tags: ['Northwind'],
        due_at: time(180),
        remind_at: time(-4),
      }),
      task('3', 'purchase-approval', 'Check the purchase order total', {
        draft_run: true,
        tags: ['PO-165'],
        due_at: time(900),
        claim_until: time(-1),
        claimed_by: 'alex',
      }),
      task('4', 'invoice-review', 'Confirm revised payment terms', {
        tags: ['INV-2022'],
        has_draft: true,
        form: { mode: 'approval' },
        claimed_by: 'me',
        claim_until: time(10),
        due_at: time(60),
      }),
      task('5', 'expense-claims', 'Verify the travel receipt', {
        tags: ['Travel'],
        claimed_by: 'me',
        claim_until: time(14),
      }),
      task('6', 'vendor-onboarding', 'Review the tax certificate', {
        claimed_by: 'alex',
        claim_until: time(7),
        due_at: time(120),
        remind_at: time(-1),
        remind_who: 'claimant',
        tags: ['Woodgrove'],
      }),
    ];

    const decision = (run, definition, actor, operation, tag) => ({
      run,
      workflow: 'order-' + run,
      task: 'check',
      definition,
      actor,
      operation,
      tags: [tag],
      at: time(-Number(run)),
      status: 'completed',
    });
    const done = [
      decision('7', 'invoice-review', 'Alex', 'approve', 'INV-2009'),
      decision('8', 'expense-claims', 'Jordan', 'confirm', 'Travel'),
    ];
    const more = [done[1], decision('9', 'purchase-approval', 'Jordan', 'reject', 'PO-164')];
    let draft = { reason: 'Revised terms received.' };
    window.operations = [];
    desk.session.signIn = async () => {};
    desk.session.call = async (path, method, body) => {
      if (path === 'me')
        return {
          subject: 'me',
          user: { name: 'Sam Rivera', email: 'sam@example.test' },
          teams: [team],
        };
      if (path.startsWith('teams/finance/tasks?') && desk.session.reviewGroup !== 'Invoices')
        return { tasks: [], next: 0 };
      if (path.includes('?view=completed'))
        return path.endsWith('=50') ? { tasks: more, next: 0 } : { tasks: done, next: 50 };
      if (path.includes('tasks?after='))
        return path.endsWith('=second')
          ? { tasks: tasks.slice(3), next: '' }
          : { tasks: tasks.slice(0, 3), next: 'second' };
      if (path.includes('runs?offset=')) return { runs: [], next: 0 };
      if (path.includes('runs/order-7?run=7'))
        return { summary: { ...done[0], version: 1 }, tasks: [], nodes: [], decisions: [] };
      if (path === 'teams/finance/tasks' && method === 'POST') {
        window.operations.push(body.operation);
        const row = tasks.find((t) => t.run === body.run);
        if (body.operation === 'open-draft') return { draft };
        if (body.operation === 'save-draft') {
          draft = { reason: body.reason };
          return {};
        }
        if (body.operation === 'claim') {
          if (body.run === '2') throw new Error('Already claimed by another reviewer.');
          return Object.assign(row, { claim_until: time(15), claimed_by: 'me' });
        }
        if (body.operation === 'approve' && body.reason) {
          tasks.splice(tasks.indexOf(row), 1);
          done.unshift(decision(row.run, row.definition, 'Sam', 'approve', row.tags[0]));
          return {};
        }
      }
      throw new Error('Unexpected request ' + path);
    };
    await desk.ngOnInit();
  });

  const button = (name) => page.getByRole('button', { name, exact: true });

  const lane = (name) => page.locator('[data-lane="' + name + '"]');

  const cards = (name) => lane(name).locator('.ticket');
  const dialog = page.getByRole('dialog');

  const operations = () => page.evaluate(() => window.operations);
  const nav = page.getByRole('navigation', { name: 'Review navigation' });
  assert.equal(
    await nav.getByRole('button', { name: /^(Inbox|Cases|Workflow runs|Run history)$/ }).count(),
    0,
  );
  assert.equal(await button('Tasks').getAttribute('aria-current'), 'page');
  assert.equal(await button('Available').getAttribute('aria-pressed'), 'true');
  await button('Board').click();
  await lane('Completed').getByText('INV-2009').waitFor();
  assert.deepEqual(
    await Promise.all(
      ['Available', 'Mine', 'With others', 'Completed'].map((name) => cards(name).count()),
    ),
    [3, 2, 1, 2],
  );
  assert.equal(await page.getByText('Reminder', { exact: true }).count(), 1);
  assert.equal(await lane('Available').getByText('Overdue').count(), 1);
  assert.equal(await lane('Mine').getByText('Saved draft').count(), 1);
  assert.equal(await button('Unassigned').count(), 0);
  if (process.env.RUNLOOM_REVIEW_SCREENSHOTS) {
    for (const theme of ['light', 'dark']) {
      await page.evaluate((theme) => (document.documentElement.dataset.theme = theme), theme);
      await page.screenshot({
        path: process.env.RUNLOOM_REVIEW_SCREENSHOTS + '/kanban-' + theme + '.png',
      });
    }
  }
  const search = page.getByRole('searchbox');
  await search.fill('inv-2048');
  assert.equal(await page.locator('.ticket').count(), 1);
  await search.fill('');
  await button('Load more').click();
  await lane('Completed').getByText('PO-164').waitFor();
  assert.equal(await cards('Completed').count(), 3);
  await cards('With others').first().click();
  assert(await button('Claimed by another reviewer').isDisabled());
  await page.keyboard.press('Escape');
  await cards('Available').first().dragTo(lane('Completed'));
  assert.deepEqual(await operations(), []);
  await cards('Available').nth(1).dragTo(lane('Mine'));
  await page.getByRole('alert').getByText('Already claimed by another reviewer.').waitFor();
  assert.equal(await cards('Available').count(), 3);
  await cards('Available').first().dragTo(lane('Mine'));
  await dialog.waitFor();
  assert.equal(await cards('Mine').count(), 3);
  assert.deepEqual(await operations(), ['claim', 'claim']);
  await button('Approve').click();
  await dialog.getByText('Enter a reason for this action.').waitFor();
  await dialog.getByLabel('Decision reason').fill('Verified invoice.');
  page.once('dialog', (prompt) => prompt.dismiss());
  await page.keyboard.press('Escape');
  assert(await dialog.isVisible());
  await button('Approve').click();
  await lane('Completed').getByText('INV-2048').waitFor();
  assert.equal(await lane('Completed').getByText('PO-164').count(), 1);
  assert.equal(await cards('Mine').count(), 2);
  await cards('Mine').first().press('Enter');
  assert.equal(await dialog.getByLabel('Decision reason').inputValue(), 'Revised terms received.');
  await dialog.getByLabel('Decision reason').fill('Checked terms.');
  await button('Save draft').click();
  await button('Close review').click();
  await cards('Mine').first().click();
  assert.equal(await dialog.getByLabel('Decision reason').inputValue(), 'Checked terms.');
  await button('Close review').click();
  await cards('Completed').filter({ hasText: 'INV-2009' }).click();
  await page.getByRole('region', { name: 'Run timeline' }).waitFor();
  assert.equal(await button('Tasks').getAttribute('aria-current'), 'page');
  assert.equal(await button('Workflow runs').getAttribute('aria-pressed'), 'true');
  assert.equal(await button('Board').getAttribute('aria-pressed'), 'false');
  await button('Board').click();
  await search.fill('INV-2009');
  await page.getByLabel('Review group').selectOption({ label: 'Returns' });
  await page.getByRole('region', { name: 'Review board for Returns' }).waitFor();
  assert.equal(await page.locator('.ticket').count(), 0);
  assert.equal(await search.inputValue(), '');
  await page.getByLabel('Review group').selectOption({ label: 'Invoices' });
  await page.setViewportSize({ width: 390, height: 844 });
  await cards('Available').getByText('PO-165').waitFor();
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await cards('Available').filter({ hasText: 'PO-165' }).click();
  await button('Claim review').click();
  await button('Approve').waitFor();
  await button('Close review').click();
  await button('Mine').click();
  await page.getByText('Check the purchase order total').click();
  await button('Approve').waitFor();
  await page.getByLabel('Decision reason').fill('Check the total');
  page.once('dialog', (prompt) => prompt.dismiss());
  await button('Workflow runs').click();
  assert.equal(await page.getByLabel('Decision reason').inputValue(), 'Check the total');
  page.once('dialog', (prompt) => prompt.accept());
  await button('Workflow runs').click();
  await page.getByRole('searchbox', { name: 'Search loaded runs' }).waitFor();
  assert.equal(await dialog.count(), 0);
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await button('Mine').click();
  await page.getByText('Check the purchase order total').waitFor();
  assert.equal(await button('Workflow runs').getAttribute('aria-pressed'), 'false');
  assert.deepEqual(errors, []);
  console.log(
    'PASS: review board lanes, search, paging, claims, draft, approval, history, groups, mobile and list',
  );
} finally {
  await browser.close();
}
