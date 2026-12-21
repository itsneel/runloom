import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { loadTypeScript } from './helpers/load-typescript.mjs';

const deferred = () => {
  let resolve;
  const promise = new Promise((done) => {
    resolve = done;
  });
  return { promise, resolve };
};

function builder(overrides = {}, confirm = async () => true) {
  const api = {
    listDefinitions: async () => [],
    definitionHistory: async () => ({ commits: [] }),
    validate: async (definition) => ({ definition }),
    save: async (definition) => definition,
    ...overrides,
  };
  const auth = { canEdit: () => true };
  const core = {
    Component: () => (value) => value,
    ViewChild: () => () => {},
    Input: () => () => {},
    Output: () => () => {},
    HostListener: () => () => {},
    EventEmitter: class {},
    ChangeDetectorRef: 'detector',
    inject: (token) =>
      token === 'api'
        ? api
        : token === 'auth'
          ? auth
          : token === 'detector'
            ? { markForCheck() {} }
            : token === 'router'
              ? null
              : {},
  };
  const timers = new Map();
  const { App } = loadTypeScript(
    new URL('../src/app/features/builder/workflow-builder.component.ts', import.meta.url),
    {
      modules: {
        '@angular/core': core,
        '@angular/common': {},
        './services/debug-api': { DebugApi: 'debugApi' },
        '@angular/forms': {},
        '@angular/router': { Router: 'router' },
        '@runloom/studio-platform': {
          AuthService: 'auth',
          WorkspaceBridge: 'bridge',
          injectDialogs: () => ({ confirm }),
        },
        './state/team-storage': {
          injectOAuthChoices: () => () => [],
          injectTeamStorage: () => () => ({ items: [] }),
        },
        '../../core/api/workflow-api.service': { WorkflowApiService: 'api' },
      },
      globals: {
        Node: class {},
        document: { querySelector: () => null },
        setTimeout: (callback) => {
          const id = Symbol();
          timers.set(id, callback);
          return id;
        },
        clearTimeout: (id) => timers.delete(id),
      },
    },
  );
  const app = new App();
  app.publishDialog = { ask: async (initial) => initial };
  app.checks.confirm = async () => true;
  app.edit.ensureNewDraftLock = async () => true;
  return { app, api, timers };
}

test('a node click from preview opens the matching node in the latest draft after reserving once', async () => {
  const response = deferred(),
    requests = [];
  const { app } = builder({
    editLock: async (_, method) => {
      requests.push(method);
      return { locked: true, ttl_seconds: 60 };
    },
    setEditToken() {},
    getDefinition: () => response.promise,
  });
  const step = { id: 'target', name: 'Preview', type: 'wait', seconds: 3 };
  app.replaceDefinition({ ...app.definition, steps: [step] });
  app.definitions = [{ id: app.definition.id }];
  app.builderOpen = true;
  const location = { steps: app.definition.steps, index: 0 };
  const first = app.openNodeSettings(location);
  const second = app.openNodeSettings(location);
  const moved = { ...step, name: 'Latest' };
  response.resolve({
    ...app.definition,
    steps: [],
    signal_handlers: [
      {
        id: 'handler',
        steps: [
          {
            id: 'condition',
            type: 'condition',
            then: [moved],
          },
        ],
      },
    ],
  });
  await Promise.all([first, second]);
  assert.deepEqual(requests, ['POST']);
  assert.equal(app.edit.canEditWorkflow, true);
  assert.equal(app.editor.inspectorOpen, true);
  assert.equal(app.editor.selectedStep, moved);
});

test('node details remain readable for viewers and when another session holds the lease', async () => {
  for (const viewer of [true, false]) {
    const requests = [];
    const { app } = builder({
      editLock: async (_, method) => {
        requests.push(method);
        if (method === 'POST')
          throw { status: 423, error: { lock: { locked: true, owner_name: 'Sam' } } };
      },
    });
    app.builderOpen = true;
    app.definitions = [{ id: app.definition.id }];
    app.auth.canEdit = () => !viewer;
    await app.openNodeSettings();
    assert.equal(app.editor.inspectorOpen, true);
    assert.equal(app.edit.canEditWorkflow, false);
    assert.equal(requests.filter((method) => method === 'POST').length, viewer ? 0 : 1);
    if (!viewer) assert.match(app.edit.editMessage, /Sam/);
  }
});

test('File nodes in a signal handler require an extension before Studio saves or tests', () => {
  const { app } = builder();
  const file = { connection_id: 'archive', operation: 'list', path: '.' };
  app.replaceDefinition({
    ...app.definition,
    signal_handlers: [
      {
        name: 'incoming',
        steps: [{ id: 'list-files', type: 'file', file }],
      },
    ],
  });
  for (const extensions of [undefined, [], [' ']]) {
    file.allowed_extensions = extensions;
    assert.equal(app.canSaveEditors(), false);
    assert.match(app.message, /allowed extension.*list-files/);
  }
  file.allowed_extensions = ['.csv'];
  assert.equal(app.canSaveEditors(), true);
});

test('draft snapshots ignore publishing version and normalize empty condition paths', () => {
  const { app } = builder();
  const definition = { ...app.definition, steps: [{ id: 'condition', type: 'condition' }] };
  app.replaceDefinition(definition);
  definition.version = 5;
  definition.steps[0].then = [];
  definition.steps[0].else = [];
  assert.equal(app.hasUnsavedChanges, false);
  definition.name = 'Changed';
  assert.equal(app.hasUnsavedChanges, true);
});

test('project browsing is in the main content, not the shared navigation slot', () => {
  const template = readFileSync(
    new URL('../src/app/features/builder/workflow-builder.component.html', import.meta.url),
    'utf8',
  );
  const navigation = template.split('</ng-template>')[0];
  assert.doesNotMatch(navigation, /Workflows|new-workflow-button/);
  assert.doesNotMatch(navigation, /aria-label="Project folders"/);
  assert.match(template, /<runloom-projects-dashboard/);
  assert.match(template, /projectsView && !projectOpened/);
});

test('opening a project respects dirty and busy guards; dashboard reset returns to the directory', async () => {
  for (const allowed of [true, false]) {
    const { app } = builder({}, async () => allowed);
    app.projectsView = true;
    app.definition.name = 'Unsaved draft';
    await app.openProject('second');
    assert.equal(app.projectOpened, allowed);
    assert.equal(app.activeProjectId, allowed ? 'second' : 'default');
    if (allowed) {
      await app.showDashboard(false);
      assert.equal(app.projectOpened, true);
      await app.showDashboard();
      assert.equal(app.projectOpened, false);
    }
  }
  const { app } = builder();
  app.projectBusy = true;
  await app.openProject('second');
  assert.equal(app.projectOpened, false);
  assert.equal(app.activeProjectId, 'default');
});

test('hosted project and definition navigation uses canonical URLs without mutating the current editor', async () => {
  const { app } = builder();
  const paths = [];
  app.router = {
    navigateByUrl: async (path) => {
      paths.push(path);
      return false;
    },
  };
  const original = app.definition;
  await app.openProject('team/project');
  await app.openDefinition('invoice');
  await app.selectProject('default');
  assert.deepEqual(paths, [
    '/workflows/projects/team%2Fproject',
    '/workflows/definitions/invoice',
    '/workflows/projects/default',
  ]);
  assert.equal(app.definition, original);
  assert.equal(app.builderOpen, false);
  assert.equal(app.activeProjectId, 'default');
});

test('navigation is blocked during writes and edit acquisition even when the draft is clean', async () => {
  for (const state of ['projectBusy', 'saving', 'acquiringEdit']) {
    const { app } = builder();
    if (state === 'projectBusy') app.projectBusy = true;
    if (state === 'saving') app.versions.saving = true;
    if (state === 'acquiringEdit') app.edit.acquiringEdit = true;
    assert.equal(await app.confirmDiscardChanges(), false);
  }
});

test('dashboard returns whether dirty navigation succeeded and only releases accepted edits', async () => {
  for (const allowed of [true, false]) {
    let released = 0;
    const { app } = builder({}, async () => allowed);
    app.builderOpen = true;
    app.definition.name = 'Unsaved draft';
    app.edit.releaseEditing = async () => {
      released++;
    };
    assert.equal(await app.showDashboard(), allowed);
    assert.equal(app.builderOpen, !allowed);
    assert.equal(released, allowed ? 1 : 0);
    if (!allowed) assert.equal(app.definition.name, 'Unsaved draft');
  }
});

test('dashboard navigation is blocked during saves, edit acquisition and workflow opening', async () => {
  const { app } = builder();
  app.builderOpen = true;
  for (const [target, key, value] of [
    [app.versions, 'saving', true],
    [app.edit, 'acquiringEdit', true],
    [app, 'openingDefinitionId', 'loading'],
  ]) {
    const previous = target[key];
    target[key] = value;
    assert.equal(await app.showDashboard(), false);
    assert.equal(app.builderOpen, true);
    target[key] = previous;
  }
});

test('invalid drafts can be committed but cannot be published', async () => {
  let saves = 0,
    publishes = 0;
  const { app } = builder({
    save: async (definition) => {
      saves++;
      return definition;
    },
    validate: async () => {
      throw {
        status: 422,
        error: { detail: 'Missing input', issues: [{ node_id: 'node', message: 'Missing input' }] },
      };
    },
    publish: async () => {
      publishes++;
    },
  });
  app.definition.steps.push({ id: 'node', type: 'activity' });
  await app.versions.publish();
  assert.equal(saves, 1);
  assert.equal(publishes, 0);
  assert.equal(app.hasUnsavedChanges, false);
  assert.match(app.draftValidationError, /Missing input/);
  assert.match(app.nodeErrors.node, /Missing input/);
  assert.match(app.message, /publishing is blocked/);
});

test('save acknowledgements keep newer edits and do not publish them', async () => {
  const pending = deferred();
  let submitted,
    publishes = 0;
  const { app } = builder({
    save: (definition) => {
      submitted = definition;
      return pending.promise;
    },
    publish: async () => {
      publishes++;
    },
  });
  app.definition.name = 'Submitted';
  const publishing = app.versions.publish();
  await new Promise((resolve) => setImmediate(resolve));
  app.definition.name = 'Newer edits';
  pending.resolve(submitted);
  await publishing;
  assert.equal(app.definition.name, 'Newer edits');
  assert.equal(app.hasUnsavedChanges, true);
  assert.equal(app.versions.saving, false);
  assert.equal(publishes, 0);
  assert.match(app.message, /Newer edits are still unsaved/);
});

test('publish reviews the default once and stores the confirmed message', async () => {
  const review = deferred(),
    calls = [],
    prompts = [];
  const { app } = builder({
    publish: async (id, note) => {
      calls.push(note);
      return { ...app.definition, version: 1 };
    },
  });
  app.definition.name = 'Billing approval';
  app.publishDialog.ask = (initial) => {
    prompts.push(initial);
    return review.promise;
  };
  const publishing = app.versions.publish();
  await app.versions.publish();
  assert.deepEqual(prompts, ['Publish Billing approval']);
  assert.deepEqual(calls, []);
  review.resolve('Route invoices to finance');
  await publishing;
  assert.deepEqual(calls, ['Route invoices to finance']);
});

test('cancelling or switching workflows during publish review leaves the draft untouched', async () => {
  for (const cancelled of [true, false]) {
    const review = deferred();
    let writes = 0;
    const { app } = builder({
      save: async () => {
        writes++;
      },
      publish: async () => {
        writes++;
      },
    });
    app.versions.commitMessage = 'Reviewed approval rules';
    app.publishDialog.ask = (initial) => {
      assert.equal(initial, app.versions.commitMessage);
      return review.promise;
    };
    const pending = app.versions.publish();
    if (!cancelled) app.documentGeneration++;
    review.resolve(cancelled ? null : 'Publish old workflow');
    await pending;
    assert.equal(writes, 0);
  }
});

test('publishing updates version without making the draft dirty', async () => {
  const { app } = builder({ publish: async () => ({ ...app.definition, version: 4 }) });
  app.definition.name = 'Published';
  await app.versions.publish();
  assert.equal(app.definition.version, 4);
  assert.equal(app.hasUnsavedChanges, false);
  assert.equal(app.versions.commitMessage, 'Updated workflow');
  assert.match(app.message, /Version 4 is published/);
});

test('discard confirmation is invalidated by newer edits or document navigation', async () => {
  const pending = deferred();
  const { app } = builder({}, () => pending.promise);
  app.definition.name = 'Unsaved';
  const discarding = app.confirmDiscardChanges();
  app.definition.description = 'Newer edit';
  pending.resolve(true);
  assert.equal(await discarding, false);
  const next = deferred();
  app.dialogs.confirm = () => next.promise;
  const navigating = app.confirmDiscardChanges();
  app.documentGeneration++;
  next.resolve(true);
  assert.equal(await navigating, false);
});

test('unapplied JSON and invalid node fields block saving and remain dirty', async () => {
  let saves = 0;
  const { app } = builder({
    save: async (definition) => {
      saves++;
      return definition;
    },
  });
  app.openJson();
  app.jsonDraft = '{';
  assert.equal(await app.versions.save(), false);
  assert.equal(app.hasUnsavedChanges, true);
  app.jsonOpen = false;
  app.editor.openNodePicker();
  app.editor.addStep('activity');
  const step = app.editor.selectedStep;
  app.editor.setObjectField('with', '{');
  assert.equal(await app.versions.save(), false);
  assert.match(app.nodeErrors[step.id], /invalid JSON/);
  assert.equal(saves, 0);
  app.replaceDefinition({ ...app.definition, steps: [] });
  assert.equal(app.editor.stepDataDrafts.size, 0);
  assert.equal(app.editor.selectedStep, undefined);
});

test('validation responses cannot mark errors on a newer draft', async () => {
  const pending = deferred();
  const { app } = builder({ validate: () => pending.promise });
  const checking = app.checkDraftValidation(structuredClone(app.definition));
  app.definition.name = 'Newer draft';
  pending.resolve({ definition: app.definition });
  await checking;
  assert.equal(Object.keys(app.nodeErrors).length, 0);
  assert.equal(app.definition.name, 'Newer draft');
});

test('failed confirmed exit restores the unsaved-change warning', async () => {
  const { app } = builder();
  app.definition.name = 'Unsaved';
  await assert.rejects(
    app.withConfirmedExit(async () => {
      throw new Error('Logout failed');
    }),
  );
  let prevented = false;
  const event = {
    preventDefault: () => {
      prevented = true;
    },
    returnValue: undefined,
  };
  app.beforeUnload(event);
  assert.equal(prevented, true);
  assert.equal(event.returnValue, '');
});

test('Ctrl/Cmd+S suppresses HTML download and saves only an editable workflow outside dialogs', () => {
  const { app } = builder();
  let saves = 0,
    prevented = 0;
  app.versions.save = async () => {
    saves++;
    return true;
  };

  const event = (overrides = {}) => ({
    key: 's',
    ctrlKey: true,
    metaKey: false,
    shiftKey: false,
    altKey: false,
    repeat: false,
    isComposing: false,
    preventDefault: () => prevented++,
    ...overrides,
  });
  app.saveShortcut(event());
  assert.equal(saves, 0, 'dashboard does not save');
  assert.equal(prevented, 1);
  app.builderOpen = true;
  app.saveShortcut(event());
  app.saveShortcut(event({ ctrlKey: false, metaKey: true, key: 'S' }));
  assert.equal(saves, 2);
  for (const overrides of [{ repeat: true }, { isComposing: true }])
    app.saveShortcut(event(overrides));
  app.jsonOpen = true;
  app.saveShortcut(event());
  app.jsonOpen = false;
  app.definitions = [{ id: app.definition.id, latest_version: 0, has_draft: true }];
  app.saveShortcut(event());
  assert.equal(saves, 2, 'read-only workflow and modal do not save');
  const count = prevented;
  app.saveShortcut(event({ shiftKey: true }));
  app.saveShortcut(event({ altKey: true }));
  app.saveShortcut(event({ ctrlKey: false }));
  assert.equal(prevented, count, 'unrelated shortcuts remain native');
});

test('session undo/redo restores graph and layout without publishing and fences text/dialog/busy actions', () => {
  const { app } = builder();
  app.builderOpen = true;
  const baseline = app.definition.steps.length;
  app.definition.steps.push({ id: 'undo-node', type: 'wait', seconds: 2 });
  app.markChanged();
  app.editor.updateCanvasLayout({ 'undo-node': { x: 70, y: 90 } });
  app.restoreHistory();
  assert.equal(app.definition.layout, undefined);
  app.restoreHistory();
  assert.equal(app.definition.steps.length, baseline);
  app.restoreHistory(true);
  assert.equal(app.definition.steps.length, baseline + 1);
  let prevented = 0;
  const event = { key: 'z', ctrlKey: true, preventDefault: () => prevented++ };
  app.historyShortcut({ ...event, target: { tagName: 'TEXTAREA' } });
  assert.equal(app.definition.steps.length, baseline + 1);
  app.versions.saving = true;
  app.historyShortcut(event);
  assert.equal(prevented, 0);
  app.versions.saving = false;
  app.historyShortcut(event);
  assert.equal(prevented, 1);
  assert.equal(app.definition.steps.length, baseline);
  app.historyShortcut({ ...event, metaKey: true, ctrlKey: false, shiftKey: true });
  assert.equal(app.definition.steps.length, baseline + 1);
  app.replaceDefinition({ ...app.definition, id: 'another' });
  assert.equal(app.history.canUndo, false);
});

test('automatic saves commit with an autosave message, retain newer edits and never publish', async () => {
  const wait = deferred();
  let submitted,
    message,
    publishes = 0;
  const { app } = builder({
    save: (definition, text) => {
      submitted = definition;
      message = text;
      return wait.promise;
    },
    publish: async () => {
      publishes++;
    },
  });
  app.definition.name = 'Submitted';
  app.markChanged();
  const saving = app.versions.save(true);
  await new Promise((resolve) => setImmediate(resolve));
  app.definition.name = 'Newer';
  app.markChanged();
  wait.resolve(submitted);
  await saving;
  assert.equal(message, 'Autosave draft');
  assert.equal(app.definition.name, 'Newer');
  assert.equal(app.hasUnsavedChanges, true);
  assert.equal(app.versions.lastWriteSucceeded, true);
  assert.equal(publishes, 0);
});

test('autosave requires a first save and editing access, pauses invalid JSON and recovers failed writes', async () => {
  let writes = 0,
    offline = true;
  const { app } = builder({
    save: async (definition) => {
      writes++;
      if (offline) throw new Error('offline');
      return definition;
    },
  });
  app.builderOpen = true;
  app.definition.name = 'Changed';
  app.markChanged();
  await app.autosave.retry();
  assert.equal(writes, 0);
  app.definitions = [{ id: app.definition.id, latest_version: 0, has_draft: true }];
  await app.autosave.retry();
  assert.equal(writes, 0, 'read-only cannot autosave');
  app.edit.editingId = app.definition.id;
  app.edit.editingToken = 'owned';
  app.edit.editUntil = Date.now() + 60000;
  app.editor.schemaDrafts.set(app.definition, '{');
  await app.autosave.retry();
  assert.equal(writes, 0);
  app.editor.schemaDrafts.clear();
  await app.autosave.retry();
  assert.equal(writes, 1);
  assert.equal(app.definition.name, 'Changed');
  assert.equal(app.hasUnsavedChanges, true);
  assert.match(app.saveStatus, /Save failed/);
  offline = false;
  await app.autosave.retry();
  assert.equal(writes, 2);
  assert.equal(app.hasUnsavedChanges, false);
});

test('applied workflow JSON is one reversible change and invalid raw JSON is retained', async () => {
  const { app } = builder();
  app.builderOpen = true;
  const before = app.definition.name;
  app.openJson();
  app.jsonDraft = '{';
  await app.applyJson();
  assert.equal(app.jsonDraft, '{');
  assert.equal(app.history.canUndo, false);
  app.jsonDraft = JSON.stringify({
    ...app.definition,
    name: 'Broken',
    layout: { positions: {}, notes: [{}] },
  });
  await app.applyJson();
  assert.equal(app.definition.name, before);
  assert.equal(app.history.canUndo, false);
  app.jsonDraft = JSON.stringify({ ...app.definition, name: 'Imported' });
  await app.applyJson();
  assert.equal(app.definition.name, 'Imported');
  app.restoreHistory();
  assert.equal(app.definition.name, before);
  app.restoreHistory(true);
  assert.equal(app.definition.name, 'Imported');
});

test('a confirmed general-chat creation refreshes the dashboard without replacing the current document', async () => {
  const { app } = builder({
    listDefinitions: async () => [
      { id: 'workflow-new', name: 'Created', latest_version: 0, has_draft: true },
    ],
  });
  const original = app.definition;
  await app.refreshAuthoringDraft('workflow-new');
  assert.equal(app.definitions[0].id, 'workflow-new');
  assert.equal(app.definition, original);
  assert.equal(app.builderOpen, false);
});

test('Lumi accepts a clean owned editing lease and saves pending edits before context reads', async () => {
  let writes = 0;
  const { app } = builder({
    save: async (d) => {
      writes++;
      return d;
    },
  });
  app.builderOpen = true;
  app.definitions = [{ id: app.definition.id, has_draft: true, latest_version: 0 }];
  app.edit.editingId = app.definition.id;
  app.edit.editingToken = 'own-lease';
  app.edit.editUntil = Date.now() + 60000;
  assert.equal(app.assistantContext.canApply, true);
  app.definition.name = 'Pending canvas edit';
  app.markChanged();
  assert.equal(app.assistantContext.canApply, false);
  await app.prepareAuthoringDraft();
  assert.equal(writes, 1);
  assert.equal(app.hasUnsavedChanges, false);
  assert.equal(app.edit.editingToken, 'own-lease');
  assert.equal(app.assistantContext.canApply, true);
  app.jsonOpen = true;
  app.jsonDraft = '{';
  await assert.rejects(app.prepareAuthoringDraft());
  assert.equal(app.jsonDraft, '{');
  assert.equal(writes, 1);
  app.edit.editLost = true;
  assert.equal(app.assistantContext.canApply, false);
  await assert.rejects(app.prepareAuthoringDraft());
});

test('Lumi waits for an in-flight save and refuses a workflow switch during preparation', async () => {
  const { app, timers } = builder();
  app.builderOpen = true;
  app.definitions = [{ id: app.definition.id, has_draft: true, latest_version: 0 }];
  app.versions.saving = true;
  const pending = app.prepareAuthoringDraft();
  assert.equal(timers.size, 1);
  app.versions.saving = false;
  for (const [id, run] of [...timers]) {
    timers.delete(id);
    run();
  }
  await pending;
  app.versions.saving = true;
  const switched = app.prepareAuthoringDraft();
  app.documentGeneration++;
  app.versions.saving = false;
  for (const [id, run] of [...timers]) {
    timers.delete(id);
    run();
  }
  await assert.rejects(switched);
});

test('canvas shortcuts use enabled actions and ignore typing, repeats and modified keys', async () => {
  const { app } = builder();
  app.builderOpen = true;
  const clicked = [];
  let disabled = false;
  app.host = {
    nativeElement: {
      querySelector(selector) {
        return selector.startsWith('button')
          ? { disabled, click: () => clicked.push(selector) }
          : null;
      },
    },
  };
  app.changeDetector.detectChanges = () => {};

  const press = (key, options = {}) => app.canvasShortcut({ key, preventDefault() {}, ...options });
  for (const key of ['e', 'a', 't', 'h', 'b', 'w', 'j', '?']) await press(key);
  for (const options of [
    { target: { tagName: 'INPUT' } },
    { repeat: true },
    { ctrlKey: true },
    { shiftKey: true },
  ]) {
    await press('e', options);
  }
  disabled = true;
  await press('e');
  assert.deepEqual(
    clicked,
    ['E', 'A', 'T', 'H', 'B', 'W', 'J', '?'].map((key) => `button[aria-keyshortcuts="${key}"]`),
  );
});

test('keyboard publication requires confirmation for the same workflow', async () => {
  for (const decision of ['cancel', 'accept', 'changed']) {
    let publishes = 0;
    const { app } = builder({
      publish: async () => {
        publishes++;
        return { ...app.definition, version: 1 };
      },
    });
    app.publishDialog.ask = async (message) => {
      assert.ok(message.includes(app.definition.name));
      if (decision === 'changed') app.definition.name += ' edited';
      return decision === 'cancel' ? null : message;
    };
    app.builderOpen = true;
    let publishing;
    app.host = {
      nativeElement: {
        querySelector: () => ({
          click: () => {
            publishing = app.versions.publish();
          },
        }),
      },
    };
    await app.canvasShortcut({ key: 'P', shiftKey: true, preventDefault() {} });
    await publishing;
    assert.equal(publishes, decision === 'accept' ? 1 : 0);
  }
});

test('trying a public example opens a fresh unsaved draft and prefills test input without saving or running', async () => {
  const writes = [];
  const { app } = builder({
    save: async () => writes.push('save'),
    publish: async () => writes.push('publish'),
    startRun: async () => writes.push('run'),
  });
  app.activeProjectId = 'samples';
  const definition = {
    ...app.definition,
    id: 'from-library',
    name: 'Example',
    version: 5,
    steps: [{ id: 'wait', name: 'Wait', type: 'wait', seconds: 1 }],
  };
  await app.loadExample({ definition, input: { customer: 'Avery' } });
  assert.equal(app.builderOpen, true);
  assert.match(app.definition.id, /^example-/);
  assert.equal(app.definition.version, 0);
  assert.equal(app.workflowProjectId, 'samples');
  assert.deepEqual(JSON.parse(app.testRun.runInput), { customer: 'Avery' });
  assert.deepEqual(writes, []);
  assert.equal(definition.id, 'from-library');
});

test('reopening the same public release creates independent drafts', async () => {
  const { app } = builder();

  const sample = () => ({
    definition: {
      ...app.definition,
      id: 'sample',
      version: 1,
      steps: [{ id: 'wait', type: 'wait', seconds: 1 }],
    },
    input: { name: 'Avery' },
  });
  await app.loadExample(sample());
  const id = app.definition.id;
  app.definition.steps.length = 0;
  await app.loadExample(sample());
  assert.notEqual(app.definition.id, id);
  assert.equal(app.definition.steps.length, 1);
});

test('annotation edits use document history and survive positioning, renames and node deletion', () => {
  const { app } = builder();
  app.builderOpen = true;
  app.definition.steps.push({ id: 'annotated', type: 'wait', seconds: 3 });
  app.markChanged();
  app.editor.updateAnnotations({
    positions: {},
    notes: [
      {
        id: 'tip',
        title: 'Check',
        pin: 'annotated',
        position: { x: 0, y: -160 },
        width: 250,
        height: 128,
        color: 'amber',
      },
    ],
    sections: [{ id: 'group', title: 'Checks', color: 'blue', members: ['annotated'] }],
  });
  app.restoreHistory();
  assert.equal(app.definition.layout, undefined);
  app.restoreHistory(true);
  app.editor.updateCanvasLayout({ annotated: { x: 150, y: 400 } });
  assert.equal(app.definition.layout.notes[0].pin, 'annotated');
  const i = app.definition.steps.length - 1;
  app.editor.selectStep(i, app.definition.steps);
  app.editor.updateStep('renamed');
  assert.equal(app.definition.layout.notes[0].pin, 'renamed');
  assert.deepEqual([...app.definition.layout.sections[0].members], ['renamed']);
  app.editor.removeStep(i);
  assert.equal(app.definition.layout.sections.length, 0);
  assert.equal(app.definition.layout.notes[0].pin, undefined);
  assert.equal(app.definition.layout.notes[0].position.y, 240);
  app.restoreHistory();
  assert.equal(app.definition.layout.notes[0].pin, 'renamed');
});

test('publish is withheld when a saved report is refused or edits supersede the report', async () => {
  for (const refused of [true, false]) {
    const { app } = builder({
      publish: async () => assert.fail('published a stale or refused report'),
    });
    let reviewed = false;
    app.checks.confirm = async (definition) => {
      reviewed = true;
      assert.equal(app.hasUnsavedChanges, false);
      if (!refused) definition.name = 'Changed after checking';
      return !refused;
    };
    app.definition.name = 'Before';
    await app.versions.publish();
    assert.equal(reviewed, true);
  }
});

test('debugging an unsaved workflow acquires the edit reservation without saving it', async () => {
  const { app } = builder({ save: async () => assert.fail('debug saved the draft') });
  app.builderOpen = true;
  app.definition.name = 'Uncommitted';
  let attempts = 0;
  app.edit.ensureNewDraftLock = async () => {
    attempts++;
    return false;
  };
  await app.openDebug();
  assert.equal(attempts, 1);
  assert.equal(app.debug.visible, false);
  assert.equal(app.definition.name, 'Uncommitted');
});

test('a lost edit reservation clears restricted debug data and leaves the draft intact', async () => {
  const { app } = builder({
    editLock: async () => {
      throw { status: 423 };
    },
  });
  app.builderOpen = true;
  app.edit.editingId = app.definition.id;
  app.edit.editingToken = 'synthetic';
  app.edit.editUntil = Date.now() + 30_000;
  app.debug.visible = true;
  app.debug.state = { id: 'private' };
  app.debug.sample = '{"amount":100}';
  app.definition.name = 'Uncommitted';
  await app.edit.refreshEditLock();
  assert.equal(app.debug.state, undefined);
  assert.equal(app.debug.visible, false);
  assert.equal(app.debug.sample, '{}');
  assert.equal(app.definition.name, 'Uncommitted');
});

test('a debugger pin cannot replace an occurrence after changing upstream values', () => {
  const { app } = builder();
  app.nodeTest = {
    selection: {
      node: { id: 'charge' },
      sample: '{}',
      steps: { build: { amount: 10 } },
      occurrence: 'session/charge#1',
    },
    sample: '{}',
    upstream: '{"build":{"amount":200}}',
    output: { ok: true },
    response: { fingerprint: 'one' },
  };
  app.pinOutput();
  assert.equal(app.pinned, false);
  assert.match(app.nodeTest.error, /Reset/);
});

test('a downstream test sees steps.charge.output.body.status and never opens a child as a root node', () => {
  const { app } = builder({});
  const charge = {
    id: 's/charge#1',
    path: 's/charge',
    node_id: 'charge',
    status: 'completed',
    result: { body: { status: 'paid' } },
  };
  const next = { id: 's/next#1', path: 's/next', node_id: 'next', status: 'paused' };
  app.definition.steps = [{ id: 'next', type: 'activity', activity: 'runloom.echo' }];
  app.debug.state = { id: 's', history: [charge], ready: [next] };
  app.debug.selected = next;
  let seen;
  app.testNode = (_, selection) => {
    seen = selection;
  };
  app.testSelected(false);
  assert.equal(seen.steps.charge.output.body.status, 'paid');
  seen = undefined;
  app.debug.selected = { ...next, path: 's/call/child@2/next' };
  app.testSelected(true);
  assert.equal(seen, undefined);
});
