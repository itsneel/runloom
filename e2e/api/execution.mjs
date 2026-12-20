import { draft, node } from './nodes.mjs';
export const execution = [];

function execute(name, steps, input, want, group = 'execution', quick = false) {
  execution.push({
    name: 'Run_' + name,
    kind: 'run',
    group,
    body: { definition: draft(...steps), input },
    want,
    quick,
  });
}

const finish = (id, value) => ({ type: 'end', id, with: { value } });
for (const [name, op, left, right, result] of [
  ['EqualZero', 'equals', 0, 0, true],
  ['UnequalNumbers', 'equals', 1, 2, false],
  ['EqualText', 'equals', 'open', 'open', true],
  ['CaseSensitive', 'equals', 'OPEN', 'open', false],
  ['Boolean', 'equals', false, false, true],
  ['NotEqual', 'not_equals', 3, 2, true],
  ['NotEqualBoundary', 'not_equals', 2, 2, false],
  ['Greater', 'greater_than', 3, 2, true],
  ['GreaterStrict', 'greater_than', 2, 2, false],
  ['AtLeast', 'greater_than_or_equal', 2, 2, true],
  ['BelowMinimum', 'greater_than_or_equal', 1, 2, false],
  ['Negative', 'less_than', -2, -1, true],
  ['LessStrict', 'less_than', 3, 3, false],
  ['AtMost', 'less_than_or_equal', 2, 2, true],
  ['AboveMaximum', 'less_than_or_equal', 3, 2, false],
  ['Substring', 'contains', 'invoice.csv', '.csv', true],
  ['NoSubstring', 'contains', 'invoice.pdf', '.csv', false],
  ['Fraction', 'greater_than', 0.125, 0.12, true],
]) {
  execute(
    name,
    [
      {
        id: 'choose',
        type: 'condition',
        if: { left: '${input.value}', operator: op, right },
        then: [finish('yes', true)],
        else: [finish('no', false)],
      },
    ],
    { value: left },
    { value: result },
    'execution',
    name === 'Greater',
  );
}
for (const [key, input, expected] of [
  ['PreserveFalse', false, false],
  ['PreserveZero', 0, 0],
  ['NestedAddress', { address: { state: 'MH' } }, { address: { state: 'MH' } }],
  ['Rows', [{ id: 2 }, { id: 7 }], [{ id: 2 }, { id: 7 }]],
  ['Mixed', [false, 0, ''], [false, 0, '']],
  ['Whitespace', '  key  ', '  key  '],
  ['Unicode', 'दिन 🌊', 'दिन 🌊'],
  ['LiteralExpression', '${run.run_id}', '${run.run_id}'],
  ['EmptyArray', [], []],
  ['EmptyObject', {}, {}],
]) {
  execute(
    key,
    [node('activity'), finish('return', '${steps.task.output.value}')],
    { value: input },
    { value: expected },
  );
}
for (const [key, op, items, extra, expected] of [
  ['Count', 'count', [0, false, 1], {}, { count: 3 }],
  ['EmptyCount', 'count', [], {}, { count: 0 }],
  ['FirstTwo', 'limit', [3, 4, 5], { limit: 2 }, [3, 4]],
  ['ShortInput', 'limit', [2], { limit: 10 }, [2]],
  [
    'Filter',
    'filter',
    [{ x: 1 }, { x: 3 }],
    { predicate: { left: '${item.x}', operator: 'greater_than', right: 1 } },
    [{ x: 3 }],
  ],
  [
    'EmptyFilter',
    'filter',
    [{ x: 1 }],
    { predicate: { left: '${item.x}', operator: 'greater_than', right: 10 } },
    [],
  ],
]) {
  execute(
    key,
    [
      {
        id: 'data',
        type: 'collection',
        data: { operation: op, source: '${input.items}', ...extra },
      },
      finish('result', '${steps.data.output}'),
    ],
    { items },
    { value: expected },
  );
}
for (const [key, type, patch] of [
  ['Approval', 'approval', {}],
  ['Signal', 'signal', {}],
  ['Callback', 'callback', {}],
  ['Pause', 'pause', {}],
  ['Reject', 'approval', { reject: true }],
]) {
  execute(
    key,
    [node(type), finish('done', key)],
    {},
    { value: key },
    type === 'approval' ? 'reviews' : 'signals',
    true,
  );
  execution.at(-1).action = type;
  execution.at(-1).reject = !!patch.reject;
}
