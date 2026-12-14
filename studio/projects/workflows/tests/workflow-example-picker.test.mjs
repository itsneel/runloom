import assert from 'node:assert/strict';
import test from 'node:test';
import { loadTypeScript } from './helpers/load-typescript.mjs';

function fixture() {
  const events = [];
  const downloads = [];
  let requests = 0,
    resolveSample,
    items = [];
  const core = {
    Component: () => (value) => value,
    Input: () => () => {},
    Output: () => () => {},
    inject: () => ({ reviewGroups: async () => ['Finance'] }),
    EventEmitter: class {
      emit(value) {
        events.push(value);
      }
    },
    signal: (value) =>
      Object.assign(() => value, {
        set: (next) => {
          value = next;
        },
      }),
  };
  const { WorkflowExamplePicker } = loadTypeScript(
    new URL('../src/app/features/dashboard/workflow-examples.component.ts', import.meta.url),
    {
      modules: {
        '@angular/core': core,
        '@angular/forms': {},
        '../../core/api/workflow-api.service': {},
        './workflow-library': {
          loadCatalog: async () => {
            requests++;
            if (!items) throw new Error('offline');
            return items;
          },
          downloadSample: (item) =>
            new Promise((resolve) => {
              downloads.push(item.path);
              resolveSample = resolve;
            }),
        },
      },
      globals: {
        setInterval: () => assert.fail('Do not poll the public catalogue'),
      },
    },
  );
  const picker = new WorkflowExamplePicker();
  return {
    picker,
    events,
    catalog: (next) => {
      items = next;
    },
    requests: () => requests,
    downloads,
    reopen: () => new WorkflowExamplePicker(),
    finish: () => resolveSample({ definition: { id: 'example' } }),
  };
}
const next = { name: 'A new workflow', path: 'community/new', sha256: 'a'.repeat(64) };

test('only manual refresh reads the catalogue and keeps the last good list across visits', async () => {
  const f = fixture(),
    p = f.picker;
  p.ngOnInit?.();
  assert.equal(f.requests(), 0);
  assert.equal(p.items().length, 16);
  assert.ok(p.items().every((item) => item.inputSha256 && !item.root && !item.input));
  assert.ok(p.items().some((item) => item.path === 'advanced/callback-review-demo'));
  assert.ok(p.hasGreeting);
  assert.deepEqual(Object.keys(p.guided).sort(), ['invoice', 'parallel', 'publicItems']);
  f.catalog([p.guided.parallel.item, p.guided.invoice.item, next]);
  await p.refresh();
  assert.equal(f.requests(), 1);
  assert.equal(p.items().length, 1);
  assert.equal(p.items()[0].path, next.path);
  const reopened = f.reopen();
  reopened.ngOnInit?.();
  assert.equal(reopened.items()[0].path, next.path);
  assert.equal(f.requests(), 1);
  reopened.ngOnDestroy();
  await p.select(next.path);
  f.catalog(null);
  await p.refresh();
  assert.equal(p.selected.path, next.path);
  assert.match(p.status(), /bundled/);
  f.catalog([]);
  await p.refresh();
  assert.equal(p.selection, 'parallel-subworkflows');
  assert.equal(f.requests(), 3);
  assert.match(p.issue(), /no longer available/);
  p.ngOnDestroy();
});

test('the empty project shortcut and callback example only download the requested sample', async () => {
  const f = fixture(),
    p = f.picker;
  const callback = p.tryExample();
  f.finish();
  await callback;
  const greeting = p.tryGreeting();
  await Promise.resolve();
  f.finish();
  await greeting;
  assert.deepEqual(f.downloads, ['advanced/callback-review-demo', 'basics/greeting-example']);
  assert.equal(f.requests(), 0);
  assert.equal(f.events.length, 2);
});

test('only the reviewed, bundled parallel example can request publication', async () => {
  const f = fixture(),
    p = f.picker;
  const changed = { ...p.guided.parallel.item, sha256: next.sha256 };
  f.catalog([changed]);
  await p.refresh();
  await p.select(changed.path);
  const attempt = p.tryExample();
  f.finish();
  await attempt;
  assert.equal(f.events[0].definition.id, 'example');
  await p.select('parallel-subworkflows');
  await p.tryExample();
  assert.equal(f.events[1], 'parallel-subworkflows');
});

test('late downloads cannot replace a different selection or open after project, permission or lifecycle changes', async () => {
  for (const change of [
    (p) => p.select('parallel-subworkflows'),
    (p) => {
      p.projectId = 'other';
    },
    (p) => {
      p.disabled = true;
    },
    (p) => p.ngOnDestroy(),
  ]) {
    const f = fixture(),
      p = f.picker;
    f.catalog([next]);
    await p.refresh();
    await p.select(next.path);
    const download = p.tryExample();
    change(p);
    f.finish();
    await download;
    assert.equal(f.events.length, 0);
  }
});

test('invoice groups and matching choice are forwarded only outside Shared', async () => {
  const f = fixture(),
    p = f.picker;
  await p.select('invoice');
  p.matched = true;
  await p.tryExample();
  assert.equal(f.events[0].group, 'Finance');
  assert.equal(f.requests(), 0);
  assert.deepEqual(f.downloads, []);
  assert.equal(f.events[0].matched, true);
  p.shared = true;
  await p.tryExample();
  assert.equal(f.events.length, 1);
});
