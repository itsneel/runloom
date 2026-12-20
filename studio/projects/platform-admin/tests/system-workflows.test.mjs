import test from 'node:test';
import assert from 'node:assert/strict';
import { loadTypeScript } from './helpers/load-typescript.mjs';

const signal = (initial) => {
  let value = initial;

  const get = () => value;
  get.set = (next) => {
    value = next;
  };
  return get;
};
const { SystemWorkflowsState } = loadTypeScript(
  new URL('../src/app/features/platform/state/system-workflows.ts', import.meta.url),
  { modules: { '@angular/core': { signal } } },
);
const schedule = { id: 'a', team_id: 'team-a' };

const systemSchedules = async () => ({ items: [schedule], offset: 0 });

test('start window defaults to the last hour and resets the history cursor when changed', async () => {
  const calls = [];
  const state = new SystemWorkflowsState({
    systemSchedules,
    systemRuns: async (...args) => {
      calls.push(args);
      return { items: [], next_before: '2026-12-17T08:32:01.001002Z' };
    },
  });
  await state.refresh();
  await state.show(schedule, 1);
  state.setWindow('24h');
  assert.equal(state.page(), 0);
  await state.refresh();
  assert.deepEqual(calls, [
    ['team-a', '1h', undefined],
    ['team-a', '1h', '2026-12-17T08:32:01.001002Z'],
    ['team-a', '24h', undefined],
    ['team-a', '24h', undefined],
  ]);
});
test('switching team or time range cannot restore obsolete runs', async () => {
  const pending = [];
  const state = new SystemWorkflowsState({
    systemSchedules,
    systemRuns: () => new Promise((done) => pending.push(done)),
  });
  const first = state.show(schedule);
  state.setWindow('all');
  const current = state.show({ id: 'b', team_id: 'team-b' });
  pending[2]({ items: [{ run_id: 'current' }] });
  await current;
  pending[0]({ items: [{ run_id: 'obsolete' }] });
  pending[1]({ items: [] });
  await first;
  assert.equal(state.history().items[0].run_id, 'current');
  assert.equal(state.selected().team_id, 'team-b');
});
test('access failure removes existing schedule and history without reflecting server details', async () => {
  let allowed = true;
  const state = new SystemWorkflowsState({
    systemSchedules,
    systemRuns: async () => {
      if (!allowed) throw new Error('private details');
      return { items: [{ run_id: 'one' }] };
    },
  });
  await state.refresh();
  assert.equal(state.history().items.length, 1);
  allowed = false;
  await state.show(schedule);
  assert.equal(state.schedules(), undefined);
  assert.equal(state.selected(), undefined);
  assert.equal(state.history(), undefined);
  assert.doesNotMatch(state.error(), /private/);
  assert.equal(state.busy(), false);
});
