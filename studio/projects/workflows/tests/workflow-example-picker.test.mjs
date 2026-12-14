import assert from 'node:assert/strict';
import test from 'node:test';
import { loadTypeScript } from './helpers/load-typescript.mjs';

function fixture() {
  const events = [];
  let refresh,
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
          catalogRefreshMs: 300000,
          loadCatalog: async () => {
            if (!items) throw new Error('offline');
            return items;
          },
          downloadSample: () =>
            new Promise((resolve) => {
              resolveSample = resolve;
            }),
        },
      },
      globals: {
        document: { hidden: false },
        setInterval: (fn, ms) => {
          assert.equal(ms, 300000);
          refresh = fn;
          return 1;
        },
        clearInterval: () => {
          refresh = undefined;
        },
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
    tick: () => refresh(),
    finish: () => resolveSample({ definition: { id: 'example' } }),
  };
}
const next = { name: 'A new workflow', path: 'community/new', sha256: 'a'.repeat(64) };
const settle = () => new Promise((resolve) => setImmediate(resolve));

test('automatically discovers a new sample, deduplicates bundled releases and keeps cached choices on failure', async () => {
  const f = fixture(),
    p = f.picker;
  const original = p.guided.parallel.item;
  f.catalog([original]);
  p.ngOnInit();
  await settle();
  assert.equal(p.items().length, 0);
  f.catalog([original, next]);
  f.tick();
  await settle();
  assert.equal(p.items()[0].path, next.path);
  await p.select(next.path);
  f.catalog(null);
  await p.refresh();
  assert.equal(p.selected.path, next.path);
  assert.match(p.status(), /bundled/);
  f.catalog([]);
  await p.refresh();
  assert.equal(p.selection, 'review');
  assert.match(p.issue(), /no longer available/);
  p.ngOnDestroy();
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
    (p) => p.select('review'),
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
  assert.equal(f.events[0].matched, true);
  p.shared = true;
  await p.tryExample();
  assert.equal(f.events.length, 1);
});
