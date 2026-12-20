import assert from 'node:assert/strict';
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import test from 'node:test';
import { bundleStudio, prepareStudio } from '../bundle-studio.mjs';

test('Studio bundles deterministically and operation IDs are unique', () => {
  const spec = bundleStudio();
  const ids = new Set();
  for (const item of Object.values(spec.paths)) {
    for (const [method, operation] of Object.entries(item)) {
      if (!['get', 'put', 'post', 'delete', 'patch', 'options', 'head', 'trace'].includes(method))
        continue;
      const id = operation.operationId;
      assert(id && !ids.has(id), 'Duplicate or missing operation ID ' + id);
      ids.add(id);
    }
  }
  assert.equal(prepareStudio({ write: false }).toString(), JSON.stringify(spec, null, 2) + '\n');
});

test('bundling refreshes stale output and fails before replacing it on invalid references', async (t) => {
  const root = mkdtempSync(join(tmpdir(), 'runloom-studio-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const dir = join(root, 'server/api-docs');
  const script = join(dir, 'bundle-studio.mjs');
  const entry = join(dir, 'studio/openapi.json');
  const part = join(dir, 'studio/paths.json');
  const api = join(root, 'server/workflows/internal/api');
  const output = join(api, 'studio.openapi.json');
  mkdirSync(api, { recursive: true });
  mkdirSync(join(dir, 'studio'), { recursive: true });
  copyFileSync(new URL('../bundle-studio.mjs', import.meta.url), script);
  const { prepareStudio } = await import(pathToFileURL(script));
  writeFileSync(entry, JSON.stringify({ paths: { '/a/b': { $ref: './paths.json#/~1a~1b' } } }));
  writeFileSync(part, JSON.stringify({ '/a/b': { get: {} } }));
  prepareStudio();
  assert.deepEqual(JSON.parse(readFileSync(output)), { paths: { '/a/b': { get: {} } } });
  writeFileSync(part, JSON.stringify({ '/a/b': { post: {} } }));
  const expected = prepareStudio();
  assert.deepEqual(JSON.parse(expected), { paths: { '/a/b': { post: {} } } });
  for (const [ref, message] of [
    ['./paths.json#/absent', /Missing reference/],
    ['#/absent', /Missing reference/],
    ['../../unrelated.json', /Unsupported Studio reference/],
    ['./paths.json#/~1a~1b', /Circular external reference/],
  ]) {
    writeFileSync(part, JSON.stringify({ '/a/b': { $ref: ref } }));
    assert.throws(() => prepareStudio(), message);
    assert.deepEqual(readFileSync(output), expected);
  }
});
