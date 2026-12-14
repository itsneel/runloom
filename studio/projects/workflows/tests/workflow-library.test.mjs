import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { loadTypeScript } from './helpers/load-typescript.mjs';

test('template downloads omit credentials and reject changed releases', async () => {
  const body = '{"format":"runloom.workflow-release/v1"}';
  const item = {
    path: 'ai/sample',
    name: 'Sample',
    sha256: createHash('sha256').update(body).digest('hex'),
  };
  const fetch = async (url, options) => {
    assert.equal(options.credentials, 'omit');
    assert.equal(options.referrerPolicy, 'no-referrer');
    if (url.endsWith('/catalog.json')) return Response.json([item]);
    assert.ok(url.endsWith('/ai/sample/workflow.json'));
    return new Response(body);
  };
  const library = loadTypeScript(
    new URL('../src/app/features/dashboard/workflow-library.ts', import.meta.url),
    { globals: { fetch, File, AbortSignal } },
  );
  const [sample] = await library.loadCatalog();
  assert.equal(await (await library.downloadTemplate(sample)).text(), body);
  await assert.rejects(library.downloadTemplate({ ...sample, sha256: '0'.repeat(64) }), /differs/);
  item.path = '../outside';
  await assert.rejects(library.loadCatalog(), /format/);
});
