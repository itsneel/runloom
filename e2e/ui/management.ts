import { track } from '../lifecycle.mjs';
import { setTimeout } from 'node:timers/promises';
import { expect, type Page, type Locator } from '@playwright/test';
import { button } from './fixtures';
import type { catalog } from './catalog.mjs';
type Row = (typeof catalog)[number];
type Scope = Page | Locator;

const field = (p: Scope, name: string) => p.getByLabel(name, { exact: true });

const check = (p: Scope, name: string) => p.getByRole('checkbox', { name, exact: true });

const box = (p: Scope, name: string) => p.getByRole('combobox', { name, exact: true });
const pages: Record<string, string> = {
  Database: 'Connections',
  Storage: 'Connections',
  Service: 'Service accounts',
  Hooks: 'Webhooks',
  Personal: 'MCP',
  History: 'Run history',
  Scheduler: 'Schedules',
  Environment: 'Secrets and variables',
};
const modalNames: Record<string, string> = {
  Database: 'Add connection',
  Storage: 'Add storage connection',
  Hooks: 'Add webhook',
  Environment: 'Add variable',
};

function headers() {
  return {
    Authorization: process.env.E2E_AUTH!,
    'X-Runloom-Team': process.env.E2E_TEAM!,
  };
}

export async function openArea(p: Page, section: string) {
  if (section === 'Review') {
    await p.goto('/review/');
    await box(p, 'Team').selectOption(process.env.E2E_TEAM!);
    await button(p, 'Team members').click();
    await expect(p.getByRole('heading', { name: 'Review team' })).toBeVisible();
    await p.getByRole('tab', { name: 'Add members' }).click();
    return;
  }
  await button(p, pages[section]).click();
  if (section === 'Environment') await p.getByRole('tab', { name: 'Variables' }).click();
  if (section === 'Scheduler') await button(p, 'New schedule').click();
  if (section === 'Personal') {
    const path = '/api/v1/studio/mcp/access/';
    const resp = await p.request.get(path + 'status', { headers: headers() });
    expect(resp.ok()).toBeTruthy();
    const { enabled } = await resp.json();
    if (!enabled) {
      const restored = track(process.env.E2E_RUN + '-ui-mcp', 'access', 'disabled');
      await button(p, 'Enable for me').click();
      await expect(check(p, 'Select all permissions')).toBeEnabled();
      return async () => {
        const r = await p.request.put(path + 'enabled', {
          headers: headers(),
          data: { enabled: false },
        });
        expect(r.ok()).toBeTruthy();
        restored();
      };
    }
  }
}

async function toggle(control: Locator) {
  const original = await control.isChecked();
  await control.setChecked(!original);
  await expect(control).toBeChecked({ checked: !original });
  await control.setChecked(original);
  await expect(control).toBeChecked({ checked: original });
}

async function bounds(p: Scope, label: string) {
  const [name, value] = label.split('_');
  const f = field(p, name);
  const old = await f.inputValue();
  await f.fill(value);
  const min = Number(await f.getAttribute('min')),
    max = Number(await f.getAttribute('max'));
  expect(min).toBe(1);
  const limits: Record<string, number> = {
    'Requests per minute': 10000,
    'Concurrent parent runs': 10000,
    'Total attempts': 30,
    'Timeout (seconds)': 60,
    'Window (hours)': 72,
    'Schedule minutes': 525600,
    Port: 65535,
  };
  expect(max).toBe(limits[name]);
  await expect(f).toHaveJSProperty('value', value);
  await expect(f).toHaveCount(1);
  expect(await f.evaluate((element: HTMLInputElement) => element.validity.valid)).toBe(
    +value >= 1 && +value <= limits[name],
  );
  await f.fill(old);
}

async function service(p: Page, { label, kind }: Row) {
  if (kind === 'Scope' && label === 'mcp:access') {
    const type = box(p, 'Account type');
    await type.selectOption('mcp');
    await expect(check(p, label)).toBeChecked();
    await expect(check(p, label)).toBeDisabled();
    await expect(check(p, 'runs:start')).toHaveCount(0);
    await type.selectOption('consumer');
    await expect(check(p, label)).toHaveCount(0);
    return;
  }
  if (kind === 'Scope') return toggle(check(p, label));
  if (kind === 'Bounds') return bounds(p, label);
  const access = box(p, 'Workflow access');
  const draft = check(p, 'Allow draft runs');
  const add = button(p, 'Add workflow grant');
  const remove = button(p, 'Remove grant');
  if (label === 'All') {
    await access.selectOption({ index: 1 });
    await expect(add).toBeHidden();
    await expect(p.getByText(/Includes every current and future/)).toBeVisible();
    await access.selectOption({ index: 0 });
    await expect(add).toBeVisible();
    return;
  }
  await add.click();
  if (label === 'Draft') {
    await draft.check();
    await expect(box(p, 'Main workflow')).toBeVisible();
    await draft.uncheck();
    await expect(box(p, 'Published main workflow')).toBeVisible();
  } else if (label === 'Restore') {
    await access.selectOption({ index: 1 });
    await expect(remove).toBeHidden();
    await access.selectOption({ index: 0 });
    // Switching back must restore the unsaved grant, without adding another.
    await expect(remove).toHaveCount(1);
    await expect(box(p, 'Published main workflow')).toBeVisible();
  } else {
    await add.click();
    await expect(remove).toHaveCount(2);
    await remove.last().click();
    await expect(remove).toHaveCount(1);
  }
  await remove.first().click();
  await expect(remove).toHaveCount(0);
}

async function permissions(p: Page, { label, kind }: Row) {
  const all = check(p, 'Select all permissions');
  await expect(all).toBeEnabled();
  await all.uncheck();
  const checked = p.locator('input[type="checkbox"]:checked');
  if (kind === 'Permission') {
    const permission = check(p, label);
    await permission.check();
    await expect(checked).toHaveCount(1);
    await expect(all).not.toBeChecked();
    await permission.uncheck();
  } else {
    await all.check();
    await expect(checked).toHaveCount(25);
    if (label === 'OneRemoved') {
      await check(p, 'workflows:publish').uncheck();
      await expect(all).not.toBeChecked();
      await expect(check(p, 'drafts:read')).toBeChecked();
      await all.check();
    }
    if (label === 'Clear') await expect(check(p, 'webhooks:replay')).toBeChecked();
    await all.uncheck();
  }
  await expect(checked).toHaveCount(0);
}

async function db(d: Locator, { kind, label }: Row) {
  const [provider, access] = label.split('_');
  const providers = box(d, 'Provider');
  if (kind === 'Port') return bounds(d, 'Port_' + label);
  if (kind === 'Slack') {
    await providers.selectOption('slack');
    if (label === 'Token')
      await expect(d.getByLabel(/^Bot token/)).toHaveAttribute('type', 'password');
    if (label === 'NoDatabase') await expect(field(d, 'Host')).toBeHidden();
    if (label === 'SwitchBack') {
      await providers.selectOption('postgres');
      await expect(field(d, 'Host')).toBeEditable();
      await expect(d.getByLabel(/^Bot token/)).toHaveCount(0);
    }
    return;
  }
  await providers.selectOption(provider);
  if (kind === 'Defaults') {
    await expect(field(d, 'Port')).toHaveValue(
      provider === 'mysql' ? '3306' : provider === 'mongodb' ? '27017' : '5432',
    );
    await expect(d.getByLabel(/^Password/)).toHaveAttribute('type', 'password');
  } else {
    await box(d, 'Permissions').selectOption(access);
    await expect(box(d, 'Permissions')).toHaveValue(access);
    await expect(field(d, 'Host')).toBeEditable();
  }
}

async function storage(d: Locator, { kind, label }: Row) {
  await box(d, 'Provider').selectOption(label);
  const identity = box(d, 'Authentication');
  const secret = box(d, 'Team secret');
  if (kind === 'Identity') {
    await identity.selectOption('workload_identity');
    await expect(secret).toHaveCount(0);
    await expect(d.getByText(/Uses the cloud identity/)).toBeVisible();
    await identity.selectOption('secret');
    await expect(secret).toBeVisible();
  } else if (kind === 'Form') {
    await expect(
      field(
        d,
        label === 'nfs' ? 'Mounted volume name' : label === 'azure' ? 'Container' : 'Bucket',
      ),
    ).toBeEditable();
    await expect(field(d, 'AWS region')).toHaveCount(label === 's3' ? 1 : 0);
    await expect(field(d, 'Storage account')).toHaveCount(label === 'azure' ? 1 : 0);
    await expect(identity).toHaveCount(label === 'nfs' ? 0 : 1);
  } else if (kind === 'Path') {
    await expect(field(d, 'Base path')).toHaveValue('/');
    await field(d, 'Base path').fill('incoming/receipts');
    await expect(d.getByText(/each workflow run gets its own folder/i)).toBeVisible();
  } else await toggle(check(d, 'Allow writes and deletes'));
}

async function hook(d: Locator, { kind, label }: Row) {
  if (kind === 'Option') {
    const [option, ...parts] = label.split('_');
    const value = parts.join('_');
    const select = box(d, option);
    // Wait for the previous modal values to be replaced by the new model.
    const defaults: Record<string, string> = {
      Method: 'none',
      Status: 'active',
      'Signed content': 'id_timestamp_body',
      'Signature encoding': 'hex',
    };
    await expect(select).toHaveValue(defaults[option]);
    await select.selectOption({ value });
    await expect(select).toHaveValue(value);
    if (option === 'Signed content') {
      const prefix =
        value === 'body' ? '' : value === 'timestamp_body' ? '1797465600.' : 'evt_123.1797465600.';
      await expect(d.locator('code').filter({ hasText: '{"amount":500}' }).first()).toHaveText(
        prefix + '{"amount":500}',
      );
    }
    if (option === 'Method') {
      await expect(box(d, 'Credential secret')).toHaveCount(
        ['none', 'custom'].includes(value) ? 0 : 1,
      );
      await expect(field(d, 'Token URL')).toHaveCount(value === 'oauth2' ? 1 : 0);
      if (value === 'basic') await expect(box(d, 'Username secret')).toBeVisible();
      if (value === 'api_key') await expect(field(d, 'Header name')).toBeVisible();
    }
    return;
  }
  if (kind === 'Headers') {
    const secret = label === 'Secret';
    await d
      .getByRole('button', {
        name: secret ? /Add secret header/ : /Add header/,
      })
      .click();
    const remove = d.getByRole('button', {
      name: secret ? 'Remove secret header 1' : 'Remove header 1',
    });
    await field(d, 'Key').fill('X-Sample');
    await remove.click();
    await expect(remove).toBeHidden();
    return;
  }
  if (label === 'Private') {
    await field(d, 'Destination URL').fill('https://example.com/inbox');
    await toggle(d.getByRole('checkbox', { name: /Allow private network/ }));
  } else if (label === 'Sign') {
    await check(d, 'Sign with HMAC-SHA256').uncheck();
    await expect(field(d, 'Signature header')).toHaveCount(0);
  } else {
    const details = d.getByText('Delivery and retries', { exact: true });
    if (!(await field(d, 'Total attempts').isVisible())) await details.click();
    if (kind === 'Bounds') await bounds(d, label);
    else await toggle(check(d, 'Retry HTTP 409'));
  }
}

async function history(p: Page, { kind, label }: Row) {
  const tag = kind === 'Tag';
  const select = box(p, kind === 'RunType' ? 'Run type' : kind);
  const key = tag ? 'tag_key' : kind === 'Status' ? 'status' : 'run_type';
  const value = field(p, 'Exact tag value');
  const applied = p.waitForResponse((r) => {
    const url = new URL(r.url());
    return url.pathname === '/api/v1/studio/runs' && url.searchParams.get(key) === label;
  });
  const [response] = await Promise.all([
    applied,
    (async () => {
      await select.selectOption(label);
      if (tag)
        await value.fill(
          label === 'definition_version' ? '1' : label === 'is_test' ? 'true' : 'test',
        );
    })(),
  ]);
  expect(response.ok()).toBeTruthy();
  await expect(select).toHaveValue(label);
  if (tag) await value.fill('');
  await select.selectOption('');
}

async function schedule(p: Page, { kind, label }: Row) {
  const freq = box(p, 'Schedule frequency');
  await freq.selectOption('interval');
  if (kind === 'Minutes') return bounds(p, 'Schedule minutes_' + label);
  if (kind === 'Toggle') return toggle(check(p, label));
  if (kind === 'Mode') {
    await freq.selectOption(label);
    for (const [mode, control] of [
      ['interval', 'Schedule minutes'],
      ['cron', 'Schedule cron'],
      ['once', 'Schedule date'],
    ]) {
      await expect(field(p, control)).toHaveCount(mode === label ? 1 : 0);
    }
  } else {
    const presets: Record<string, string> = {
      daily: '0 9 * * *',
      weekdays: '0 9 * * 1-5',
      monday: '0 9 * * 1',
      monthly: '0 9 1 * *',
    };
    await freq.selectOption('cron');
    await box(p, 'Calendar preset').selectOption(presets[label]);
    await expect(field(p, 'Schedule cron')).toHaveValue(presets[label]);
  }
}

async function review(p: Page, { label, kind }: Row) {
  if (kind === 'Role') {
    if (label === 'review_manager') {
      await expect(
        p.getByText(/Only Studio editors and admins can create groups or assign review managers/),
      ).toBeVisible();
      await expect(box(p, 'Review role')).toHaveCount(0);
      await expect(button(p, 'Add reviewer')).toBeDisabled();
      return;
    }
    const available = check(p, 'Available for automatic assignment');
    await expect(available).not.toBeChecked();
    await available.check();
    const capacity = p.getByRole('spinbutton', { name: 'Preferred active tasks' });
    await expect(capacity).toHaveValue('5');
    await capacity.fill('3');
    await field(p, 'Skills (optional)').fill('invoices, billing');
    await available.uncheck();
    await expect(capacity).toBeHidden();
    await expect(field(p, 'Skills (optional)')).toBeHidden();
  } else if (kind === 'Email') {
    const email = field(p, 'Verified sign-in email');
    await email.fill(label === 'empty' ? '' : label === 'invalid' ? 'broken' : 'demo@example.org');
    expect(await email.evaluate((e: HTMLInputElement) => e.validity.valid)).toBe(label === 'valid');
  } else {
    await p.locator('input[type=file]').setInputFiles({
      name: label === 'WrongExtension' ? 'sample.txt' : 'sample.csv',
      mimeType: 'text/csv',
      buffer: Buffer.from(
        label === 'Empty' ? '' : 'email,role,group\ntest@example.org,reviewer,finance',
      ),
    });
    if (label === 'CSV') {
      await expect(button(p, 'Preview import')).toBeEnabled();
    } else
      await expect(
        p.getByText(
          label === 'Empty' ? /CSV file is empty/ : /Choose a file with a .csv extension/,
        ),
      ).toBeVisible();
  }
}

async function variable(p: Page, d: Locator, { kind, label }: Row) {
  const id = (process.env.E2E_RUN + '_' + label).replaceAll('-', '_').toUpperCase();
  const saved: Record<string, unknown> = {
    Text: 'invoice',
    Array: [1, 2],
    Boolean: false,
    Number: 5,
    Object: { region: 'test' },
    Url: 'https://example.com',
    Unicode: '支付',
    Nested: { items: [{ id: 3 }] },
  };
  const bad: Record<string, string> = {
    Array: '[1',
    Object: '{"a"',
    TrailingComma: '[1,]',
    BareText: 'abc',
    BrokenString: '"test',
  };
  await field(d, 'Name').fill(id);
  const data = saved[label];
  const text = typeof data === 'string' && kind === 'Store';
  await box(d, 'Value format').selectOption(text ? 'text' : 'json');
  await field(d, 'Value').fill(
    kind === 'Invalid' ? bad[label] : text ? String(data) : JSON.stringify(data),
  );
  if (kind === 'Invalid') {
    await field(d, 'Value').blur();
    await expect(field(d, 'Value')).toHaveAttribute('data-field-error', /.+/);
    return;
  }
  const url = '/api/v1/studio/environment/' + id;
  const removed = track(id.toLowerCase().replaceAll('_', '-'), 'variable', id);
  const [response] = await Promise.all([
    p.waitForResponse((r) => r.request().method() === 'PUT' && new URL(r.url()).pathname === url),
    d.getByRole('button', { name: 'Save variable' }).click(),
  ]);
  expect(response.ok()).toBe(true);
  try {
    await expect(d).toBeHidden();
    await expect(p.getByRole('row').filter({ hasText: id })).toBeVisible();
    const result = await p.request.get('/api/v1/studio/environment', {
      headers: headers(),
    });
    expect((await result.json())[id]).toEqual(data);
  } finally {
    // The other browser worker can still be changing this team's drafts.
    // Retry only conflicts deleting this run's synthetic key, never the save.
    let deleted = await p.request.delete(url, { headers: headers() });
    for (const delay of [150, 400, 1000]) {
      if (deleted.status() !== 409) break;
      await setTimeout(delay);
      deleted = await p.request.delete(url, { headers: headers() });
    }
    expect(deleted.status(), 'Delete the test variable').toBe(200);
    removed();
  }
}

export async function management(p: Page, row: Row) {
  switch (row.section) {
    case 'Review':
      return review(p, row);
    case 'Scheduler':
      return schedule(p, row);
    case 'History':
      return history(p, row);
    case 'Service':
      return service(p, row);
    case 'Personal':
      return permissions(p, row);
  }
  await button(p, modalNames[row.section]).click();
  const d = p.getByRole('dialog');
  await expect(d).toBeVisible();
  if (row.section === 'Database') await db(d, row);
  else if (row.section === 'Storage') await storage(d, row);
  else if (row.section === 'Hooks') await hook(d, row);
  else if (row.section === 'Environment') await variable(p, d, row);
  else throw Error('Unknown section');
  if (await d.isVisible()) {
    await d
      .getByRole('button', {
        name: row.section === 'Database' ? 'Close' : 'Cancel',
        exact: true,
      })
      .click();
    const discard = button(p, 'Discard');
    await expect
      .poll(async () => (await discard.isVisible()) || (await d.count()) === 0)
      .toBe(true);
    if (await discard.isVisible()) await discard.click();
  }
  await expect(d).toBeHidden();
}
