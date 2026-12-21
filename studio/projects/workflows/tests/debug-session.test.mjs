import assert from 'node:assert/strict';
import test from 'node:test';
import { loadTypeScript } from './helpers/load-typescript.mjs';

const { DebugSession } = loadTypeScript(
  new URL('../src/app/features/builder/state/debug-session.ts', import.meta.url),
);
const definition = { id: 'pay', steps: [{ id: 'charge' }] };
const step = { id: 'charge:1', node_id: 'charge', type: 'http', status: 'paused' };
const paused = {
  id: 'first',
  status: 'paused',
  current: step.id,
  current_node: step.node_id,
  history: [],
  ready: [step],
  revision: 1,
};

function harness(overrides = {}) {
  const calls = [];
  let scope = 'team';
  let count = 0;
  const api = {
    checks: async () => ({ fingerprint: 'v1' }),
    start: async (body) => {
      calls.push(body);
      return { ...paused, id: ++count === 1 ? 'first' : 'second' };
    },
    session: async () => ({
      ...paused,
      revision: 2,
      status: 'completed',
      ready: [],
      current: '',
      history: [{ ...step, status: 'completed', result: { ok: true } }],
    }),
    command: async (id, body) => {
      calls.push(body);
    },
    ...overrides,
  };
  const session = new DebugSession(
    api,
    () => scope,
    () => 'lock',
    () => {},
  );
  return { session, calls, leave: () => (scope = '') };
}

test('pause before charge, continue once and inspect completed outputs, restart with a fresh session', async () => {
  const { session, calls } = harness();
  session.toggle('charge');
  await session.start(definition);
  assert.equal(calls[0].mode, 'dry_run');
  assert.equal(calls[0].breakpoints[0], 'charge');
  assert.equal(session.selected.id, 'charge:1');
  await Promise.all([session.send('continue'), session.send('continue')]);
  assert.equal(calls.length, 2);
  assert.equal(calls[1].occurrence, 'charge:1');
  assert.equal(calls[1].expected_revision, 1);
  assert.ok(calls[1].command_id);
  assert.equal(session.selected.result.ok, true);
  await session.start(definition);
  assert.equal(session.state.id, 'second');
  session.dispose();
});

test('lost step receipt requires read-only reconnect, never a second action', async () => {
  let attempts = 0;
  const { session } = harness({
    command: async () => {
      attempts++;
      throw { status: 0 };
    },
  });
  await session.start(definition);
  await session.send('step_over');
  assert.ok(session.disconnected);
  await session.send('retry');
  await session.reconnect();
  assert.equal(session.state.status, 'completed');
  assert.equal(attempts, 1);
  session.dispose();
});

test('unsafe retry, scope loss and keyboard resizing', async () => {
  const { session, calls, leave } = harness();
  session.resize(-100);
  assert.equal(session.height, 220);
  session.resize(350);
  session.collapsed = true;
  session.collapsed = false;
  assert.equal(session.height, 350);
  await session.start(definition);
  await session.send('retry');
  assert.equal(calls.length, 1);
  leave();
  await session.send('stop');
  assert.equal(calls.length, 1);
  assert.equal(session.state, undefined);
});
