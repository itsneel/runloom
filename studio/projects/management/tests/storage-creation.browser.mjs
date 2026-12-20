// Exercise the actual Studio shell with synthetic runtime settings and team data.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
try {
  for (const role of ['admin', 'editor']) {
    const page = await browser.newPage();
    await page.route('**/api/**', (route) => {
      const path = new URL(route.request().url()).pathname;
      if (path.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
      if (path.endsWith('/storage-connections'))
        return route.fulfill({
          json: {
            items: [{ id: 'archive', name: 'Archive', provider: 'nfs', container: 'files' }],
          },
        });
      return route.fulfill({ json: { items: [] } });
    });
    await page.goto(
      new URL('/management/connections', process.env.RUNLOOM_UI_URL || 'http://localhost:44200')
        .href,
    );
    await page.waitForFunction(() =>
      window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
    );
    await page.evaluate((role) => {
      const { auth } = window.ng.getComponent(document.querySelector('app-root'));
      auth.bearer = async () => 'synthetic';
      auth.profile.set({
        user: { id: 'user', email: 'user@example.test' },
        organizations: [
          {
            id: 'org',
            name: 'Example',
            role: 'member',
            teams: [{ id: 'team', name: 'Team', role }],
          },
        ],
      });
      auth.organizationId.set('org');
      auth.teamId.set('team');
      auth.signedIn.set(true);
    }, role);
    const storage = page.locator('runloom-storage-connections');
    await storage.getByRole('rowheader', { name: /Archive/ }).waitFor();
    await storage.getByRole('heading', { name: 'Storage connections', level: 3 }).waitFor();
    const toolbar = page.locator('runloom-connections > section > header');
    await toolbar.getByRole('button', { name: 'Add connection', exact: true }).waitFor();
    const add = toolbar.getByRole('button', { name: 'Add storage connection', exact: true });
    assert.equal(await add.count(), Number(role === 'admin'));
    if (role === 'admin') {
      await add.click();
      await storage.getByRole('dialog', { name: 'Add storage connection' }).waitFor();
      await page.keyboard.press('Escape');
      await storage.getByRole('button', { name: 'Edit Archive' }).click();
      await storage.getByRole('dialog', { name: 'Edit storage connection' }).waitFor();
    }
    await page.close();
  }
  console.log(
    'PASS storage heading, toolbar placement, permissions and existing connection editing',
  );
} finally {
  await browser.close();
}
