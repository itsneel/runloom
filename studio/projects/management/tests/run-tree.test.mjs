import assert from 'node:assert/strict';
import test from 'node:test';
import { mergeTreePage, runForest } from '../src/app/features/runs/utils/run-tree.ts';

function run(id, parent, root = 'order') {
  return {
    workflow_id: id,
    metadata: { root_execution_id: root },
    state: { parent_workflow_id: parent, status: 'running' },
  };
}

function shape(nodes) {
  return nodes.map(({ id, children }) => [id, shape(children)]);
}

test('out-of-order siblings and four levels stay nested across cursor pages', () => {
  const first = mergeTreePage(
    [],
    [run('label', 'shipment'), run('check', 'order'), run('invoice', 'fulfilment')],
  );
  const all = mergeTreePage(first, [
    run('shipment', 'fulfilment'),
    run('fulfilment', 'order'),
    run('order'),
    run('receipt', undefined, 'receipt'),
  ]);
  assert.deepEqual(shape(runForest(all)), [
    [
      'order',
      [
        ['check', []],
        [
          'fulfilment',
          [
            ['invoice', []],
            ['shipment', [['label', []]]],
          ],
        ],
      ],
    ],
    ['receipt', []],
  ]);
  assert.equal(first.length, 3);
});

test('a filtered grandchild keeps context links without counting them as matches', () => {
  const hits = [run('invoice', 'fulfilment')];
  const [root] = runForest(hits);
  assert.equal(root.id, 'order');
  assert.equal(root.run, undefined);
  assert.equal(root.children[0].id, 'fulfilment');
  assert.equal(root.children[0].run, undefined);
  assert.equal(root.children[0].children[0].run, hits[0]);
  assert.equal(hits.length, 1);
});

test('legacy parent maps restore direct edges and only details show unselected child links', () => {
  const root = run('order');
  root.state.child_workflows = { a: 'fulfilment', b: 'check' };
  const child = run('fulfilment');
  child.state.child_workflows = { a: 'invoice' };
  const grandchild = run('invoice');
  assert.deepEqual(shape(runForest([root, grandchild, child])), [
    ['order', [['fulfilment', [['invoice', []]]]]],
  ]);
  const [details] = runForest([root], true);
  assert.deepEqual(
    details.children.map((c) => c.id),
    ['fulfilment', 'check'],
  );
  assert.deepEqual(shape(runForest([{ workflow_id: 'legacy' }])), [['legacy', []]]);
});

test('repeated pages replace summaries, discard payloads and preserve parent links', () => {
  const row = run('payment', 'order');
  row.state.steps = { step: { output: 'large' } };
  const rows = mergeTreePage(
    [row],
    [{ ...row, input: 'input', output: 'output', temporal_status: 'completed' }],
  );
  assert.equal(rows.length, 1);
  assert.equal(rows[0].temporal_status, 'completed');
  assert.equal(rows[0].state.parent_workflow_id, 'order');
  assert.equal(rows[0].state.steps, undefined);
  assert.equal(rows[0].input, undefined);
  assert.equal(rows[0].output, undefined);
});

test('malformed cyclic references terminate and each run is shown once', () => {
  const rows = [run('a', 'b'), run('b', 'a'), run('c', 'c')];
  assert.deepEqual(shape(runForest(rows)), [
    ['a', [['b', []]]],
    ['c', []],
  ]);
});
