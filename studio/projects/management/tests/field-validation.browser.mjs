// The real Management UI with an isolated team and read-only API fixtures.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.RUNLOOM_CHROME || undefined,
});
const page = await browser.newPage();
page.setDefaultTimeout(10000);
const team = { id: 'team', name: 'Team', role: 'admin' };
const org = { id: 'org', name: 'Org', role: 'owner', teams: [team] };
const errors = [],
  writes = [];
page.on('pageerror', (error) => errors.push(error.message));
await page.route('**/api/**', (route) => {
  const path = new URL(route.request().url()).pathname;
  if (route.request().method() !== 'GET') writes.push(path);
  if (path.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
  let json = [];
  if (path.endsWith('/hierarchy')) json = { root: org, children: [], max_children: 3 };
  if (path.endsWith('/orgs/creation'))
    json = { can_create: true, can_create_root: true, parents: [], max_children: 3 };
  if (path.endsWith('/environment')) json = {};
  if (path.endsWith('/connections') || path.endsWith('/secrets'))
    json = { configured: true, items: [] };
  if (path.endsWith('/definitions'))
    json = [{ id: 'main', name: 'Main', latest_version: 1, published_kind: 'main' }];
  return route.fulfill({ json });
});

async function open(section) {
  await page.goto(
    new URL('/management/' + section, process.env.RUNLOOM_UI_URL || 'http://localhost:4200').href,
  );
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate((org) => {
    const auth = window.ng.getComponent(document.querySelector('app-root')).auth;
    auth.bearer = async () => 'synthetic';
    auth.profile.set({ user: { id: 'user' }, organizations: [org] });
    auth.organizationId.set(org.id);
    auth.teamId.set(org.teams[0].id);
    auth.signedIn.set(true);
  }, org);
}

const button = (name) => page.getByRole('button', { name, exact: true });

async function expectInvalid(field) {
  await field.locator('xpath=self::*[@aria-invalid="true"]').waitFor();
  assert.ok(
    await field.evaluate((el) => {
      const ids = (el.getAttribute('aria-describedby') || '').split(/\s+/);
      return (
        el === document.activeElement &&
        ids.some((id) => document.getElementById(id)?.textContent.trim())
      );
    }),
  );
}
try {
  await open('teams');
  const email = page.getByLabel('Team member email');
  await email.fill('missing-domain');
  await email.press('Enter');
  await expectInvalid(email);
  await email.fill('person@example.test');
  await page.waitForFunction(
    () => !document.querySelector('[name=teamEmail]').hasAttribute('aria-invalid'),
  );

  await open('organization');
  await button('Create organization').click();
  await expectInvalid(page.getByLabel('New organization name'));

  await open('connections');
  await button('Add connection').click();
  await button('Save connection').click();
  await expectInvalid(page.getByRole('dialog').locator('input[name=name]'));
  assert.ok((await page.locator('form input[aria-invalid=true]').count()) > 1);

  await open('secrets');
  await button('Add secret').click();
  await button('Save secret').click();
  await expectInvalid(page.getByLabel('Secret name', { exact: true }));
  await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
  await page.getByRole('tab', { name: 'Variables' }).click();
  await button('Add variable').click();
  const variable = page.getByRole('dialog');
  await variable.getByLabel('Name', { exact: true }).fill('SETTINGS');
  await variable.getByLabel('Value format').selectOption('json');
  await variable.getByLabel('Value', { exact: true }).fill('{');
  await button('Save variable').click();
  await expectInvalid(variable.getByLabel('Value', { exact: true }));

  await open('prompts');
  await button('New prompt').click();
  await button('Save draft').click();
  await expectInvalid(page.getByLabel('Prompt template', { exact: true }));

  await open('schedules');
  await button('New schedule').click();
  const input = page.getByLabel('Schedule input');
  await input.fill('[]');
  await button('Create schedule').click();
  await expectInvalid(input);
  await input.fill('{}');
  await page.waitForFunction(
    () => !document.querySelector('[name=input]').hasAttribute('aria-invalid'),
  );

  assert.deepEqual(writes, []);
  assert.deepEqual(errors, []);
  console.log(
    'PASS field highlighting, keyboard focus, accessible hints and recovery across Management editors',
  );
} finally {
  await browser.close();
}
