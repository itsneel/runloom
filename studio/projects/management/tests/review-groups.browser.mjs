// Invoked by TestReviewGroupBrowser. Only identity, task counts and usage are fixtures.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const [ui, api] = process.argv.slice(2);
for (const url of [ui, api]) assert.equal(new URL(url).hostname, '127.0.0.1');
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.RUNLOOM_CHROME || undefined,
});
const page = await browser.newPage({ viewport: { width: 1440, height: 960 } });
page.setDefaultTimeout(10000);
const errors = [];
let failReviewUsage = false;
page.on('pageerror', (e) => errors.push(e.message));

const button = (name, root = page) => root.getByRole('button', { name, exact: true });

const tab = (name) => page.getByRole('tab', { name, exact: true });

const totals = () => page.locator('runloom-review-groups .stats dd').allTextContents();

const groupRow = (name) => page.getByRole('row').filter({ has: button('View members of ' + name) });

async function checkNarrowLayout(selector) {
  await page.setViewportSize({ width: 390, height: 844 });
  const region = page.locator(selector);
  await region.waitFor();
  assert(
    await region.evaluate((el) => el.scrollWidth <= el.clientWidth + 1),
    selector + ' overflows at phone width',
  );
  assert(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
    'page overflows at phone width',
  );
  await page.setViewportSize({ width: 1440, height: 960 });
}
const dialog = page.getByRole('dialog');
await page.route('**/api/**', async (route) => {
  const path = new URL(route.request().url()).pathname;
  if (path === '/api/v1/auth/config') return route.fulfill({ status: 503, json: {} });
  if (path.endsWith('/runs')) return route.fulfill({ json: { runs: [], next: 0 } });
  if (path.endsWith('/tasks')) return route.fulfill({ json: { tasks: [] } });
  if (path === '/api/v1/review/teams/team/review-group-usage') {
    if (failReviewUsage) return route.fulfill({ status: 503, json: {} });
    return route.fulfill({ json: { claims: 2, finance: 0 } });
  }
  if (path === '/api/v1/studio/review-group-usage') return route.fulfill({ json: { claims: 2 } });
  if (
    path.startsWith('/api/v1/studio/orgs/org/teams/team/') ||
    path.startsWith('/api/v1/review/')
  ) {
    const response = await route.fetch({ url: api + path });
    if (!response.ok()) console.error(path, response.status(), await response.text());
    return route.fulfill({ response });
  }
  return route.fulfill({ json: [] });
});

async function studio(role) {
  await page.goto(ui + '/management/teams');
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate((role) => {
    const shell = window.ng.getComponent(document.querySelector('app-root'));
    shell.error = '';
    shell.auth.bearer = async () => role;
    shell.auth.profile.set({
      user: { id: role, email: role + '@example.test' },
      organizations: [
        {
          id: 'org',
          name: 'Example',
          role: 'member',
          teams: [{ id: 'team', name: 'Engineering', role }],
        },
      ],
    });
    shell.auth.organizationId.set('org');
    shell.auth.teamId.set('team');
    shell.auth.signedIn.set(true);
  }, role);
  await page.getByRole('tab', { name: 'Review groups' }).click();
}
try {
  await studio('editor');
  await button('New group').click();
  await dialog.getByLabel('Group name').fill('No_underscores');
  assert(await button('Create group', dialog).isDisabled());
  await dialog.getByLabel('Group name').fill('Claims');
  await button('Create group', dialog).click();
  await button('Rename Claims').click();
  await dialog.getByLabel('Group name').fill('Claims Team-2');
  await button('Save changes', dialog).click();
  await dialog.waitFor({ state: 'hidden' });
  await button('View members of Claims Team-2').click();
  await page.getByRole('tab', { name: 'Review members', selected: true }).waitFor();
  await button('Add member').click();
  await dialog.getByLabel('Sign-in email').fill('new-user@example.test');
  await dialog.getByLabel('Review role').selectOption('review_manager');
  await button('Add member', dialog).click();
  const lead = page.getByRole('row').filter({ hasText: 'new-user@example.test' });
  await lead.getByText('Review manager').waitFor();
  await lead.getByText('None').waitFor();
  await tab('Review groups').click();
  const claims = groupRow('Claims Team-2');
  await claims.waitFor();
  assert.deepEqual(
    (await claims.getByRole('cell').allTextContents()).slice(1, 5).map((t) => t.trim()),
    ['1', '1', '2', 'Active'],
  );
  await button('New group').click();
  await dialog.getByLabel('Group name').fill('Finance');
  await button('Create group', dialog).click();
  await dialog.waitFor({ state: 'hidden' });
  await button('View members of Finance').waitFor();
  await tab('Review groups').press('ArrowRight');
  await button('Import CSV').click();
  await dialog.getByLabel('CSV file').setInputFiles({
    name: 'members.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from('email,role,group\nviewer@example.test,reviewer,finance'),
  });
  await button('Preview import', dialog).click();
  await dialog.getByText(/viewer@example.test.*added/).waitFor();
  await button('Apply import', dialog).click();
  const dual = page.getByRole('row').filter({ hasText: 'viewer@example.test' });
  await dual.getByText('viewer', { exact: true }).waitFor();
  assert.deepEqual(await totals(), ['2', '2', '1']);
  await studio('viewer');
  await button('View members of Finance').waitFor();
  assert.equal(await button('New group').count(), 0);
  assert.equal(await button('Rename Finance').count(), 0);
  assert.deepEqual(await totals(), ['2', '2', '1']);
  await checkNarrowLayout('runloom-review-groups');
  await page.getByLabel('Search groups').fill('FIN');
  await claims.waitFor({ state: 'hidden' });
  await button('View members of Finance').click();
  await dual.waitFor();
  await lead.waitFor({ state: 'hidden' });
  assert.equal(await button('Add member').count(), 0);
  assert.equal(await button('Edit viewer@example.test').count(), 0);
  await page.getByLabel('Review group', { exact: true }).selectOption('');
  await lead.waitFor();
  await page.goto(ui + '/review/');
  await page.getByText('Sign-in configuration is unavailable.').waitFor();
  await page.evaluate(async () => {
    const desk = window.ng.getComponent(document.querySelector('rl-review'));
    desk.session.signIn = async () => {};
    desk.session.client = {
      authenticated: true,
      token: 'new-user',
      updateToken: async () => false,
      createAccountUrl: () => undefined,
    };
    await desk.ngOnInit();
  });
  await button('Workflow runs').click();
  await page.getByText('No matching runs on this page.').waitFor();
  await button('Team members').click();
  await lead.waitFor();
  assert.equal(await lead.getByRole('button').count(), 0);
  assert.equal(await button('New group').count(), 0);
  assert.equal(await page.getByLabel('Review role').count(), 0);
  assert.equal(await page.getByLabel('Verified sign-in email').count(), 0);
  await page.getByLabel('Search review members').fill('viewer');
  failReviewUsage = true;
  await tab('Members').press('ArrowRight');
  await page.getByText(/Workflow counts are unavailable/).waitFor();
  assert.equal(await tab('Groups').getAttribute('aria-selected'), 'true');
  await claims.getByText('—').waitFor();
  failReviewUsage = false;
  await button('Refresh').click();
  await claims.getByRole('cell').last().getByText('2', { exact: true }).waitFor();

  const counts = async (row) =>
    (await row.getByRole('cell').allTextContents()).slice(1).map((text) => text.trim());
  assert.deepEqual(await counts(claims), ['1', '1', '2']);
  assert.deepEqual(await counts(groupRow('Finance')), ['2', '0', '0']);
  assert.equal(await claims.getByRole('button').count(), 1);
  assert.equal(await button('New group').count(), 0);
  await checkNarrowLayout('#roster-content');
  await button('View members of Claims Team-2').click();
  await lead.waitFor();
  assert.equal(await page.getByLabel('Search review members').inputValue(), '');
  assert.equal(await page.getByLabel('Filter by review group').inputValue(), 'claims');
  await dual.waitFor({ state: 'hidden' });
  await tab('Members').press('End');
  await button('Choose a CSV file').waitFor();
  await button('Add reviewer').waitFor();
  assert.equal(await tab('Add members').getAttribute('aria-selected'), 'true');
  const cards = page.locator('#roster-content .intake');

  const positions = () => cards.evaluateAll((els) => els.map((el) => el.getBoundingClientRect()));
  const [left, right] = await positions();
  assert(left.right <= right.left && left.top === right.top);
  await checkNarrowLayout('#roster-content');
  await page.setViewportSize({ width: 390, height: 844 });
  const [top, bottom] = await positions();
  assert(top.bottom <= bottom.top);
  await page.setViewportSize({ width: 1440, height: 960 });
  await page.locator('#roster-content input[type=file]').setInputFiles({
    name: 'members.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from('email,role,group\nextra@example.test,reviewer,finance'),
  });
  await button('Preview import').click();
  await button('Apply import').click();
  await page.getByRole('row').filter({ hasText: 'extra@example.test' }).waitFor();
  assert.equal(await tab('Members').getAttribute('aria-selected'), 'true');
  await checkNarrowLayout('#roster-content');
  await page.getByLabel('Filter by review group').selectOption('claims');
  await dual.waitFor({ state: 'hidden' });
  await tab('Add members').click();
  await lead.waitFor({ state: 'hidden' });
  assert.equal(await page.getByLabel('Review role').count(), 0);
  assert(await page.getByRole('checkbox', { name: /Claims Team-2/ }).isChecked());
  await page.getByLabel('Verified sign-in email').fill('outsider@example.test');
  await page.getByRole('checkbox', { name: /Claims Team-2/ }).check();
  await button('Add reviewer').click();
  await page.getByRole('row').filter({ hasText: 'outsider@example.test' }).waitFor();
  await button('Edit outsider@example.test').click();
  assert.equal(await button('Choose a CSV file').count(), 0);
  await page.getByRole('checkbox', { name: /Finance/ }).check();
  await button('Save assignments').click();
  await page
    .getByRole('row')
    .filter({ hasText: 'outsider@example.test' })
    .getByText('claims, finance')
    .waitFor();
  await tab('Groups').click();
  await claims.getByRole('cell').last().getByText('2', { exact: true }).waitFor();
  assert.deepEqual(await counts(claims), ['2', '1', '2']);
  assert.deepEqual(await counts(groupRow('Finance')), ['4', '0', '0']);
  await studio('editor');
  await button('View members of Claims Team-2').waitFor();
  assert.deepEqual(await totals(), ['2', '4', '1']);
  assert.deepEqual(
    (await claims.getByRole('cell').allTextContents()).slice(1, 5).map((t) => t.trim()),
    ['2', '1', '2', 'Active'],
  );
  await button('View members of Claims Team-2').click();
  await page
    .getByRole('row')
    .filter({ hasText: 'outsider@example.test' })
    .getByText('claims, finance')
    .waitFor();
  await tab('Review groups').click();
  await button('Archive Claims Team-2').click();
  await button('Archive group', dialog).click();
  await button('Restore Claims Team-2').waitFor();
  await claims.getByText('Archived').waitFor();
  await button('View members of Claims Team-2').click();
  assert.equal(await button('Add member').count(), 0);
  await tab('Review groups').click();
  await button('Restore Claims Team-2').click();
  await button('Restore group', dialog).click();
  await claims.getByText('Active').waitFor();
  await button('View members of Claims Team-2').click();
  await button('Add member').waitFor();
  await button('Remove new-user@example.test').click();
  await button('Remove member', dialog).click();
  await lead.waitFor({ state: 'detached' });
  assert.deepEqual(await totals(), ['2', '4', '0']);
  assert.deepEqual(errors, []);
} catch (e) {
  console.error(errors, (await page.locator('body').innerText()).slice(-750));
  throw e;
} finally {
  await browser.close();
}
