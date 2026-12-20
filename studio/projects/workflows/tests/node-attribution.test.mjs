import assert from 'node:assert/strict';
import test from 'node:test';
import { loadTypeScript } from './helpers/load-typescript.mjs';
const { attributionTime, attributionLines } = loadTypeScript(
  new URL('../src/app/features/builder/components/canvas/node-attribution.ts', import.meta.url),
);
test('node times use the viewer’s calendar day, including across a month boundary', () => {
  const now = new Date(2026, 11, 1, 11, 30);

  const format = (v) => attributionTime(v.toISOString(), now, 'en-US');
  assert.equal(format(now), 'now');
  assert.equal(format(new Date(+now - 60000)), '1m ago');
  assert.equal(format(new Date(+now - 119 * 60000)), '1h ago');
  assert.match(format(new Date(2026, 10, 30, 23, 59)), /^Yesterday, /);
  assert.match(format(new Date(2026, 10, 29, 23, 59)), /Nov 29, 2026/);
});
test('tooltip describes creation, historical saves, and authenticated Lumi updates', () => {
  const now = new Date(),
    created = { actor: 'id', name: 'Neel', at: now.toISOString() };
  assert.deepEqual(Array.from(attributionLines({ created }, now)), ['Created by Neel · now']);
  assert.deepEqual(
    Array.from(
      attributionLines(
        { created, first_seen: true, updated: { ...created, name: 'Priya', source: 'lumi' } },
        now,
      ),
    ),
    ['First saved by Neel · now', 'Updated by Priya via Lumi · now'],
  );
  assert.deepEqual(
    Array.from(attributionLines({ created: { ...created, source: 'duplicate' } }, now)),
    ['Copied by Neel · now'],
  );
});
