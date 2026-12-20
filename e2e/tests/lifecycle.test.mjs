import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, rmSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { cleanup, withSuite } from '../lifecycle.mjs';

const owner = 'e2e-abcdef01-2345-ui-example';

function ledger(t, rows) {
  const dir = mkdtempSync(join(tmpdir(), 'runloom-fixture-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const file = join(dir, 'pending');
  writeFileSync(file, rows.join('\n') + '\n');
  return file;
}
const auth = { E2E_ORG: 'org', E2E_TEAM: 'team', E2E_AUTH: 'Bearer fixture' };

test('RUN-LIF-01 teardown runs on test failure and cleanup failures block progress', async () => {
  const actions = [];

  const attempt = (fail, dirty) =>
    withSuite(
      'fixture',
      async () => {
        actions.push('ready');
        return auth;
      },
      async (env) => {
        assert.equal(env, auth);
        actions.push('test');
        if (fail) throw Error('test failed');
      },
      async (env) => {
        assert.equal(env, auth);
        actions.push('clean');
        if (dirty) throw Error('cleanup failed');
        return 1;
      },
    );
  await assert.rejects(attempt(true, false), /test failed/);
  await assert.rejects(attempt(false, true), /cleanup failed/);
  assert.deepEqual(actions, ['ready', 'test', 'clean', 'ready', 'test', 'clean']);
});

test('RUN-LIF-02 failed setup never starts tests', async () => {
  await assert.rejects(
    withSuite(
      'fixture',
      async () => {
        throw Error('wrong team');
      },
      assert.fail,
      assert.fail,
    ),
    /wrong team/,
  );
});

test('RUN-LIF-03 journal skips finished resources and cleans dependencies before their owners', async (t) => {
  const file = ledger(t, [
    owner,
    'connection ' + owner + ' abc',
    '-connection ' + owner + ' abc',
    'variable ' + owner + ' E2E_ABCDEF01_2345_UI_EXAMPLE',
    'schedule ' + owner + ' calendar',
  ]);
  const calls = [];
  assert.equal(
    await cleanup(file, auth, async (url, options) => {
      assert.equal(options.headers['X-Runloom-Team'], 'team');
      calls.push(options.method + ' ' + url.split('/studio/')[1]);
      if (options.method === 'GET') return Response.json({ id: owner, name: 'Sample' });
      if (options.method === 'POST')
        assert.equal(JSON.parse(options.body).confirmation, 'retire/Sample');
      return new Response(null, { status: url.endsWith(owner) ? 409 : 200 });
    }),
    3,
  );
  assert.deepEqual(calls, [
    'DELETE schedules/calendar',
    'DELETE definitions/' + owner,
    'GET definitions/' + owner + '?version=0',
    'POST definitions/' + owner + '/retire',
    'DELETE environment/E2E_ABCDEF01_2345_UI_EXAMPLE',
  ]);
  assert.equal(await cleanup(file, auth, assert.fail), 0);
});

test('RUN-LIF-04 failed removals survive for next setup without repeating successful removals', async (t) => {
  const file = ledger(t, [owner, owner + '-child']);
  await assert.rejects(
    cleanup(file, auth, async (url) => {
      if (url.endsWith(owner)) throw Error('network');
      return new Response(null, { status: 404 });
    }),
    /Cleanup incomplete/,
  );
  assert.equal(readFileSync(file, 'utf8'), owner + '\n');
  assert.equal(await cleanup(file, auth, async () => new Response(null, { status: 204 })), 1);
  assert.equal(readFileSync(file, 'utf8'), '');
});

test('RUN-LIF-05 invalid resource paths and keys fail closed before any requests', async (t) => {
  for (const entry of [
    '../outside',
    'variable ' + owner + ' OTHER',
    'connection ' + owner + ' ../access',
    'secret ' + owner + ' real',
  ]) {
    const file = ledger(t, [owner, entry]);
    await assert.rejects(cleanup(file, auth, assert.fail), /Invalid E2E journal/);
  }
});

test('RUN-LIF-06 cancel only a matching run, then wait for termination before removing its draft', async (t) => {
  const file = ledger(t, [owner, 'run ' + owner + ' execution']);
  let canceled = false,
    terminal = false;
  const calls = [];
  await cleanup(file, auth, async (url, opts) => {
    calls.push(opts.method);
    if (url.endsWith('/history'))
      return Response.json({
        run: { definition_id: owner, metadata: { team_id: 'team' } },
      });
    if (opts.method === 'GET') {
      terminal = canceled;
      return Response.json({
        temporal_status: terminal ? 'canceled' : 'running',
        state: { definition_id: owner },
      });
    }
    if (url.endsWith('/cancel')) canceled = true;
    if (opts.method === 'DELETE') assert.equal(terminal, true);
    return new Response();
  });
  assert.deepEqual(calls, ['GET', 'GET', 'POST', 'GET', 'DELETE']);
});

test('RUN-LIF-07 refuse cancellation on a team mismatch and retain the dependent draft', async (t) => {
  const file = ledger(t, [owner, 'run ' + owner + ' execution']);
  const writes = [];
  await assert.rejects(
    cleanup(file, auth, async (url, opts) => {
      if (opts.method !== 'GET') writes.push(opts.method);
      if (url.endsWith('/history'))
        return Response.json({
          run: { definition_id: owner, metadata: { team_id: 'other-team' } },
        });
      return Response.json({
        temporal_status: 'running',
        state: { definition_id: owner },
      });
    }),
    /Cleanup incomplete/,
  );
  assert.deepEqual(writes, []);
  assert.match(readFileSync(file, 'utf8'), /execution/);
});
