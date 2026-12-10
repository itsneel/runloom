// Exercise the actual Studio shell with synthetic runtime settings and team data.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
try {
  for (const [setting, role, canAdd] of [
    [undefined, 'admin', false], [false, 'admin', false], [true, 'admin', true], [true, 'editor', false],
  ]) {
    const page = await browser.newPage();
    await page.route('**/documentation.json', route => route.fulfill({
      json: { url: 'https://docs.example.test', showAddStorageConnection: setting },
    }));
    await page.route('**/api/**', route => {
      const path = new URL(route.request().url()).pathname;
      if (path.endsWith('/auth/config')) return route.fulfill({ status: 503, json: {} });
      if (path.endsWith('/storage-connections')) return route.fulfill({
        json: { items: [{ id: 'archive', name: 'Archive', provider: 'nfs', container: 'files' }] },
      });
      return route.fulfill({ json: { items: [] } });
    });
    await page.goto(new URL('/management/connections', process.env.RUNLOOM_UI_URL || 'http://localhost:44200').href);
    await page.waitForFunction(() => window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready());
    await page.evaluate(role => {
      const { auth } = window.ng.getComponent(document.querySelector('app-root'));
      auth.bearer = async () => 'synthetic';
      auth.profile.set({ user: { id: 'user', email: 'user@example.test' }, organizations: [
        { id: 'org', name: 'Example', role: 'member', teams: [{ id: 'team', name: 'Team', role }] },
      ] });
      auth.organizationId.set('org');
      auth.teamId.set('team');
      auth.signedIn.set(true);
    }, role);
    const storage = page.locator('runloom-storage-connections');
    await storage.getByRole('rowheader', { name: /Archive/ }).waitFor();
    // Both settings come from the same response. Wait for it before checking absence.
    await page.waitForFunction(() => window.ng.getComponent(document.querySelector('runloom-storage-connections')).docsOrigin() === 'https://docs.example.test');
    const add = storage.getByRole('button', { name: 'Add storage connection', exact: true });
    assert.equal(await add.count(), Number(canAdd));
    if (canAdd) {
      await add.click();
      await storage.getByRole('dialog', { name: 'Add storage connection' }).waitFor();
    } else if (role === 'admin') {
      await storage.getByRole('button', { name: 'Edit Archive' }).click();
      await storage.getByRole('dialog', { name: 'Edit storage connection' }).waitFor();
    }
    await page.close();
  }
  console.log('PASS storage creation settings and existing connection editing');
} finally {
  await browser.close();
}
