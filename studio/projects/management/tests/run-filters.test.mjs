import test from 'node:test';
import assert from 'node:assert/strict';
import { readRunFilters, runFilterQuery } from '../src/app/features/runs/utils/run-filters.ts';

test('shared history restores tag filters alongside other filters, but never a cursor or team override', () => {
  const fields = {
    custom_tag: 'Order:+42 & 50% / #π',
    tag_key: 'is_test',
    tag_value: 'false',
    search: 'Invoice',
    definition_id: 'shipping',
    status: 'waiting_signal',
    from: '2026-10-01',
    to: '2026-10-02',
    run_type: 'other',
  };
  const params = new URLSearchParams({
    ...fields,
    cursor: 'old',
    history_team: 'other',
    token: 'x',
  });
  const restored = readRunFilters(new URLSearchParams(params.toString()));
  assert.deepEqual(Object.fromEntries(runFilterQuery(restored)), fields);
});

test('a custom tag is independent of metadata and empty filters are omitted', () => {
  const filters = readRunFilters(new URLSearchParams());
  assert.equal(runFilterQuery(filters).toString(), '');
  filters.customTag = '  order:1042  ';
  assert.deepEqual(Object.fromEntries(runFilterQuery(filters)), { custom_tag: 'order:1042' });
  filters.tagKey = 'source';
  assert.throws(() => runFilterQuery(filters), /exact value/);
});
