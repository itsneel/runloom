import test from 'node:test';
import assert from 'node:assert/strict';
import {
  parseQuery,
  results,
  runParams,
  resourceKey,
  visitKey,
  recentRuns,
  link,
} from '../src/app/features/spotlight/spotlight.ts';

const items = [
  {
    type: 'workflow',
    id: 'welcome',
    name: 'Customer welcome',
    detail: 'Send a receipt',
    project: 'p',
  },
  { type: 'project', id: 'p', name: 'Customer care' },
  {
    type: 'node',
    id: 'review',
    name: 'Verify invoice',
    detail: 'approval',
    workflow: 'welcome',
    project: 'p',
  },
  { type: 'node', id: 'review', name: 'Other review', detail: 'approval', workflow: 'second' },
  { type: 'schedule', id: 'nightly', name: 'Every night', workflow: 'welcome' },
  { type: 'secret', id: 'SMTP_TOKEN', name: 'SMTP_TOKEN' },
  { type: 'variable', id: 'API_HOST', name: 'API_HOST' },
  { type: 'connection', id: 'sales', name: 'Ledger', detail: 'postgres' },
  { type: 'connection', id: 'sales', name: 'Evidence', detail: 's3', storage: true },
  { type: 'webhook', id: 'hook', name: 'On approval', detail: 'billing.example.test' },
  { type: 'service-account', id: 'client', name: 'Rex' },
  { type: 'prompt', id: 'summarize', name: 'Shorten', detail: 'Reduce a document' },
];

const spotlight = (text) => results(items, parseQuery(text));
test('matches public metadata, exact project name and schedule workflow', () => {
  for (const [q, id] of [
    ['receipt', 'welcome'],
    ['type:node approval project:"Customer care"', 'review'],
    ['type:project p', 'p'],
    ['type:schedule Customer welcome', 'nightly'],
    ['smtp', 'SMTP_TOKEN'],
    ['host', 'API_HOST'],
    ['type:connection postgres', 'sales'],
    ['billing.example', 'hook'],
    ['type:service-account client', 'client'],
    ['reduce', 'summarize'],
  ]) {
    const rows = spotlight(q);
    assert.deepEqual(
      rows.map((r) => r.item.id),
      [id],
      q,
    );
    assert.equal(rows[0].group, 'Top Hit');
  }
  assert.equal(spotlight('type:node review')[0].item.workflow, 'welcome');
  assert.equal(spotlight('project:missing').length, 0);
});

test('preserves exact custom tags and UTC ranges when paging runs', () => {
  const q = parseQuery(
    'type:run status:FAILED tag:"Invoice 123" date:2026-01-01..2026-01-12 batch',
  );
  assert.deepEqual(runParams(q, 'p', 'next'), {
    scope: 'runs',
    status: 'failed',
    custom_tag: 'Invoice 123',
    from: '2026-01-01',
    to: '2026-01-12',
    search: 'batch',
    cursor: 'next',
    project_id: 'p',
  });
  assert.ok(parseQuery('from:2026-02-30').error);
  assert.ok(parseQuery('from:2026-02-12 to:2025-12-12').error);
  assert.ok(parseQuery('tag:' + 'x'.repeat(65)).error);
  const run = { type: 'run', id: 'execution#1', name: 'execution#1', tags: ['invoice-123'] };
  const all = [...items, run];
  assert.deepEqual(
    results(all, parseQuery('tag:invoice-123')).map((r) => r.item),
    [run],
  );
  assert.equal(results(all, parseQuery('invoice-123'))[0].item, run);
  assert.equal(link(run, 'a/b'), '/management/runs/execution%231?history_team=a%2Fb');
  assert.deepEqual(recentRuns(['invalid', visitKey(link(run, 'team'))]), ['execution#1']);
});

test('recents only resolve against current permissions and keep resource identities separate', () => {
  const keys = items.map((item) => resourceKey(item));
  assert.equal(new Set(keys).size, items.length);
  for (const item of items) assert.equal(visitKey(link(item, 'team')), resourceKey(item));
  const recent = results(
    items.filter((i) => i.type !== 'secret'),
    parseQuery(''),
    keys.reverse(),
  );
  assert.equal(recent[0].item.id, 'summarize');
  assert.ok(!recent.some((r) => r.item.type === 'secret'));
  assert.equal(link(items[2], 'team'), '/workflows/definitions/welcome?node=review');
  assert.equal(link(items[6], 'team'), '/management/secrets?kind=variable&focus=API_HOST');
});

test('large groups expand without hiding other categories', () => {
  const many = Array.from({ length: 60 }, (_, i) => ({
    type: 'node',
    id: 'n' + i,
    name: 'Invoice ' + i,
  }));
  const q = parseQuery('invoice');
  const rows = results(many, q);
  assert.equal(rows.at(-1).more, 53);
  assert.equal(results(many, q, undefined, { node: 80 }).length, 60);
});
