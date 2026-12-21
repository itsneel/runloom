import assert from 'node:assert/strict';
import test from 'node:test';
import { loadTypeScript } from './helpers/load-typescript.mjs';

const { DebugNodeState } = loadTypeScript(
  new URL('../src/app/features/builder/state/debug-node.ts', import.meta.url),
  { globals: { AbortController } },
);
const definition = { id: 'pay', steps: [{ id: 'charge', type: 'http' }] };
const request = {
  definition,
  node: definition.steps[0],
  sample: '{"amount":12}',
  origin: 'Build payment',
};
const denied = {
  policy: { status: 'blocked', message: 'Private destination' },
  fingerprint: 'first',
};

test('mocked result and blocked destination coexist until editing invalidates the result', async () => {
  const calls = [];
  const state = new DebugNodeState(
    request,
    async (body) => {
      calls.push(body);
      return { ...denied, simulated: true, result: body.mock };
    },
    () => {},
  );
  state.select('Approved');
  await state.run();
  assert.equal(calls.length, 1);
  assert.equal(calls[0].node_id, 'charge');
  assert.equal(calls[0].mode, 'mocked');
  assert.ok(state.output);
  assert.equal(state.response.policy.status, 'blocked');
  state.edit('{"amount":24}');
  assert.equal(state.output, undefined);
  state.reset();
  assert.equal(state.sample, request.sample);
  state.dispose();
});

test('a late preview is cancelled and cannot replace the current result', async () => {
  const pending = [];
  const state = new DebugNodeState(
    request,
    (_, signal) => new Promise((resolve) => pending.push({ resolve, signal })),
    () => {},
  );
  const old = state.run(true);
  const current = state.run();
  assert.equal(pending[0].signal.aborted, true);
  pending[1].resolve({ ...denied, result: { amount: 12 } });
  await current;
  pending[0].resolve({ result: { amount: 1 } });
  await old;
  assert.equal(state.output.amount, 12);
  state.edit('[]');
  await state.run();
  assert.match(state.error, /JSON object/);
  assert.equal(pending.length, 2);
  state.dispose();
});
