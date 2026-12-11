import test from 'node:test';
import assert from 'node:assert/strict';
import { RunPages } from '../src/app/features/runs/utils/run-pages.ts';
import { sorted } from '../src/app/shared/utils/dashboard-data.ts';

// The 32-run smoke fixture, newest first: run-31 … run-00; every third run failed.
const fixture = Array.from({ length: 32 }, (_, i) => {
  const n = 31 - i;
  return { id: 'run-' + String(n).padStart(2, '0'), failed: n % 3 === 0 };
});

// Mirrors the component: the server returns 10 runs per fetch, filters apply to loaded runs.
function dashboard({ keep = () => true, fetch } = {}) {
  const view = { loaded: 10, keep, calls: 0, pages: new RunPages(10) };
  view.filtered = () => fixture.slice(0, view.loaded).filter((r) => view.keep(r));
  view.rows = () => view.pages.rows(view.filtered()).map((r) => r.id);
  view.more = () => view.loaded < fixture.length;
  view.load = async () => {
    view.calls++;
    if (fetch && !(await fetch(view.calls))) return false;
    view.loaded = Math.min(view.loaded + 10, fixture.length);
    return true;
  };
  view.next = () => view.pages.next(() => view.filtered().length, view.more, view.load);
  view.hasNext = () => view.pages.page + 1 < view.pages.count(view.filtered().length);
  return view;
}

// Click Next until it is disabled, collecting every row shown on the way.
async function traverse(view) {
  const pages = [view.rows()];
  while (view.hasNext() || view.more()) {
    await view.next();
    pages.push(view.rows());
  }
  return pages;
}

test('unfiltered pages hold 10, 10, 10 and 2 runs', async () => {
  const pages = await traverse(dashboard());
  assert.deepEqual(pages.map((p) => p.length), [10, 10, 10, 2]);
  assert.equal(new Set(pages.flat()).size, 32);
});

test('a filtered forward traversal shows every match exactly once', async () => {
  const view = dashboard({ keep: (r) => r.failed });
  const first = view.rows();
  assert.deepEqual(first, ['run-30', 'run-27', 'run-24']);
  const pages = await traverse(view);
  const seen = pages.flat();
  assert.equal(seen.length, 11);
  assert.equal(new Set(seen).size, 11);
  // The page being left keeps its rows; the next page is filled before advancing.
  assert.deepEqual(pages.map((p) => p.length), [3, 8]);
  view.pages.previous();
  assert.deepEqual(view.rows(), first);
});

test('sorting orders each page without repeating a run', async () => {
  const view = dashboard();
  const seen = [];
  for (;;) {
    const ids = sorted(view.rows(), (id) => id, true);
    assert.deepEqual(ids, [...ids].sort());
    seen.push(...ids);
    if (!view.hasNext() && !view.more()) break;
    await view.next();
  }
  assert.equal(new Set(seen).size, 32);
});

test('changing filters while Next is fetching keeps the new first page', async () => {
  let release;
  const view = dashboard({
    keep: (r) => r.failed,
    fetch: () => new Promise((resolve) => (release = () => resolve(true))),
  });
  const pending = view.next();
  // The user clears the status filter before the delayed response arrives.
  view.keep = () => true;
  view.pages.reset();
  release();
  await pending;
  assert.equal(view.pages.page, 0);
  assert.equal(view.filtered().length, 20);
  assert.deepEqual(view.rows()[0], 'run-31');
});

test('Previous while Next is fetching stays on the page the user chose', async () => {
  let release;
  const view = dashboard({
    fetch: (call) => call === 1 || new Promise((resolve) => (release = () => resolve(true))),
  });
  await view.next();
  assert.equal(view.pages.page, 1);
  const pending = view.next();
  view.pages.previous();
  release();
  await pending;
  assert.equal(view.pages.page, 0);
});

test('a failed fetch stops the click and the next click retries the same offset', async () => {
  const view = dashboard({ keep: (r) => r.failed, fetch: (call) => call !== 1 });
  await view.next();
  assert.equal(view.calls, 1, 'the loop stops after its first failure');
  assert.equal(view.pages.page, 0);
  assert.equal(view.loaded, 10);
  assert.deepEqual(view.rows(), ['run-30', 'run-27', 'run-24']);
  await view.next();
  assert.equal(view.pages.page, 1);
  assert.equal(view.rows()[0], 'run-21');
});

test('Next stops after 20 fetches when nothing matches', async () => {
  const view = dashboard({ keep: () => false });
  view.more = () => true;
  await view.next();
  assert.equal(view.calls, 20);
  assert.equal(view.pages.page, 0);
  assert.equal(view.pages.count(0), 1);
});
