import assert from 'node:assert/strict';
import test from 'node:test';
import { loadTypeScript } from './helpers/load-typescript.mjs';
const { liveCandidate, DebugSession } = loadTypeScript(
  new URL('../src/app/features/builder/state/debug-session.ts', import.meta.url),
  { globals: { URL } },
);
const step = {
  id: 'charge',
  type: 'http',
  http: { url: 'https://payments.example.test/charge', method: 'POST' },
};
const occurrence = {
  id: 's/charge#1',
  path: 's/charge',
  node_id: step.id,
  attempt: 1,
  type: 'http',
};
const state = {
  id: 's',
  mode: 'hybrid',
  current: occurrence.id,
  ready: [occurrence],
  status: 'paused',
  revision: 1,
};
const definition = { steps: [step] };
test('confirmation is available only for a literal HTTP request in an explicitly enabled mode', () => {
  const candidate = liveCandidate(definition, state, occurrence, true);
  assert.equal(candidate.url, step.http.url);
  assert.equal(candidate.method, 'POST');
  for (const change of [
    { url: 'http://example.test' },
    { url: 'https://example.test/?token=x' },
    { url: 'https://${env.BASE}/charge' },
    { oauth_connection: 'oauth' },
    { secret_headers: { Authorization: 'secret' } },
  ]) {
    assert.equal(
      liveCandidate(
        { steps: [{ ...step, http: { ...step.http, ...change } }] },
        state,
        occurrence,
        true,
      ),
      undefined,
    );
  }
  assert.equal(liveCandidate(definition, state, occurrence, false), undefined);
  assert.equal(
    liveCandidate(definition, { ...state, mode: 'dry_run' }, occurrence, true),
    undefined,
  );
  assert.equal(
    liveCandidate(definition, { ...state, status: 'uncertain' }, occurrence, true),
    undefined,
  );
});
test('changing a destination or revision after review invalidates consent; uncertain actions never retry', async () => {
  const calls = [];
  const session = new DebugSession(
    {
      start: async () => state,
      checks: async () => ({ fingerprint: 'v1' }),
      command: async (_, command) => calls.push(command),
      session: async () => ({ ...state, status: 'uncertain', revision: 2 }),
    },
    () => 'owner',
    () => 'lease',
    () => {},
  );
  session.mode = 'hybrid';
  session.liveEnabled = true;
  await session.start(definition);
  const grant = liveCandidate(definition, state, occurrence, true);
  await session.authorize({ ...grant, revision: 0 }, definition);
  await session.authorize({ ...grant, url: 'https://example.test/other' }, definition);
  assert.equal(calls.length, 0);
  await session.authorize(grant, definition);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].value.confirm, true);
  assert.equal(calls[0].occurrence, occurrence.id);
  await session.send('retry');
  await session.authorize(grant, definition);
  assert.equal(calls.length, 1);
});

test('a stopped session with a lost live reply cannot restart or resend', async () => {
  const session = new DebugSession(
    {},
    () => 'owner',
    () => 'lease',
    () => {},
  );
  session.state = {
    ...state,
    status: 'stopped',
    history: [{ ...occurrence, status: 'uncertain' }],
  };
  assert.equal(session.uncertain, true);
  assert.equal(
    liveCandidate(definition, { ...state, pending_live: { id: 'previous' } }, occurrence, true),
    undefined,
  );
  const normalized = { steps: [{ ...step, retry: { maximum_attempts: 1 } }] };
  assert.ok(liveCandidate(normalized, state, occurrence, true));
});
