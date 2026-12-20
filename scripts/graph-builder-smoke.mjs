// Isolated browser regression: synthetic session and mocked API, no real runs.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  ...(process.env.RUNLOOM_CHROME ? { executablePath: process.env.RUNLOOM_CHROME } : {}),
});
const page = await browser.newPage({ viewport: { width: 1600, height: 1000 } });
const errors = [];
page.on('console', (message) => {
  if (message.type() === 'error' && message.text().startsWith('ERROR')) errors.push(message.text());
});
page.on('pageerror', (error) => {
  errors.push(error.message);
  console.error(error.stack);
});
let saved = {
  schema_version: '1.0',
  id: 'graph-test',
  name: 'Graph test',
  kind: 'main',
  description: '',
  version: 0,
  trigger: { type: 'manual' },
  input_schema: { type: 'object' },
  steps: [
    { id: 'first', name: 'First action', type: 'activity', activity: 'runloom.echo', with: {} },
  ],
  output: null,
};
let saves = 0;
await page.route('**/api/**', (route) => {
  const path = new URL(route.request().url()).pathname,
    method = route.request().method();

  const reply = (json) => route.fulfill({ json });
  if (path === '/api/v1/auth/config') return route.fulfill({ status: 503, json: {} });
  if (path.endsWith('/health')) return reply({ temporal: true, database: true });
  if (path.endsWith('/edit-lock'))
    return reply({
      locked: method !== 'DELETE',
      owner: 'tester',
      owner_name: 'Tester',
      ttl_seconds: 90,
      writing: false,
    });
  if (path === '/api/v1/studio/projects') return reply([{ id: 'default', name: 'General' }]);
  if (path === '/api/v1/studio/definitions' && method === 'GET')
    return reply([
      { id: saved.id, name: saved.name, latest_version: 0, has_draft: true, project_id: 'default' },
    ]);
  if (path === '/api/v1/studio/definitions' && method === 'POST') {
    saved = route.request().postDataJSON();
    saves++;
    return reply(saved);
  }
  if (path === '/api/v1/studio/definitions/graph-test') return reply(saved);
  return reply([]);
});

const app = (expression) =>
  page.evaluate(
    (expression) =>
      new Function('app', `return (${expression})`)(
        window.ng.getComponent(document.querySelector('runloom-studio')),
      ),
    expression,
  );

async function add(type) {
  await page
    .locator('.picker-row')
    .filter({ has: page.locator('strong', { hasText: new RegExp(`^${type}$`) }) })
    .click();
}
try {
  await page.goto(process.env.RUNLOOM_UI_URL || 'http://localhost:4200');
  await page.waitForFunction(() =>
    window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready(),
  );
  await page.evaluate(() => {
    const auth = window.ng.getComponent(document.querySelector('app-root')).auth;
    auth.bearer = async () => 'synthetic-token';
    auth.profile.set({
      user: { id: 'tester', email: 'test@example.test', name: 'Tester' },
      organizations: [
        {
          id: 'org',
          name: 'Test org',
          role: 'owner',
          teams: [{ id: 'team', name: 'Test team', role: 'admin' }],
        },
      ],
    });
    auth.organizationId.set('org');
    auth.teamId.set('team');
    auth.signedIn.set(true);
  });
  await page.getByRole('button', { name: 'Details for Graph test', exact: true }).click();
  await page.getByRole('button', { name: 'Edit workflow', exact: true }).click();

  // Camera changes do not dirty the draft. Layout changes do, without rewiring.
  const graph = (expression) =>
    page.evaluate(
      (expression) =>
        new Function('graph', `return (${expression})`)(
          window.ng.getComponent(document.querySelector('runloom-workflow-graph')),
        ),
      expression,
    );
  await page.getByRole('button', { name: 'Reset zoom to 100%', exact: true }).click();
  await page.getByRole('button', { name: 'Zoom in', exact: true }).click();
  assert.equal(await graph('graph.zoom'), 1.1);
  await page.waitForFunction(
    () => document.querySelector('.zoom-value output').textContent === '110%',
  );
  assert.match(await page.locator('.graph-world').getAttribute('style'), /scale\(1.1\)/);
  const vp = await page.locator('.graph-viewport').boundingBox();
  const anchor = { x: vp.x + vp.width / 2, y: vp.y + vp.height / 2 };
  await page.mouse.move(anchor.x, anchor.y);
  await page.keyboard.down('Control');
  await page.mouse.wheel(0, -40);
  await page.keyboard.up('Control');
  await page.waitForFunction(
    () => window.ng.getComponent(document.querySelector('runloom-workflow-graph')).zoom > 1.1,
  );
  await page.getByRole('button', { name: 'Center canvas', exact: true }).click();
  const panBefore = await graph('graph.pan');
  await page.mouse.move(vp.x + 20, vp.y + 20);
  await page.mouse.down();
  await page.mouse.move(vp.x + 100, vp.y + 60, { steps: 8 });
  await page.mouse.up();
  const panAfter = await graph('graph.pan');
  await page.waitForFunction(
    (x) => document.querySelector('.graph-world').style.transform.includes(`${x}px`),
    panAfter.x,
  );
  assert(Math.abs(panAfter.x - panBefore.x - 80) < 1);
  assert((await page.locator('.graph-world').getAttribute('style')).includes(`${panAfter.x}px`));
  assert.equal(await app('app.hasUnsavedChanges'), false);
  await page.getByRole('button', { name: 'Center canvas', exact: true }).click();
  const beforeSteps = await app('app.definition.steps');
  const zoom = await graph('graph.zoom');
  const node = page.locator('[data-node-id="first"] .node-select');
  const box = await node.boundingBox();
  const geometryBefore = await page.locator('.connection').first().getAttribute('d');
  // Aborting a drag restores its position and must not create a draft edit.
  await page.mouse.move(box.x + 15, box.y + 75);
  await page.mouse.down();
  await page.mouse.move(box.x + 75, box.y + 25, { steps: 5 });
  await page.keyboard.press('Escape');
  await page.mouse.up();
  assert.equal(await app('app.definition.layout'), undefined);
  assert.equal(await graph('graph.scene.nodes.find(node => node.key === "first").x'), 300);
  assert.equal(await app('app.hasUnsavedChanges'), false);
  await page.mouse.move(box.x + 15, box.y + 75);
  await page.mouse.down();
  await page.mouse.move(box.x + 115, box.y + 15, { steps: 10 });
  await page.mouse.up();
  await page.waitForFunction(
    () => !!window.ng.getComponent(document.querySelector('runloom-studio')).definition.layout,
  );
  const positions = await app('app.definition.layout.positions');
  assert(Math.abs(positions.first.x - (300 + 100 / zoom)) < 2);
  assert(Math.abs(positions.first.y - -60 / zoom) < 2);
  assert.deepEqual(await app('app.definition.steps'), beforeSteps);
  await page.waitForFunction(
    (before) => document.querySelector('.connection').getAttribute('d') !== before,
    geometryBefore,
  );
  assert.equal(await app('app.hasUnsavedChanges'), true);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.waitForFunction(
    () => !window.ng.getComponent(document.querySelector('runloom-studio')).hasUnsavedChanges,
  );
  assert.deepEqual(saved.layout.positions, positions);
  await app("app.openDefinition('graph-test', true)");
  assert.deepEqual(await app('app.definition.layout.positions'), positions);
  await page.getByRole('button', { name: 'Edit workflow', exact: true }).click();
  await page.getByRole('button', { name: 'Auto arrange', exact: true }).click();
  assert.equal(await app('app.definition.layout'), undefined);
  assert.deepEqual(await app('app.definition.steps'), beforeSteps);
  await node.focus();
  await page.keyboard.press('Alt+ArrowRight');
  await page.waitForFunction(
    () =>
      window.ng.getComponent(document.querySelector('runloom-studio')).definition.layout?.positions
        .first.x === 310,
  );
  await page.getByRole('button', { name: 'Auto arrange', exact: true }).click();
  console.log(
    'PASS pointer zoom, background panning, free node placement, live connectors, unchanged execution order and persisted layout',
  );
  await page.getByRole('button', { name: 'Add node', exact: true }).click();
  await add('Parallel');
  await page.locator('.join-node').getByText('Join · wait for all paths').waitFor();
  assert.equal(await page.locator('.branch-editor > section').count(), 2);
  const forkID = await app('app.editor.selectedStep.id');
  await page.getByRole('textbox', { name: 'Parallel path 1 ID', exact: true }).fill('billing');
  await page.getByRole('textbox', { name: 'Parallel path 1 ID', exact: true }).press('Tab');
  await page
    .locator('.inspector')
    .getByRole('button', { name: 'Add parallel path', exact: true })
    .click();
  await page
    .locator('.inspector')
    .getByRole('button', { name: 'Add node to path', exact: true })
    .click();
  await add('Wait');
  const waitID = await app('app.editor.selectedStep.id');
  await page.getByRole('textbox', { name: 'Node name', exact: true }).fill('Third path wait');
  assert.equal(await app('app.definition.steps[1].branches[2].steps[0].name'), 'Third path wait');
  await page.getByRole('button', { name: 'Center canvas', exact: true }).click();
  await page
    .getByRole('button', { name: 'Move Third path wait to another path', exact: true })
    .click();
  await page.getByRole('button', { name: 'Move node to End of billing', exact: true }).click();
  assert.equal(await app('app.definition.steps[1].branches[0].steps.at(-1).id'), waitID);
  assert.equal(await app('app.definition.steps[1].branches[2].steps.length'), 0);
  await page.locator(`[data-node-id="${forkID}"] .node-select`).click();
  await page
    .locator('.branch-editor > section')
    .nth(2)
    .getByRole('button', { name: 'Remove path' })
    .click();
  await page.waitForFunction(
    () => document.querySelectorAll('.branch-editor > section').length === 2,
  );
  assert.equal(
    await page
      .locator('.branch-editor > section')
      .first()
      .getByRole('button', { name: 'Remove path' })
      .isDisabled(),
    true,
  );
  await page.getByRole('button', { name: 'Add node to billing', exact: true }).first().click();
  await add('Decision');
  const decisionID = await app('app.editor.selectedStep.id');
  await page.getByRole('textbox', { name: 'Condition comparison value', exact: true }).fill('42');
  await page
    .getByRole('combobox', { name: 'Condition comparison', exact: true })
    .selectOption('greater_than');
  await page
    .locator('.inspector')
    .getByRole('button', { name: 'Add node to No route', exact: true })
    .click();
  await add('Wait');
  assert.equal(
    await app(
      `app.definition.steps[1].branches[0].steps.find(step => step.id === '${decisionID}').if.right`,
    ),
    42,
  );
  assert.equal(
    await app(
      `app.definition.steps[1].branches[0].steps.find(step => step.id === '${decisionID}').else[0].type`,
    ),
    'wait',
  );
  // End is rejected inside any nested parallel path.
  await page.locator(`[data-node-id="${decisionID}"] .node-select`).click();
  await page
    .locator('.inspector')
    .getByRole('button', { name: 'Add node to No route', exact: true })
    .click();
  await add('End workflow');
  assert.equal(await app('app.editor.selectedStep.type'), 'condition');
  assert.match(await app('app.message'), /outside parallel/);
  await page.getByRole('button', { name: 'Close node library' }).click();
  // Duplicating a whole fork gives every descendant a distinct ID.
  await page
    .locator(`[data-node-id="${forkID}"]`)
    .getByRole('button', { name: 'Duplicate Run together', exact: true })
    .click();
  const ids = await page
    .locator('.workflow-node[data-node-id]')
    .evaluateAll((nodes) => nodes.map((node) => node.dataset.nodeId));
  assert.equal(new Set(ids).size, ids.length);
  assert.equal(await app('app.definition.steps.length'), 3);
  assert.equal(await app('app.hasUnsavedChanges'), true);
  await page.getByRole('button', { name: 'Reset zoom to 100%', exact: true }).click();
  await page.getByRole('button', { name: 'Zoom out', exact: true }).click();
  await page.locator('.canvas-controls output').getByText('90%').waitFor();
  await page.getByRole('button', { name: 'Center canvas', exact: true }).click();
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.waitForFunction(
    () => !window.ng.getComponent(document.querySelector('runloom-studio')).hasUnsavedChanges,
  );
  assert.equal(saves, 2);
  assert.equal(
    saved.steps[1].branches[0].steps.find((step) => step.id === decisionID).type,
    'condition',
  );
  await page.getByRole('button', { name: 'Finish editing', exact: true }).click();
  await page.waitForFunction(
    () => document.querySelector('.workflow-node .node-actions button')?.disabled,
  );
  assert.equal(
    await page
      .locator('.workflow-node')
      .first()
      .getByRole('button', { name: 'Duplicate First action' })
      .isDisabled(),
    true,
  );
  assert.equal(await page.locator('.join-node').count(), 4);
  const readonlyScene = await graph('graph.scene.nodes.map(({key,x,y}) => ({key,x,y}))');
  const readonlyNode = await page.locator('[data-node-id="first"] .node-select').boundingBox();
  await page.mouse.move(readonlyNode.x + 10, readonlyNode.y + 25);
  await page.mouse.down();
  await page.mouse.move(readonlyNode.x + 100, readonlyNode.y + 65, { steps: 5 });
  await page.mouse.up();
  assert.deepEqual(await graph('graph.scene.nodes.map(({key,x,y}) => ({key,x,y}))'), readonlyScene);
  assert.equal(await app('app.hasUnsavedChanges'), false);
  if (process.env.RUNLOOM_GRAPH_SCREENSHOT)
    await page.screenshot({ path: process.env.RUNLOOM_GRAPH_SCREENSHOT });
  assert.deepEqual(errors, []);
  console.log(
    'PASS graph forks/joins, branch editing, nested decisions, explicit execution-path moves, End guard, unique copies, zoom, save/reload and readonly controls',
  );
} catch (error) {
  if (process.env.RUNLOOM_GRAPH_SCREENSHOT)
    await page.screenshot({ path: process.env.RUNLOOM_GRAPH_SCREENSHOT });
  throw error;
} finally {
  await browser.close();
}
