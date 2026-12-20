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

test('Try verifies the release and input before opening a standalone draft', async () => {
  const release = {
    format: 'runloom.workflow-release/v1',
    source_team: 'runloom-examples',
    children: {},
    requirements: [],
    root: {
      id: 'new-example',
      name: 'New example',
      schema_version: '1.0',
      kind: 'main',
      version: 2,
      trigger: { type: 'manual' },
      steps: [{ id: 'wait', type: 'wait', seconds: 1 }],
    },
  };
  const input = { customer: 'Avery' };

  const digest = (value) => createHash('sha256').update(JSON.stringify(value)).digest('hex');
  const item = {
    path: 'community/new-example',
    name: release.root.name,
    sha256: digest(release),
    inputSha256: digest(input),
  };

  const fetch = async (url, options) => {
    assert.equal(options.credentials, 'omit');
    assert.equal(options.redirect, 'error');
    assert.equal(options.referrerPolicy, 'no-referrer');
    assert.ok(
      url.startsWith(
        'https://raw.githubusercontent.com/itsneel/runloom-workflows/refs/heads/master/',
      ),
    );
    if (url.endsWith('catalog.json')) return Response.json([item]);
    return Response.json(url.endsWith('sample-input.json') ? input : release);
  };
  const library = loadTypeScript(
    new URL('../src/app/features/dashboard/workflow-library.ts', import.meta.url),
    { globals: { fetch, File, AbortSignal } },
  );
  const [entry] = await library.loadCatalog();
  const result = await library.downloadSample(entry);
  assert.equal(result.definition.version, 0);
  assert.equal(result.input.customer, 'Avery');
  await assert.rejects(
    library.downloadSample({ ...entry, inputSha256: '0'.repeat(64) }),
    /differs/,
  );
  await assert.rejects(library.downloadSample({ ...entry, sha256: '0'.repeat(64) }), /differs/);
  release.children = { 'child@1': {} };
  await assert.rejects(
    library.downloadSample({ ...entry, sha256: digest(release) }),
    /dependency mapping/,
  );
  release.children = {};
  release.root.id = 'another-workflow';
  await assert.rejects(
    library.downloadSample({ ...entry, sha256: digest(release) }),
    /Invalid example/,
  );
});
