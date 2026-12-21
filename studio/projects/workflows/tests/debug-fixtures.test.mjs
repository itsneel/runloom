import assert from 'node:assert/strict';
import test from 'node:test';
import { loadTypeScript } from './helpers/load-typescript.mjs';

const { DebugFixtures } = loadTypeScript(
  new URL('../src/app/features/builder/state/debug-fixtures.ts', import.meta.url),
);
const definition = { id: 'pay-first', steps: [{ id: 'charge' }] };
const scope = JSON.stringify(['team', 'owner', definition]);
const binding = {
  scope,
  nodeId: 'charge',
  occurrence: 'charge',
  input: '{}',
  fingerprint: 'deps-v1',
};

test('pins are isolated from draft snapshots, copies and exported or published data', () => {
  const before = structuredClone(definition);
  const pins = new DebugFixtures();
  const result = { payment_id: 'mock-42' };
  assert.equal(pins.pin(binding, result, 'Approved'), true);
  result.payment_id = 'changed';
  assert.equal(pins.read(binding).result.payment_id, 'mock-42');
  assert.deepEqual(structuredClone(definition), before);
  assert.deepEqual(JSON.parse(JSON.stringify(definition)), before);
  pins.clear();
  assert.equal(pins.read(binding), undefined);
});

test('mismatched snapshots, teams, samples, iterations, dependency changes and expiry discard pins', () => {
  for (const change of [
    { scope: 'other team' },
    { scope: 'edited' },
    { occurrence: 'charge/iteration2' },
    { input: '{"amount":2}' },
    { fingerprint: 'deps-v2' },
  ]) {
    const pins = new DebugFixtures();
    pins.pin(binding, { value: 1 }, 'Approved');
    assert.equal(pins.read({ ...binding, ...change }), undefined);
    assert.equal(pins.read(binding), undefined);
  }
  const pins = new DebugFixtures();
  pins.pin(binding, { value: 1 }, 'Approved', 0);
  assert.equal(pins.read(binding), undefined);
  assert.equal(pins.pin(binding, { nested: [{ token: '[REDACTED]' }] }, 'Approved'), false);
  assert.equal(pins.pin({ ...binding, fingerprint: '' }, { value: 1 }, 'Approved'), false);
});
