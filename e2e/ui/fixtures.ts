import { setTimeout } from 'node:timers/promises';
import { test as base, expect, type Page, type TestInfo } from '@playwright/test';
import { appendFileSync } from 'node:fs';
const teamName = process.env.E2E_TEAM_NAME!;

export const button = (p: Page, name: string) => p.getByRole('button', { name, exact: true });

const switcher = (p: Page) => button(p, 'Switch organization or team');
export const test = base.extend<{ app: Page }>({
  app: async ({ page }, use, info) => {
    await login(page);
    const release = watchLeases(page);
    try {
      await use(page);
      await captureFailure(page, info);
    } finally {
      await release();
    }
  },
});

export async function post(page: Page, route: string, data: unknown) {
  const send = () =>
    page.request.post('/api/v1/studio/' + route, {
      headers: {
        Authorization: process.env.E2E_AUTH!,
        'X-Runloom-Team': process.env.E2E_TEAM!,
      },
      data,
      maxRedirects: 0,
    });
  let res = await send();
  // Parallel workers can contend on the same team catalog. Only retry idempotent
  // setup for this run's synthetic definitions. Never replay a run start.
  const prefix = process.env.E2E_RUN + '-ui-';
  const seedDraft =
    route === 'definitions' &&
    typeof data === 'object' &&
    data &&
    'id' in data &&
    typeof data.id === 'string' &&
    data.id.startsWith(prefix);
  const [resource, id, action, extra] = route.split('/');
  const versionSetup =
    resource === 'definitions' &&
    id?.startsWith(prefix) &&
    (action === 'publish' || action === 'retire') &&
    extra === undefined;
  if (seedDraft || versionSetup) {
    for (const delay of [150, 400, 1000]) {
      if (res.status() !== 409) break;
      await setTimeout(delay);
      res = await send();
    }
  }
  expect(res.ok(), 'Fixture HTTP ' + res.status()).toBe(true);
  return res.status() === 204 ? undefined : res.json();
}

export async function seed(page: Page, slug: string) {
  const id = process.env.E2E_RUN + '-ui-' + slug;
  appendFileSync(process.env.E2E_LEDGER!, id + '\n', { mode: 0o600 });
  await post(page, 'definitions', {
    schema_version: '1.0',
    id,
    name: id,
    version: 0,
    trigger: { type: 'manual' },
    input_schema: { type: 'object' },
    steps: [
      {
        id: 'echo',
        name: 'Echo sample',
        type: 'activity',
        activity: 'runloom.echo',
        with: { value: id },
      },
    ],
    output: '${steps.echo.output}',
  });
  return id;
}

export async function find(page: Page, slug: string) {
  const id = await seed(page, slug);
  await button(page, 'Refresh').click();
  await page.getByRole('searchbox', { name: 'Search workflows' }).fill(id);
  const details = button(page, 'Details for ' + id);
  await expect(details).toBeVisible();
  return { id, details };
}

export async function builder(page: Page, slug: string) {
  const { id, details } = await find(page, slug);
  await details.click();
  await expect(button(page, 'Edit Echo sample')).toBeVisible();
  return id;
}

export async function login(page: Page) {
  await page.goto('/workflows');
  await expect(page).toHaveURL(
    (url) =>
      url.origin === 'http://localhost:4200' && url.pathname.startsWith('/auth/realms/runloom/'),
  );
  await page.locator('#username').fill(process.env.E2E_USER!);
  await page.locator('#password').fill(process.env.E2E_PASSWORD!);
  await page.locator('#kc-login').click();
  await switcher(page).click();
  await page
    .getByRole('combobox', { name: 'Team', exact: true })
    .selectOption(process.env.E2E_TEAM!);
  await expect(switcher(page)).toContainText(teamName);
  await page.keyboard.press('Escape');
  await expect(button(page, 'Refresh')).toBeEnabled();
}

export function watchLeases(page: Page) {
  // Page teardown can race Studio's asynchronous unlock. Release only leases held by this journey.
  const leases = new Map<string, string>();
  page.on('request', (req) => {
    const url = new URL(req.url());
    const key = req.headers()['x-runloom-edit-token'];
    if (
      key &&
      req.method() === 'POST' &&
      url.origin === 'http://localhost:4200' &&
      url.pathname.startsWith('/api/v1/studio/definitions/' + process.env.E2E_RUN + '-ui-') &&
      url.pathname.endsWith('/edit-lock')
    )
      leases.set(url.pathname, key);
  });
  return async () => {
    if (!page.isClosed()) {
      for (const [path, key] of leases) {
        await page.request
          .delete(path, {
            headers: {
              Authorization: process.env.E2E_AUTH!,
              'X-Runloom-Team': process.env.E2E_TEAM!,
              'X-Runloom-Edit-Token': key,
            },
            maxRedirects: 0,
            timeout: 3000,
          })
          .catch(() => {});
      }
    }
  };
}

export async function captureFailure(page: Page, info: TestInfo) {
  if (
    info.status !== info.expectedStatus &&
    !page.isClosed() &&
    (
      await switcher(page)
        .textContent({ timeout: 1000 })
        .catch(() => '')
    )?.includes(teamName)
  ) {
    const path = info.outputPath('failure.png');
    await page
      .screenshot({
        path,
        timeout: 3000,
        mask: [page.locator('input,textarea,[contenteditable=true],pre,code')],
      })
      .then(() => info.attach('failure', { path, contentType: 'image/png' }))
      .catch(() => {});
  }
}
