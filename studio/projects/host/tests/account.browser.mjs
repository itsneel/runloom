// Local Studio with synthetic identity data. No passwords, email, or live sessions are changed.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const origin = process.env.RUNLOOM_UI_URL || 'http://localhost:4200';
assert(['localhost', '127.0.0.1'].includes(new URL(origin).hostname));
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 960 } });
  page.setDefaultTimeout(10000);
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  let profile = {
    username: 'alex',
    firstName: 'Alex',
    lastName: 'Morgan',
    email: 'alex@example.test',
    emailVerified: true,
    attributes: { locale: ['en'] },
    userProfileMetadata: {
      attributes: [
        { name: 'firstName', required: true, readOnly: false },
        { name: 'lastName', readOnly: false },
      ],
    },
  };
  let others = ['other-1', 'other-2'];
  const revoked = [];
  let restricted = false;
  const realm = '/auth/realms/runloom/account/';
  await page.route('**/api/**', (route) =>
    route.fulfill({ status: route.request().url().endsWith('/auth/config') ? 503 : 200, json: [] }),
  );
  await page.route('**/auth/realms/runloom/account/**', async (route) => {
    const url = new URL(route.request().url());
    assert.equal(route.request().headers().authorization, 'Bearer synthetic');
    if (restricted) return route.fulfill({ status: 403 });
    if (url.pathname === realm && route.request().method() === 'POST') {
      const data = route.request().postDataJSON();
      assert.deepEqual(data.attributes, profile.attributes);
      assert.equal(data.email, profile.email);
      profile = { ...profile, ...data };
      return route.fulfill({ status: 204 });
    }
    if (url.pathname === realm) return route.fulfill({ json: profile });
    if (url.pathname.endsWith('/credentials'))
      return route.fulfill({
        json: [
          {
            type: 'password',
            userCredentialMetadatas: [{ credential: { createdDate: 1700000000000 } }],
          },
        ],
      });
    if (url.pathname.endsWith('/sessions/devices'))
      return route.fulfill({
        json: [
          {
            os: 'Linux',
            sessions: [
              { id: 'current', browser: 'Chrome', current: true, lastAccess: 1700000000 },
              ...others.map((id) => ({
                id,
                browser: 'Other browser',
                current: false,
                lastAccess: 1700000000,
              })),
            ],
          },
        ],
      });
    assert.equal(route.request().method(), 'DELETE');
    if (url.pathname.endsWith('/sessions')) {
      assert.equal(url.searchParams.get('current'), 'false');
      others = [];
    } else {
      const id = url.pathname.split('/').at(-1);
      assert(others.includes(id));
      others = others.filter((other) => other !== id);
    }
    revoked.push(url.pathname);
    return route.fulfill({ status: 204 });
  });
  await page.goto(origin + '/mcp');
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate(() => {
    const shell = window.ng.getComponent(document.querySelector('app-root'));
    shell.error = '';
    const auth = shell.auth;
    auth.config = { url: '/auth', realm: 'runloom', clientId: 'runloom' };
    auth.bearer = async () => 'synthetic';
    auth.profile.set({
      user: { id: 'user', name: 'Alex Morgan', email: 'alex@example.test' },
      organizations: [
        {
          id: 'org',
          name: 'Example',
          role: 'member',
          teams: [{ id: 'team', name: 'Design', role: 'viewer' }],
        },
      ],
    });
    auth.organizationId.set('org');
    auth.teamId.set('team');
    auth.signedIn.set(true);
  });
  const entry = page.getByRole('button', { name: 'My account', exact: true });
  await entry.click();
  await page.waitForURL('**/account');
  const account = page.locator('runloom-account');
  const first = account.getByLabel('First name');
  await first.fill('Alexandra');
  await account.getByRole('button', { name: 'Sessions', exact: true }).click();
  await page.getByTestId('dialog-cancel').click();
  assert.equal(await first.inputValue(), 'Alexandra');
  await account.getByRole('button', { name: 'Save changes' }).click();
  await account.getByText('Name saved.').waitFor();
  assert.equal(profile.firstName, 'Alexandra');
  assert.equal(
    await account.getByRole('link', { name: 'Change password' }).getAttribute('href'),
    origin + realm + 'account-security/signing-in',
  );
  await account.getByRole('button', { name: 'Sessions', exact: true }).click();
  await account.getByText('This session', { exact: true }).waitFor();
  await account.getByRole('button', { name: 'Sign out', exact: true }).nth(1).click();
  await page.getByTestId('dialog-confirm').click();
  await account.getByText('Session signed out.').waitFor();
  await account.getByRole('button', { name: 'Sign out other sessions' }).click();
  await page.getByTestId('dialog-confirm').click();
  await account.getByText('Other sessions signed out.').waitFor();
  assert.deepEqual(revoked, [realm + 'sessions/other-1', realm + 'sessions']);
  await account.getByRole('button', { name: 'My access' }).click();
  await account.getByText('viewer', { exact: true }).waitFor();
  assert.equal(await account.getByRole('link', { name: /MCP/ }).count(), 0);
  restricted = true;
  await account.getByRole('button', { name: 'Sessions', exact: true }).click();
  await account.getByRole('alert').waitFor();
  assert.equal(await account.getByRole('link', { name: /Open provider sessions/ }).count(), 1);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole('button', { name: 'Toggle workspace sidebar' }).click();
  await entry.click();
  await page.waitForFunction(() => document.querySelector('#workspace-sidebar')?.inert === true);
  assert.equal(await account.evaluate((el) => el.scrollWidth <= el.clientWidth), true);
  assert.deepEqual(errors, []);
  console.log(
    'PASS account navigation, viewer profile, name edits, session controls, role visibility and provider fallback',
  );
} finally {
  await browser.close();
}
