import assert from 'node:assert/strict';
import test from 'node:test';
import { loadTypeScript } from './helpers/load-typescript.mjs';

const feature = '../src/app/features/builder/';

const load = (name) => loadTypeScript(new URL(feature + name, import.meta.url));
const { WorkflowEditor } = load('state/workflow-editor.ts');
const { WorkflowEditLock } = load('state/workflow-edit-lock.ts');
const { WorkflowTestRun } = load('state/workflow-test-run.ts');
const { emptyDefinition } = load('model/workflow-defaults.ts');

const json = (value) => JSON.parse(JSON.stringify(value));

const deferred = () => {
  let resolve, reject;
  const promise = new Promise((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
};

function context(overrides = {}) {
  const notices = [];
  return {
    definition: emptyDefinition(),
    canEditWorkflow: true,
    canEdit: () => true,
    saving: false,
    projectBusy: false,
    documentGeneration: 0,
    destroyed: false,
    isNewWorkflow: true,
    builderOpen: true,
    definitions: [],
    publishedChildren: [],
    webhookUrl: '',
    changes: 0,
    notices,
    markChanged() {
      this.changes++;
    },
    restoreInspectorDefinition(definition) {
      this.definition = definition;
    },
    markForCheck() {},
    notify: (...args) => notices.push(args),
    handleError: (error) => notices.push([error.message, true]),
    errorText: (error) => error.message,
    confirm: async () => true,
    confirmDiscardChanges: async () => true,
    canSaveEditors: () => true,
    replaceDefinition(value) {
      this.definition = value;
      this.documentGeneration++;
    },
    openDefinition: async () => {},
    ...overrides,
  };
}

test('editor changes the authoritative draft, preserves selection and duplicate IDs', () => {
  const ctx = context(),
    editor = new WorkflowEditor(ctx);
  editor.openNodePicker();
  editor.addStep('parallel');
  const parallel = editor.selectedStep;
  assert.equal(ctx.definition.steps[0], parallel);
  editor.addParallelBranch(parallel);
  assert.equal(parallel.branches.length, 3);
  editor.openNodePicker(0, parallel.branches[2].steps);
  editor.addStep('activity');
  const original = editor.selectedStep;
  editor.duplicateStep(0, parallel.branches[2].steps);
  assert.notEqual(editor.selectedStep.id, original.id);
  assert.equal(editor.selectedSteps, parallel.branches[2].steps);
  editor.updateCanvasLayout({ [original.id]: { x: 100, y: 80 } });
  assert.equal(ctx.definition.layout.positions[original.id].x, 100);
  assert(ctx.changes >= 5);
});

test('graph guards reject cycles, End in parallel paths and nested AI decisions', () => {
  const ctx = context(),
    editor = new WorkflowEditor(ctx);
  editor.openNodePicker();
  editor.addStep('parallel');
  const parallel = ctx.definition.steps[0];
  editor.moveGraphNode({
    from: { steps: ctx.definition.steps, index: 0 },
    to: { steps: parallel.branches[0].steps, index: 0 },
  });
  assert.equal(ctx.definition.steps[0], parallel);
  assert.match(ctx.notices.at(-1)[0], /own branch/);
  editor.openNodePicker(parallel.branches[0].steps.length, parallel.branches[0].steps);
  editor.addStep('end');
  assert.match(ctx.notices.at(-1)[0], /Place End last/);
  editor.openNodePicker();
  editor.addStep('decision');
  const decision = editor.selectedStep;
  editor.openNodePicker(0, decision.branches[0].steps);
  editor.addStep('decision');
  assert.match(ctx.notices.at(-1)[0], /cannot be nested/);
  editor.openNodePicker();
  editor.addStep('end');
  editor.openNodePicker();
  editor.addStep('activity');
  assert.match(ctx.notices.at(-1)[0], /No nodes can follow End/);
});

test('invalid node/schema drafts survive until corrected or the node is removed', () => {
  const ctx = context(),
    editor = new WorkflowEditor(ctx);
  editor.openNodePicker();
  editor.addStep('http');
  const step = editor.selectedStep,
    original = json(step.http);
  editor.setHTTPData('{');
  assert.equal(editor.httpDataText(step), '{');
  assert.deepEqual(json(step.http), original);
  editor.setSchema(step, '[]');
  assert.equal(editor.schemaText(step), '[]');
  editor.setSchema(step, '{"type":"object"}');
  assert.equal(editor.schemaDrafts.size, 0);
  editor.setHTTPData('{"url":"https://example.test","method":"GET"}');
  assert.equal(editor.stepDataDrafts.size, 0);
  editor.setHTTPData('{');
  editor.removeStep(0);
  assert.equal(editor.stepDataDrafts.size, 0);
  assert.equal(editor.selectedStep, undefined);
});

test('a branch removal confirmation cannot delete a changed document', async () => {
  const wait = deferred(),
    ctx = context({ confirm: () => wait.promise }),
    editor = new WorkflowEditor(ctx);
  editor.openNodePicker();
  editor.addStep('parallel');
  const step = editor.selectedStep;
  editor.addParallelBranch(step);
  const removing = editor.removeBranch(step, 0);
  ctx.documentGeneration++;
  wait.resolve(true);
  await removing;
  assert.equal(step.branches.length, 3);
});

test('lease acquisition fences navigation and releases the abandoned token', async () => {
  const wait = deferred(),
    calls = [],
    ctx = context();
  const api = {
    setEditToken() {},
    editLock: async (...args) => {
      calls.push(args);
      return { locked: true, ttl_seconds: 60 };
    },
    getDefinition: () => wait.promise,
  };
  const lease = new WorkflowEditLock(api, ctx);
  const opening = lease.editWorkflow();
  await new Promise((resolve) => setImmediate(resolve));
  ctx.documentGeneration++;
  wait.resolve(emptyDefinition());
  await opening;
  assert.equal(lease.ownsEdit, false);
  assert.equal(lease.acquiringEdit, false);
  assert(calls.some(([, method]) => method === 'DELETE'));
});

test('reload transfers a live lease once, only to the same editor, team and path', () => {
  const storage = new Map();
  const location = { pathname: '/workflows/definitions/demo' };
  const navigation = { type: 'reload' };
  const { WorkflowEditLock } = loadTypeScript(
    new URL(feature + 'state/workflow-edit-lock.ts', import.meta.url),
    {
      globals: {
        location,
        URL,
        performance: { getEntriesByType: () => [navigation] },
        sessionStorage: {
          setItem: (key, value) => storage.set(key, value),
          getItem: (key) => storage.get(key),
          removeItem: (key) => storage.delete(key),
        },
      },
    },
  );
  const ctx = context({ isNewWorkflow: false, editorScope: () => 'alice/team' });
  const lease = new WorkflowEditLock({}, ctx);
  lease.editingId = ctx.definition.id = 'demo';
  lease.editingToken = crypto.randomUUID();
  lease.editUntil = Date.now() + 60000;
  lease.prepareReload();
  assert.equal(lease.takeReload().token, lease.editingToken);
  assert.equal(lease.takeReload(), undefined);
  for (const change of [
    { editorScope: () => 'bob/team' },
    { editorScope: () => 'alice/other' },
    { canEdit: () => false },
  ]) {
    lease.prepareReload();
    assert.equal(new WorkflowEditLock({}, { ...ctx, ...change }).takeReload(), undefined);
    assert.equal(storage.size, 0);
  }
  lease.prepareReload();
  navigation.type = 'navigate';
  navigation.name = 'https://studio.example/workflows/definitions/demo';
  assert.equal(lease.takeReload(), undefined);
  lease.prepareReload();
  navigation.name += '?state=fixture&code=fixture';
  assert.equal(lease.takeReload().token, lease.editingToken);
  navigation.type = 'reload';
  lease.prepareReload();
  location.pathname += '-other';
  assert.equal(lease.takeReload(), undefined);
  lease.editUntil = 0;
  lease.prepareReload();
  assert.equal(storage.size, 0);
});

test('reload waits for an in-flight autosave before loading the latest draft', async () => {
  const ctx = context({ isNewWorkflow: false }),
    calls = [],
    token = crypto.randomUUID();
  const api = {
    editLock: async (_, method, sent) => {
      assert.equal(sent, token);
      calls.push(method);
      return { locked: true, ttl_seconds: 90, writing: calls.length === 1 };
    },
    getDefinition: async () => {
      calls.push('draft');
      return { ...ctx.definition, name: 'Autosaved' };
    },
    setEditToken: (_, saved) => assert.equal(saved, token),
  };
  const lease = new WorkflowEditLock(api, ctx);
  await lease.editWorkflow(token);
  assert.deepEqual(calls, ['PUT', 'PUT', 'draft']);
  assert.equal(ctx.definition.name, 'Autosaved');
  assert.equal(lease.canEditWorkflow, true);
});

test('a rejected reload cannot take over or release an expired or replaced lock', async () => {
  const calls = [],
    ctx = context({ isNewWorkflow: false });
  const api = {
    editLock: async (_, method) => {
      calls.push(method);
      if (method === 'GET') return { locked: true, owner_name: 'Another editor' };
      throw { status: 423 };
    },
  };
  const lease = new WorkflowEditLock(api, ctx);
  assert.equal(await lease.editWorkflow(crypto.randomUUID()), undefined);
  await lease.refreshEditLock();
  assert.deepEqual(calls, ['PUT', 'GET']);
  assert.equal(lease.canEditWorkflow, false);
  assert.match(lease.editMessage, /Another editor/);
});

test('new draft collisions and lease renewal failures cannot enable saving', async () => {
  const ctx = context(),
    tokens = [];
  const api = {
    setEditToken: (...args) => tokens.push(args),
    editLock: async () => ({ locked: true, ttl_seconds: 600 }),
    getDefinition: async () => ctx.definition,
  };
  const lease = new WorkflowEditLock(api, ctx);
  assert.equal(await lease.ensureNewDraftLock(), false);
  assert.match(ctx.notices.at(-1)[0], /already exists/);
  assert.equal(tokens.length, 0);
  api.getDefinition = async () => {
    throw { status: 404 };
  };
  assert.equal(await lease.ensureNewDraftLock(), true);
  assert(lease.editUntil <= Date.now() + 60000, 'lease is conservatively capped');
  api.editLock = async () => {
    throw new Error('offline');
  };
  await lease.refreshEditLock();
  assert.equal(lease.canEditWorkflow, false);
  assert.equal(lease.editingInterrupted, true);
  assert.match(ctx.notices.at(-1)[0], /changes are kept/);
  await lease.releaseEditing();
});

test('testing uses a detached unpublished draft and ignores stale start responses', async () => {
  const wait = deferred(),
    ctx = context({ isNewWorkflow: false });
  ctx.definition.version = 8;
  let submitted;
  const run = new WorkflowTestRun(
    {
      testDraft: (definition, input) => {
        submitted = { definition, input };
        return wait.promise;
      },
    },
    ctx,
  );
  run.runInput = '{"name":"Avery"}';
  const starting = run.startRun();
  assert.equal(submitted.definition.version, 0);
  assert.equal(ctx.definition.version, 8);
  assert.notEqual(submitted.definition, ctx.definition);
  assert.equal(submitted.input.name, 'Avery');
  ctx.documentGeneration++;
  wait.resolve({ workflow_id: 'old' });
  await starting;
  assert.equal(run.run, undefined);
  assert.equal(run.startingTest, false);
});

test('run polling cannot overwrite a newer run; budget resume has no override payload', async () => {
  const wait = deferred(),
    ctx = context(),
    calls = [];
  const api = {
    runStatus: () => wait.promise,
    resume: async (...args) => calls.push(args),
  };
  const run = new WorkflowTestRun(api, ctx);
  run.run = { workflow_id: 'old' };
  const polling = run.pollRun();
  run.run = { workflow_id: 'new', state: { paused_step: { step_id: 'llm', budget: {} } } };
  wait.resolve({ workflow_id: 'old', temporal_status: 'completed' });
  await polling;
  assert.equal(run.run.workflow_id, 'new');
  run.resumePayload = '{"bypass":true}';
  run.pollRun = async () => {};
  await run.resume();
  assert.deepEqual(json(calls), [['new', 'llm', {}]]);
});

test('handler action paths accept inserted nodes and remain separate from the main sequence', () => {
  const ctx = context();
  ctx.definition.signal_handlers = [
    { id: 'on-change', signal_name: 'customer.updated', steps: [{ id: 'return', type: 'end' }] },
  ];
  const editor = new WorkflowEditor(ctx),
    path = ctx.definition.signal_handlers[0].steps;
  editor.openNodePicker(0, path);
  editor.addStep('wait');
  assert.equal(path.length, 2);
  assert.equal(path[0].type, 'wait');
  assert.equal(editor.selectedSteps, path);
  assert(!ctx.definition.steps.includes(path[0]));
});

test('handler event retries retain their id after a delivery failure and new successful sends get a new id', async () => {
  const calls = [],
    ctx = context();
  let fail = true;
  const run = new WorkflowTestRun(
    {
      async signal(...args) {
        calls.push(args);
        if (fail) throw new Error('Delivery interrupted');
      },
    },
    ctx,
  );
  run.pollRun = async () => {};
  run.run = { workflow_id: 'handler-run', temporal_status: 'running' };
  run.handlerPayloads['customer.updated'] = '{"value":1}';
  await run.sendHandlerSignal('customer.updated');
  assert.equal(calls.length, 1);
  fail = false;
  await run.sendHandlerSignal('customer.updated');
  assert.equal(calls[0][3], calls[1][3]);
  await run.sendHandlerSignal('customer.updated');
  assert.notEqual(calls[1][3], calls[2][3]);
  run.handlerPayloads['customer.updated'] = '{';
  await run.sendHandlerSignal('customer.updated');
  assert.equal(calls.length, 3);
  assert.equal(run.handlerSending.size, 0);
});

test('node modal preserves edits on close and discards only the current editing session', () => {
  const ctx = context(),
    editor = new WorkflowEditor(ctx);
  assert.equal(editor.inspectorOpen, false);
  ctx.definition.name = 'Earlier unsaved workflow change';
  ctx.definition.steps = [{ id: 'wait', type: 'wait', seconds: 1 }];
  editor.selectStep(0);
  assert.equal(editor.inspectorChanged, false);
  editor.selectedStep.seconds = 20;
  assert.equal(editor.inspectorChanged, true);
  editor.closeInspector();
  assert.equal(ctx.definition.steps[0].seconds, 20);
  editor.selectStep(0);
  editor.selectedStep.seconds = 30;
  editor.duplicateStep(0);
  assert.equal(editor.discardInspector(), true);
  assert.equal(ctx.definition.steps.length, 1);
  assert.equal(ctx.definition.steps[0].seconds, 20);
  assert.equal(ctx.definition.name, 'Earlier unsaved workflow change');
  assert.equal(editor.inspectorOpen, false);
});

test('node modal rollback restores nested unfinished fields and trigger schema', () => {
  const ctx = context(),
    editor = new WorkflowEditor(ctx);
  ctx.definition.steps = [
    {
      id: 'choice',
      type: 'condition',
      then: [{ id: 'api', type: 'http', http: { url: 'https://example.test', method: 'GET' } }],
      else: [],
    },
  ];
  const nested = ctx.definition.steps[0].then[0];
  editor.stepDataDrafts.set(nested, '{unfinished before opening');
  editor.schemaDrafts.set(ctx.definition, '{schema before opening');
  editor.selectStep(0, ctx.definition.steps[0].then);
  editor.stepDataDrafts.set(nested, '{new incomplete input');
  editor.schemaDrafts.set(nested, '{new incomplete schema');
  assert.equal(editor.inspectorChanged, true);
  assert.equal(editor.discardInspector(), true);
  const restored = ctx.definition.steps[0].then[0];
  assert.equal(editor.stepDataDrafts.get(restored), '{unfinished before opening');
  assert.equal(editor.schemaDrafts.get(ctx.definition), '{schema before opening');
  assert.equal(editor.schemaDrafts.has(restored), false);
  editor.selectTrigger();
  editor.setTriggerType('webhook');
  assert.equal(editor.discardInspector(), true);
  assert.equal(ctx.definition.trigger.type, 'manual');
});

test('stale or read-only node modal cannot discard into another editing session', () => {
  for (const change of [
    (ctx) => ctx.documentGeneration++,
    (ctx) => (ctx.canEditWorkflow = false),
    (ctx) => (ctx.saving = true),
  ]) {
    const ctx = context(),
      editor = new WorkflowEditor(ctx);
    editor.selectTrigger();
    ctx.definition.name = 'Keep this change';
    change(ctx);
    assert.equal(editor.discardInspector(), false);
    assert.equal(ctx.definition.name, 'Keep this change');
    editor.closeInspector();
    assert.equal(editor.inspectorOpen, false, 'read-only users can still close');
  }
});

test('labeled test fields validate and preserve typed values and extra JSON keys', () => {
  const ctx = context();
  ctx.definition.input_schema = {
    type: 'object',
    required: ['count'],
    properties: {
      count: { type: 'integer', minimum: 0 },
      active: { type: 'boolean' },
    },
  };
  const run = new WorkflowTestRun({}, ctx);
  run.runInput = '{"extra":"keep"}';
  const [count, active] = run.fields;
  assert.equal(run.invalidFields, true);
  run.updateField(count, '1.5');
  assert.equal(run.invalidFields, true);
  run.updateField(count, '0');
  run.updateField(active, 'false');
  assert.equal(run.invalidFields, false);
  assert.deepEqual(JSON.parse(run.runInput), { extra: 'keep', count: 0, active: false });
  run.updateField(active, '');
  run.toggleInputMode();
  assert.deepEqual(JSON.parse(run.runInput), { extra: 'keep', count: 0 });
  run.runInput = '{';
  assert.equal(run.inputObject, null);
  ctx.definition.input_schema.properties.items = { type: 'array' };
  assert.equal(run.fields.length, 0);
});

test('new File nodes pin the team default and allow a different connection', () => {
  const ctx = context({ defaultStorageID: 'uploads' });
  const editor = new WorkflowEditor(ctx);
  editor.openNodePicker();
  editor.addStep('file');
  const first = editor.selectedStep;
  assert.equal(first.file.connection_id, 'uploads');
  first.file.connection_id = 'archive';
  ctx.defaultStorageID = 'reports';
  editor.openNodePicker();
  editor.addStep('file');
  assert.equal(editor.selectedStep.file.connection_id, 'reports');
  assert.equal(first.file.connection_id, 'archive');
});

test('inserting between section members expands membership and read-only changes are ignored', () => {
  const ctx = context();
  ctx.definition.steps = [
    { id: 'first', type: 'wait' },
    { id: 'last', type: 'wait' },
  ];
  const group = { id: 'group', title: 'Checks', color: 'mint', members: ['first', 'last'] };
  ctx.definition.layout = { positions: {}, sections: [group] };
  const editor = new WorkflowEditor(ctx);
  editor.openNodePicker(1);
  editor.addStep('wait');
  assert.equal(ctx.definition.steps.length, 3);
  assert.ok(group.members.includes(ctx.definition.steps[1].id));
  ctx.canEditWorkflow = false;
  editor.updateAnnotations({ positions: {} });
  assert.equal(ctx.definition.layout.sections[0], group);
});
