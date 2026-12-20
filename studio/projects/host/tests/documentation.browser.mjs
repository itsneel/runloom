// Read-only verification of the deployed host and independent docs site.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const origin = process.env.RUNLOOM_UI_URL || 'http://localhost:4200';
const docs = process.env.RUNLOOM_DOCS_URL || 'http://localhost:4400';
assert(['localhost', '127.0.0.1'].includes(new URL(origin).hostname));
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
try {
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
  const page = await context.newPage();
  page.setDefaultTimeout(30000);
  await page.goto(origin + '/workflows');
  await page.locator('#username').fill(process.env.RUNLOOM_TEST_EMAIL || 'admin@runloom.test');
  await page.locator('#password').fill(process.env.RUNLOOM_TEST_PASSWORD || 'RunloomLocal!123');
  await page.locator('#kc-login').click();
  const resources = page.getByRole('button', { name: 'Resources', exact: true });
  await resources.waitFor();
  const original = page.url();
  for (const collapsed of [false, true]) {
    if (collapsed)
      await page.getByRole('button', { name: 'Collapse sidebar', exact: true }).click();
    const selected = page.getByRole('button', { name: 'Workflows', exact: true });
    const projects = page.getByRole('button', { name: 'Projects', exact: true });
    await projects.hover();
    assert.equal(await selected.getAttribute('aria-current'), 'page');

    const background = (el) => getComputedStyle(el).backgroundColor;
    assert.notEqual(await projects.evaluate(background), await selected.evaluate(background));
    assert.equal(await selected.evaluate((el) => getComputedStyle(el, '::before').content), 'none');
    if (collapsed) await page.getByRole('tooltip').filter({ hasText: 'Projects' }).waitFor();
    const appearance = page.getByRole('button', { name: /^Appearance/ });
    const before = await appearance.boundingBox();
    await resources.click();
    const review = page.getByRole('link', { name: 'Review dashboard', exact: true });
    assert.equal(await review.getAttribute('href'), '/review/');
    assert.equal(await review.getAttribute('target'), null);
    assert.deepEqual(await appearance.boundingBox(), before);
    await page.keyboard.press('Escape');
    for (const [label, path] of [
      ['Documentation', '/'],
      ['Consumer API docs', '/api/consumer'],
    ]) {
      await resources.click();
      const opened = context.waitForEvent('page');
      await page.getByRole('link', { name: label, exact: true }).click();
      const documentation = await opened;
      await documentation.waitForURL((url) => url.origin === docs && url.pathname === path);
      await documentation.getByRole('heading', { level: 1 }).waitFor();
      if (path === '/api/consumer')
        await documentation
          .getByRole('heading', { name: 'Consumer API', level: 1, exact: true })
          .waitFor();
      assert.equal(await documentation.evaluate(() => window.opener), null);
      assert.equal(page.url(), original, 'the Studio page must not navigate');
      await documentation.close();
    }
  }
  console.log(
    'PASS: Resources opens above Appearance and open protected new tabs in expanded/collapsed layouts; Studio remains unchanged.',
  );
} finally {
  await browser.close();
}
