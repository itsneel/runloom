import test from 'node:test';
import assert from 'node:assert/strict';
import {
  beautify,
  codePrompt,
  inputFields,
  objectInput,
  outputSamples,
  suggestedSource,
} from '../src/app/features/builder/model/code-tools.ts';

test('format a literal function body without running or interpolating it', async () => {
  const source = '// route\nif(input.name){return {text:`Hi ${input.name}`}}throw Error("missing")';
  const formatted = await beautify(source);
  assert.match(formatted, /\/\/ route/);
  assert.ok(formatted.includes('return { text: `Hi ${input.name}` };'));
  assert.equal(await beautify(formatted), formatted);
  await assert.rejects(beautify('return { amount: ;'), /1:\d+/);
});

test('only JSON objects are valid test data', () => {
  assert.deepEqual(objectInput('{"value":[null]}'), { value: [null] });
  for (const invalid of ['0', '[]', 'null', '"value"', '{'])
    assert.throws(() => objectInput(invalid));
});

test('completion merges reachable fields and excludes sensitive and inherited names', () => {
  const mapped = { order: { number: 1 }, id: 1, secret: 'unused' };
  const sample = JSON.stringify({
    order: { items: [{ price: 2, api_key: 'unused' }] },
    token: { nested: true },
  });
  assert.deepEqual(inputFields(mapped, sample, ['order']), ['items', 'number']);
  assert.deepEqual(inputFields(mapped, sample, ['order', 'items', '0']), ['price']);
  assert.deepEqual(inputFields(mapped, '{', []), ['id', 'order']);
  for (const key of ['token', '__proto__', 'missing'])
    assert.deepEqual(inputFields(mapped, sample, [key]), []);
});

test('output picker limits samples to available completed objects from this run and definition', () => {
  const run = { workflow_id: 'one', definition_id: 'draft' };
  const node = {
    status: 'completed',
    step_id: 'map',
    output: { list: [{ access_token: 'sensitive', price: 2 }] },
  };
  const history = {
    run,
    trace: {
      nodes: [
        node,
        { ...node, output: [] },
        { ...node, status: 'failed' },
        { ...node, output_omitted: true },
      ],
    },
  };
  const options = outputSamples(history, 'draft', 'one');
  assert.equal(options.length, 1);
  assert.deepEqual(JSON.parse(options[0].text), {
    list: [{ access_token: '[redacted]', price: 2 }],
  });
  assert.deepEqual(outputSamples(history, 'other', 'one'), []);
  assert.deepEqual(outputSamples(history, 'draft', 'other'), []);
  assert.deepEqual(
    outputSamples({ run: { ...run, state: { steps: { map: node } } } }, 'draft', 'one'),
    options,
  );
});

test('Lumi includes source only for explain and fix and accepts one unambiguous code block', () => {
  const code = 'return input.privateValue;';
  assert.ok(!codePrompt('Generate', 'route', code, ['order']).includes('privateValue'));
  for (const task of ['Explain', 'Fix'])
    assert.ok(codePrompt(task, '', code, ['order']).includes(code));
  const block = '\x60\x60\x60javascript\n' + code + '\n\x60\x60\x60';
  assert.equal(suggestedSource(block), code);
  for (const response of [code, block + '\n' + block, 'plain text'])
    assert.equal(suggestedSource(response), undefined);
});
