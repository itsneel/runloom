import { track } from '../lifecycle.mjs';
import { expect } from '@playwright/test';
import { test, button, builder, find, post, seed } from './fixtures';

test('TeamSession', async ({ app: p }) => {
  await button(p, 'Projects').click();
  await expect(p.getByRole('searchbox', { name: 'Search projects' })).toBeVisible();
  await button(p, 'Workflows').click();
  await expect(p.getByRole('searchbox', { name: 'Search workflows' })).toBeVisible();
  await expect(button(p, 'Switch organization or team')).toContainText(process.env.E2E_TEAM_NAME!);
});
test('FilterWorkflows', async ({ app: p }) => {
  const { details, id } = await find(p, 'filter');
  const q = p.getByRole('searchbox', { name: 'Search workflows' });
  await q.fill(id + '-missing');
  await expect(details).toHaveCount(0);
  await q.fill(id);
  await expect(details).toBeVisible();
});
test('NodePicker', async ({ app: p }) => {
  await builder(p, 'picker');
  await button(p, 'Edit workflow').click();
  await button(p, 'Add node').click();
  await p.getByPlaceholder('Search nodes…').fill('External API');
  await expect(p.getByText('External API', { exact: true })).toBeVisible();
  await p.getByPlaceholder('Search nodes…').fill('Approval');
  await expect(p.getByText('External API', { exact: true })).toBeHidden();
  await expect(p.getByText('Approval', { exact: true })).toBeVisible();
  await p.keyboard.press('Escape');
  await button(p, 'Workflows').click();
});
test('EditNode', async ({ app: p }) => {
  await builder(p, 'edit');
  await button(p, 'Edit Echo sample').click();
  const dialog = p.getByRole('dialog', { name: 'Node configuration' });
  await dialog.getByLabel('Node name', { exact: true }).fill('Renamed echo');
  await dialog.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(button(p, 'Edit Renamed echo')).toBeVisible();
  await button(p, 'Undo').click();
  await expect(button(p, 'Edit Echo sample')).toBeVisible();
  await button(p, 'Redo').click();
  await expect(button(p, 'Edit Renamed echo')).toBeVisible();
  await button(p, 'Workflows').click();
});
test('CanvasControls', async ({ app: p }) => {
  await builder(p, 'zoom');
  await button(p, 'Zoom in').click();
  const reset = button(p, 'Reset zoom to 100%');
  await expect(reset).toContainText('110%');
  await reset.click();
  await expect(reset).toContainText('100%');
});
test('Shortcuts', async ({ app: p }) => {
  await builder(p, 'keys');
  await button(p, 'Keyboard shortcuts').click();
  const dialog = p.getByRole('dialog');
  await expect(dialog).toContainText('Undo');
  await p.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
});
test('PublishDraft', async ({ app: p }) => {
  const id = await builder(p, 'publish');
  await button(p, 'Edit workflow').click();
  await button(p, 'Publish').click();
  const modal = p.getByRole('dialog', { name: 'Publish workflow' });
  await expect(modal.getByLabel('Commit message')).toHaveValue('Publish ' + id);
  const [published] = await Promise.all([
    p.waitForResponse(
      (r) => r.url().endsWith('/definitions/' + id + '/publish') && r.request().method() === 'POST',
    ),
    modal.getByRole('button', { name: 'Publish', exact: true }).click(),
  ]);
  expect(published.ok()).toBe(true);
  await expect(modal).toBeHidden();
  await expect(button(p, 'Published v1 · History')).toBeVisible();
  await button(p, 'Finish editing').click();
  await expect(button(p, 'Edit workflow')).toBeVisible();
  await button(p, 'Workflows').click();
});
test('RunDetails', async ({ app: p }) => {
  const id = await seed(p, 'history');
  await post(p, 'definitions/' + id + '/publish', {});
  const { workflow_id } = await post(p, 'runs', {
    definition_id: id,
    input: {},
  });
  track(id, 'run', workflow_id);
  await button(p, 'Run history').click();
  await button(p, 'Open run ' + workflow_id).click();
  await expect(p.getByRole('heading', { name: 'Run details' })).toBeVisible();
  await expect(p).toHaveURL((url) =>
    url.pathname.endsWith('/runs/' + encodeURIComponent(workflow_id)),
  );
  await button(p, 'Close details').click();
  await expect(p).toHaveURL(/\/runs$/);
});
test('WebhookDialog', async ({ app: p }) => {
  await button(p, 'Webhooks').click();
  await button(p, 'Add webhook').click();
  const modal = p.getByRole('dialog', { name: 'New webhook' });
  await expect(modal.getByRole('button', { name: 'Save' })).toBeDisabled();
  await modal.getByLabel('Name', { exact: true }).fill('Local fixture');
  await modal
    .getByRole('textbox', { name: 'Destination URL', exact: true })
    .fill('https://example.com/e2e');
  await expect(modal.getByRole('button', { name: 'Save' })).toBeEnabled();
  await modal.getByRole('button', { name: 'Cancel' }).click();
  await expect(modal).toBeHidden();
});
test('ConnectionTypes', async ({ app: p }) => {
  await button(p, 'Connections').click();
  for (const title of [/^Databases/, /^Other connectors/, /^Storage connections/])
    await expect(p.getByRole('heading', { name: title })).toBeVisible();
  await button(p, 'Add storage connection').click();
  await expect(p.getByRole('dialog')).toContainText('Base path');
  await p.keyboard.press('Escape');
  await expect(p.getByRole('dialog')).toBeHidden();
});
test('VariablesTab', async ({ app: p }) => {
  await button(p, 'Secrets and variables').click();
  await p.getByRole('tab', { name: 'Variables' }).click();
  await expect(button(p, 'Add variable')).toBeVisible();
  await expect(button(p, 'Add secret')).toBeHidden();
  await p.getByRole('tab', { name: 'Secrets' }).click();
  await expect(button(p, 'Add secret')).toBeVisible();
});
test('ServiceAccountForm', async ({ app: p }) => {
  await button(p, 'Service accounts').click();
  await button(p, 'Create credentials').click();
  await expect(p.getByRole('textbox', { name: 'Service account name' })).toBeFocused();
  await expect(p.getByRole('textbox', { name: 'Service account name' })).toHaveValue('');
});
test('ProjectDialog', async ({ app: p }) => {
  await button(p, 'Projects').click();
  await button(p, 'New project').click();
  const dialog = p.getByRole('dialog', { name: 'New project' });
  await dialog.getByLabel('Project name').fill(process.env.E2E_RUN!);
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog).toBeHidden();
  await expect(p.getByText(process.env.E2E_RUN!, { exact: true })).toHaveCount(0);
});
test('PersonalAccess', async ({ app: p }) => {
  await button(p, 'MCP').click();
  await expect(p.getByRole('checkbox', { name: 'Select all permissions' })).toBeVisible();
  await button(p, 'Audit activity').click();
  await expect(p.getByLabel('Search activity')).toBeVisible();
  await button(p, 'My connections').click();
  await expect(button(p, 'Create connection')).toBeDisabled();
});
test('ReviewTeam', async ({ app: p }) => {
  await p.goto('/review/');
  const team = p.getByRole('combobox', { name: 'Team', exact: true });
  await team.selectOption(process.env.E2E_TEAM!);
  await expect(team).toHaveValue(process.env.E2E_TEAM!);
  await button(p, 'Team members').click();
  await expect(p.getByRole('heading', { name: 'Review team' })).toBeVisible();
  await p.getByRole('tab', { name: 'Groups' }).click();
  await expect(p.getByRole('heading', { name: /^Groups/ })).toBeVisible();
  await p.getByRole('tab', { name: 'Add members' }).click();
  await expect(p.getByRole('textbox', { name: 'Verified sign-in email' })).toHaveValue('');
  await expect(p.getByRole('group', { name: 'Review groups' })).toBeVisible();
  await expect(button(p, 'Choose a CSV file')).toBeVisible();
  await expect(button(p, 'Preview import')).toBeDisabled();
  await button(p, 'Tasks').click();
  await expect(p.getByRole('heading', { name: 'Tasks', exact: true })).toBeVisible();
  await expect(team).toHaveValue(process.env.E2E_TEAM!);
});

test('StudioAssets', async ({ app: p }) => {
  const responses = new Map<string, number>();
  p.on('response', (res) => responses.set(new URL(res.url()).pathname, res.status()));
  await p.reload();
  const list = p.getByRole('searchbox', { name: 'Search workflows' });
  await expect(list).toBeVisible();
  await button(p, 'Connections').click();
  await expect(button(p, 'Add storage connection')).toBeVisible();
  await button(p, 'Workflows').click();
  await expect(list).toBeVisible();
  for (const path of [
    '/theme-init.js',
    '/federation.manifest.json',
    '/remotes/workflows/remoteEntry.json',
    '/remotes/management/remoteEntry.json',
  ]) {
    expect([200, 304], path).toContain(responses.get(path));
  }
});

test('SpotlightNode', async ({ app: p }) => {
  const id = await seed(p, 'spot-node');
  await p.keyboard.press('ControlOrMeta+k');
  const panel = p.getByRole('dialog', { name: 'Spotlight' });
  const query = panel.getByRole('combobox', { name: 'Search this team' });
  await query.fill('type:node ' + id);
  const hit = panel.getByRole('option', { name: /Echo sample/ });
  await expect(hit).toContainText(id);
  await query.press('ArrowDown');
  await query.press('Space');
  await expect(panel.getByRole('article')).toContainText('Echo sample');
  await query.press('Escape');
  await expect(panel.getByRole('article')).toBeHidden();
  await query.press('Enter');
  await expect(p).toHaveURL(
    (url) =>
      url.pathname === '/workflows/definitions/' + id && url.searchParams.get('node') === 'echo',
  );
  await expect(p.locator('[data-node-id="echo"].spotlight-target')).toBeVisible();
  await expect(button(p, 'Edit Echo sample')).toBeVisible();
});

test('SpotlightRun', async ({ app: p }) => {
  const id = await seed(p, 'spot-run');
  await post(p, 'definitions/' + id + '/publish', {});
  const { workflow_id } = await post(p, 'runs', { definition_id: id, input: {} });
  track(id, 'run', workflow_id);
  await button(p, 'Spotlight').click();
  const panel = p.getByRole('dialog', { name: 'Spotlight' });
  const input = panel.getByRole('combobox', { name: 'Search this team' });
  await input.fill('type:run ' + workflow_id);
  await panel.getByRole('option').filter({ hasText: workflow_id }).click();
  await expect(p.getByRole('heading', { name: 'Run details' })).toBeVisible();
  await expect(p).toHaveURL((url) =>
    url.pathname.endsWith('/runs/' + encodeURIComponent(workflow_id)),
  );
  await button(p, 'Close details').click();
  await expect(p).toHaveURL(
    (url) =>
      url.pathname === '/management/runs' &&
      url.searchParams.get('history_team') === process.env.E2E_TEAM,
  );
  await expect(button(p, 'Close details')).toBeHidden();
  await p.keyboard.press('ControlOrMeta+Shift+k');
  await expect(p.locator('#assistant-panel')).toBeVisible();
  await expect(panel).toBeHidden();
  await p.keyboard.press('Escape');
  await expect(p.locator('#assistant-panel')).toBeHidden();
});

test('RetiredReadOnly', async ({ app: p }) => {
  const id = await seed(p, 'readonly');
  const path = 'definitions/' + id;
  await post(p, path + '/publish', {});
  await post(p, path + '/retire', {
    through_version: 1,
    confirmation: 'retire/' + id,
    reason: 'Verify retired workflow access',
  });
  await button(p, 'Spotlight').click();
  const panel = p.getByRole('dialog', { name: 'Spotlight' });
  await panel.getByRole('combobox', { name: 'Search this team' }).fill('type:workflow ' + id);
  await panel.getByRole('option').filter({ hasText: id }).click();
  await expect(
    p.getByText('Permanently retired · Read-only', { exact: true }).first(),
  ).toBeVisible();
  await expect(button(p, 'Edit workflow')).toHaveCount(0);
  await expect(button(p, 'Test workflow')).toBeDisabled();
  await expect(button(p, 'Publish')).toHaveCount(0);
});

test('ManagementOperations', async ({ app: p }) => {
  await button(p, 'Operations').click();
  await expect(p).toHaveURL(/\/operations$/);
  const area = p.locator('runloom-management');
  await expect(area.getByRole('heading', { name: 'Operations' })).toBeVisible();
  const tabs = area.getByRole('navigation', { name: 'Operations' });
  const history = tabs.getByRole('button', { name: 'Recovery history' });
  await history.click();
  await expect(history).toHaveAttribute('aria-pressed', 'true');
  await tabs.getByRole('button', { name: 'Failures' }).click();
  await expect(history).toHaveAttribute('aria-pressed', 'false');
  await expect(area.getByRole('searchbox')).toBeVisible();
});

test('CanvasAnnotations', async ({ app: p }) => {
  await builder(p, 'annotations');
  await button(p, 'Edit workflow').click();
  await button(p, 'Note').click();
  const note = p.getByRole('dialog', { name: 'Add note' });
  await note.getByLabel('Title').fill('Test data');
  await note.getByRole('combobox').selectOption('echo');
  await note.getByRole('button', { name: 'Add note' }).click();
  const pin = p.getByRole('img', { name: 'Pinned to echo' });
  await expect(pin).toBeVisible();
  await button(p, 'Hide annotations').click();
  await expect(pin).toBeHidden();
  await button(p, 'Show annotations').click();
  await expect(pin).toBeVisible();
  await button(p, 'Section').click();
  const section = p.getByRole('dialog', { name: 'Add section' });
  await section.getByLabel('Section name').fill('Sample group');
  await section.getByRole('checkbox', { name: /Echo sample/ }).check();
  await section.getByRole('button', { name: 'Add section' }).click();
  await button(p, 'Collapse Sample group').click();
  await expect(button(p, 'Edit Echo sample')).toBeHidden();
  await button(p, 'Expand Sample group').click();
  await expect(button(p, 'Edit Echo sample')).toBeVisible();
});
