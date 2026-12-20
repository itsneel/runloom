// Refresh the reviewed, offline examples. Public additions need no build step.
import { readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { createHash } from 'node:crypto';
import assert from 'node:assert/strict';

const source = process.argv[2];
if (!source) throw new Error('Pass the path to a reviewed runloom-workflows checkout.');
const catalog = JSON.parse(readFileSync(resolve(source, 'catalog.json'), 'utf8'));
const model = new URL('../src/app/features/builder/model/', import.meta.url);

function snapshot(path) {
  const item = catalog.find((entry) => entry.path === path);
  assert(item, path);

  function read(file, digest) {
    const bytes = readFileSync(resolve(source, path, file));
    assert.equal(createHash('sha256').update(bytes).digest('hex'), digest, path + '/' + file);
    return JSON.parse(bytes);
  }
  const { root, children } = read('workflow.json', item.sha256);
  const input = read('sample-input.json', item.inputSha256);
  return { item, root: { ...root, version: 0 }, children, input };
}
const invoice = snapshot('business/invoice-review-example');
const parallel = snapshot('advanced/parallel-children');

function write(name, data) {
  writeFileSync(new URL(name, model), JSON.stringify(data, null, 2) + '\n');
}
// The server's invoice journey test also consumes this standalone definition.
const { root, ...invoiceDetails } = invoice;
write('invoice-example.json', root);
// Preload the other choices without their workflow definitions or test inputs.
const publicItems = catalog
  .filter(({ path }) => path !== invoice.item.path && path !== parallel.item.path)
  .map(({ path, name, description, modelCalls, sha256, inputSha256 }) => ({
    path,
    name,
    description,
    modelCalls,
    sha256,
    inputSha256,
  }));
write('guided-examples.json', { invoice: invoiceDetails, parallel, publicItems });
