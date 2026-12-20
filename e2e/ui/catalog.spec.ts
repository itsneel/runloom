import { management, openArea } from './management';
import { test, expect, type Page, type Locator } from '@playwright/test';
import { appendFileSync } from 'node:fs';
import { randomUUID } from 'node:crypto';
import { catalog } from './catalog.mjs';
import { node, draft } from '../api/nodes.mjs';
import { button, login, post, watchLeases, captureFailure } from './fixtures';
type Row = (typeof catalog)[number];

const config = (p: Page) => p.getByRole('dialog', { name: 'Node configuration' });

const name = (d: Locator) => d.getByRole('textbox', { name: 'Node name', exact: true });

const nodeId = (d: Locator) => d.getByRole('textbox', { name: 'Node ID used by callbacks' });

const keep = (p: Page) => p.getByRole('dialog', { name: 'Keep your edits?' });

async function discard(p: Page) {
  await button(p, 'Close node settings').click();
  await keep(p).getByRole('button', { name: 'Discard' }).click();
  await expect(config(p)).toBeHidden();
}

async function prepareBuilder(p: Page, type: string) {
  const id = process.env.E2E_RUN + '-ui-' + type + '-' + randomUUID().slice(0, 8);
  appendFileSync(process.env.E2E_LEDGER!, id + '\n', { mode: 0o600 });
  const step = { ...node(type), name: 'Fixture ' + type };
  if (type === 'subworkflow') {
    // Journal the parent first so a dependent child can be deleted on cleanup.
    const child = id + '-child';
    appendFileSync(process.env.E2E_LEDGER!, child + '\n', { mode: 0o600 });
    await post(p, 'definitions', {
      ...draft(node('activity')),
      kind: 'child',
      id: child,
      name: child,
    });
    Object.assign(step, { definition_id: child, version: 1 });
  }
  await post(p, 'definitions', { ...draft(step), name: id, id });
  await button(p, 'Refresh').click();
  await p.getByRole('searchbox', { name: 'Search workflows' }).fill(id);
  await button(p, 'Details for ' + id).click();
  await button(p, 'Edit workflow').click();
  await expect(button(p, 'Finish editing')).toBeVisible();
}

async function editor(p: Page, row: Row) {
  const { kind, label, value } = row;
  const type = row.section.slice(5);
  const title = 'Fixture ' + type;
  const target = button(p, 'Edit ' + title);
  const d = config(p);
  if (kind === 'Library' || kind === 'Insert') {
    await button(p, 'Add node').click();
    const search = p.getByPlaceholder('Search nodes…');
    const choice = p.getByRole('button', {
      name: type === 'wait' ? /^Wait Continue/ : new RegExp('^' + label + ' '),
    });
    if (kind === 'Library') {
      await search.fill('no_such_node_type');
      await expect(choice).toHaveCount(0);
      await search.fill(label.toLowerCase());
      await expect(choice).toBeVisible();
      await button(p, 'Close node library').click();
      await expect(search).toBeHidden();
    } else {
      await choice.click();
      await expect(d).toBeVisible();
      await expect(name(d)).not.toHaveValue('');
      await expect(nodeId(d)).not.toHaveValue('task');
      await expect(button(p, 'Close node settings')).toBeVisible();
    }
    return;
  }
  if (kind === 'Json') {
    await button(p, 'JSON').click();
    const json = p.getByRole('textbox', { name: 'Workflow JSON', exact: true });
    const step = JSON.parse(await json.inputValue()).steps[0];
    expect(step).toMatchObject({ type, id: 'task', name: title });
    await button(p, 'Close JSON editor').click();
    await expect(json).toBeHidden();
    return;
  }
  if (kind === 'Open') await target.click();
  else await target.press('Enter');
  await expect(d).toBeVisible();
  switch (kind) {
    case 'Open':
      await expect(name(d)).toHaveValue(title);
      await expect(nodeId(d)).toHaveValue('task');
      await expect(d.getByRole('button', { name: 'Save', exact: true })).toBeVisible();
      await button(p, 'Close node settings').click();
      break;
    case 'KeepEditing':
      await name(d).fill('Temporary label');
      await p.keyboard.press('Escape');
      await keep(p).getByRole('button', { name: 'Keep editing' }).click();
      await expect(name(d)).toHaveValue('Temporary label');
      await discard(p);
      await expect(target).toBeVisible();
      break;
    case 'DiscardId':
      await nodeId(d).fill('other-id');
      await discard(p);
      await target.press('Enter');
      await expect(nodeId(d)).toHaveValue('task');
      await button(p, 'Close node settings').click();
      break;
    case 'Rename':
      await name(d).fill('New ' + type);
      await d.getByRole('button', { name: 'Save', exact: true }).click();
      await expect(button(p, 'Edit New ' + type)).toBeVisible();
      await button(p, 'Undo').click();
      await expect(target).toBeVisible();
      break;
    case 'Workspace': {
      const original = await d.getByLabel('JavaScript code', { exact: true }).inputValue();
      await d.getByRole('button', { name: /Expand editor/ }).click();
      const workspace = p.getByRole('dialog', { name: 'Custom Code editor' });
      const source = workspace.getByLabel('JavaScript source', { exact: true });
      await expect(source).toContainText(original);
      await source.press('ControlOrMeta+a');
      await p.keyboard.insertText('return {result: 42};');
      await source.press('ControlOrMeta+Enter');
      await expect(workspace.getByText(/Passed ·/)).toBeVisible();
      await expect(
        workspace
          .locator('section')
          .filter({ has: p.getByRole('navigation', { name: 'Output actions' }) }),
      ).toContainText('42');
      await button(p, 'Close editor').click();
      const close = p.getByRole('dialog', { name: 'Close editor' });
      await close.getByRole('button', { name: 'Discard' }).click();
      await expect(workspace).toBeHidden();
      await expect(d.getByLabel('JavaScript code', { exact: true })).toHaveValue(original);
      await button(p, 'Close node settings').click();
      break;
    }
    case 'Change': {
      const field = d.getByLabel(label, { exact: true });
      const check = value === 'toggle';
      const initial = check ? await field.isChecked() : await field.inputValue();
      if (check) await field.setChecked(!initial);
      else await field.fill(value);
      await discard(p);
      await target.press('Enter');
      if (check) await expect(field).toBeChecked({ checked: Boolean(initial) });
      else await expect(field).toHaveValue(String(initial));
      await button(p, 'Close node settings').click();
      break;
    }
    default:
      throw Error('unknown builder case');
  }
  await expect(d).toBeHidden();
}

// One browser context per area. Tests either restore the initial UI or start from a fresh route.
// Playwright replaces the worker on failure. A failed-only rerun creates new fixtures.
for (const section of new Set(catalog.map((r) => r.section))) {
  test.describe(section, () => {
    test.describe.configure({ mode: 'default', timeout: 30000 });
    let page: Page, release: () => Promise<void>, restore: void | (() => Promise<void>);
    test.beforeAll(async ({ browser }) => {
      page = await browser.newPage({
        baseURL: 'http://localhost:4200',
        viewport: { width: 1560, height: 1000 },
      });
      page.setDefaultTimeout(5000);
      await login(page);
      release = watchLeases(page);
      if (section.startsWith('Node_'))
        await prepareBuilder(
          page,
          section.startsWith('Node_insert_') ? 'activity' : section.slice(5),
        );
      else restore = await openArea(page, section);
    });
    test.afterEach(async ({}, info) => {
      if (page) await captureFailure(page, info);
    });
    test.afterAll(async () => {
      try {
        try {
          await restore?.();
        } finally {
          await release?.();
        }
      } finally {
        await page?.close();
      }
    });
    for (const row of catalog.filter((r) => r.section === section)) {
      test(row.name, async () => {
        if (section.startsWith('Node_')) await editor(page, row);
        else await management(page, row);
      });
    }
  });
}
