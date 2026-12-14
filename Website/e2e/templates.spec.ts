import { test, expect } from '@playwright/test';
import { createHash } from 'node:crypto';
import { readFile } from 'node:fs/promises';

test('browse, filter and download a workflow', async ({ page }) => {
  const body = JSON.stringify({ format: 'runloom.workflow-release/v1', root: { id: 'invoice' } });
  const item = {
    name: 'Invoice review',
    description: 'Review an invoice',
    author: 'demo',
    category: 'ai',
    path: 'ai/invoice',
    sha256: createHash('sha256').update(body).digest('hex'),
  };
  await page.route('https://raw.githubusercontent.com/**', (route) => {
    const url = route.request().url();
    if (url.endsWith('/catalog.json'))
      return route.fulfill({
        json: [
          item,
          {
            ...item,
            name: 'Approvals',
            description: 'Review expenses',
            category: 'business',
            path: 'business/approval',
          },
        ],
      });
    if (url.endsWith('/workflow.json'))
      return route.fulfill({ body, contentType: 'application/json' });
    return route.fulfill({ status: 204 });
  });
  await page.goto('/?page=templates');
  await expect(page.locator('article').first()).toBeVisible({ timeout: 18000 });
  await page.getByRole('searchbox').fill('invoice');
  await expect(page.locator('article')).toHaveCount(1);
  await page.getByLabel('Category').selectOption('business');
  await expect(page.locator('article')).toHaveCount(0);
  await page.getByLabel('Category').selectOption('ai');
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
  ).toBeTruthy();
  const download = page.waitForEvent('download', { timeout: 10000 });
  await page.getByText('Download JSON').click();
  const result = await download;
  expect(await result.failure()).toBeNull();
  expect(await readFile(await result.path(), 'utf8')).toBe(body);
});
