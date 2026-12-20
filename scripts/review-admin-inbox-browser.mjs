// Exercise the development dashboard with a synthetic review session.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const url = new URL('/review/', process.env.RUNLOOM_REVIEW_URL || 'http://127.0.0.1:4205');
assert(['localhost', '127.0.0.1'].includes(url.hostname));
const browser = await chromium.launch({ executablePath: process.env.RUNLOOM_CHROME || undefined });
try {
  const page = await browser.newPage();
  await page.route('**/api/v1/auth/config', (route) => route.fulfill({ status: 503, json: {} }));
  await page.goto(url.href);
  await page.getByRole('alert').waitFor();
  await page.evaluate(async () => {
    const desk = window.ng.getComponent(document.querySelector('rl-review'));
    const team = { id: 'orders', name: 'Orders', role: '', group: '', manage: true, admin: true };
    desk.session.signIn = async () => {};
    desk.session.call = async (path) => {
      if (path === 'me') return { subject: 'admin', teams: [{ ...team }] };
      if (path === 'teams/orders/members') return { members: [] };
      if (path === 'teams/orders/members/import') {
        Object.assign(team, { role: 'reviewer', group: 'claims' });
        return { changes: [] };
      }
      if (path.startsWith('teams/orders/tasks?') && team.role) {
        return {
          tasks: [
            {
              workflow: 'order',
              definition: 'Order',
              run: '123',
              task_id: 'check',
              prompt: 'Verify order',
            },
          ],
          next: '',
        };
      }
      throw new Error('Unexpected request ' + path);
    };
    await desk.ngOnInit();
  });
  await page.getByRole('heading', { name: 'Join a review group to receive tasks' }).waitFor();
  const tasks = page.getByRole('button', { name: 'Tasks', exact: true });
  const runs = page.getByRole('button', { name: 'Workflow runs', exact: true });
  assert.equal(await tasks.getAttribute('aria-current'), 'page');
  assert.equal(await runs.count(), 0);
  await page.getByRole('button', { name: 'Manage team members' }).click();
  await page.getByRole('heading', { name: 'Members', exact: true }).waitFor();
  await page.evaluate(async () => {
    const desk = window.ng.getComponent(document.querySelector('rl-review'));
    desk.csv.set('email,role,group\nadmin@example.test,reviewer,claims');
    desk.importMembers(true);
  });
  await page.getByText('Review membership updated.').waitFor();
  await tasks.click();
  await page.getByText('Verify order').waitFor();
  assert.equal(await runs.count(), 1);
  assert.equal(await page.getByRole('alert').count(), 0);
  console.log('PASS: admin Tasks page and reviewer enrollment in the same session');
} finally {
  await browser.close();
}
