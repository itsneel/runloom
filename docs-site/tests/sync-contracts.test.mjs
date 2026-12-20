import test from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import fs from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';

const studio = 'server/workflows/internal/api/studio.openapi.json';

async function setupStudio(root) {
  const dir = path.join(root, 'server/api-docs');
  await fs.mkdir(dir, { recursive: true });
  await fs.writeFile(
    path.join(dir, 'bundle-studio.mjs'),
    `import { writeFileSync } from 'node:fs';
     export function prepareStudio({ write }) {
       const data = Buffer.from(${JSON.stringify(studioData)});
       if (write) writeFileSync(new URL('../workflows/internal/api/studio.openapi.json', import.meta.url), data);
       return data;
     }`,
  );
}
const studioData = '{}\n';

test('contract preparation refreshes repository inputs and checks standalone copies', async (t) => {
  const root = await fs.mkdtemp(path.join(tmpdir(), 'runloom-docs-'));
  t.after(() => fs.rm(root, { recursive: true, force: true }));
  await setupStudio(root);
  const project = path.join(root, 'docs-site');
  const script = path.join(project, 'scripts/sync-content.mjs');
  await fs.mkdir(path.dirname(script), { recursive: true });
  await fs.copyFile(new URL('../scripts/sync-content.mjs', import.meta.url), script);

  const prepare = (success = true) => {
    const result = spawnSync(process.execPath, [script, '--contracts-only'], { encoding: 'utf8' });
    assert.equal(result.status === 0, success, result.stderr);
  };
  const manifest = JSON.parse(
    await fs.readFile(new URL('../content/snapshot.json', import.meta.url), 'utf8'),
  );
  const contracts = Object.entries(manifest).filter(([, entry]) =>
    entry.destination.startsWith('content/contracts/'),
  );
  assert.equal(contracts.length, 4);
  for (const [source, entry] of contracts) {
    const contents = source === studio ? studioData : JSON.stringify({ source });
    await fs.mkdir(path.dirname(path.join(root, source)), { recursive: true });
    await fs.writeFile(path.join(root, source), contents);
    entry.sha256 = createHash('sha256').update(contents).digest('hex');
  }
  await fs.unlink(path.join(root, studio));
  prepare();
  for (const [source, entry] of contracts) {
    assert.equal(
      await fs.readFile(path.join(project, entry.destination), 'utf8'),
      source === studio ? studioData : JSON.stringify({ source }),
    );
  }
  const [source, entry] = contracts.find(([name]) => name !== studio);
  const original = path.join(root, source);
  const output = path.join(project, entry.destination);
  await fs.writeFile(original, '{}');
  prepare();
  assert.equal(await fs.readFile(output, 'utf8'), '{}');
  await fs.unlink(original);
  prepare(false);

  await fs.writeFile(original, JSON.stringify({ source }));
  prepare();
  await fs.writeFile(path.join(project, 'content/snapshot.json'), JSON.stringify(manifest));
  await fs.rm(path.join(root, 'server'), { recursive: true });
  await fs.rm(path.join(root, 'spec'), { recursive: true });
  prepare();
  await fs.writeFile(output, '{}');
  prepare(false);
  await fs.unlink(output);
  prepare(false);
});

test('docs preparation restores generated inputs without npm and validates an isolated copy', async (t) => {
  const root = await fs.mkdtemp(path.join(tmpdir(), 'runloom-docs-inputs-'));
  t.after(() => fs.rm(root, { recursive: true, force: true }));
  await setupStudio(path.join(root, 'repo'));
  const project = path.join(root, 'repo/docs-site');
  const manifest = JSON.parse(
    await fs.readFile(new URL('../content/snapshot.json', import.meta.url)),
  );

  const write = async (file, data) => {
    await fs.mkdir(path.dirname(file), { recursive: true });
    await fs.writeFile(file, data);
  };
  await write(
    path.join(project, 'scripts/sync-content.mjs'),
    await fs.readFile(new URL('../scripts/sync-content.mjs', import.meta.url)),
  );
  const generated = Object.entries(manifest).filter(
    ([, { destination }]) => destination.startsWith('content/') && !destination.endsWith('.go'),
  );
  for (const [source, entry] of generated) {
    await write(path.join(root, 'repo', source), source);
    entry.sha256 = createHash('sha256')
      .update(source === studio ? studioData : source)
      .digest('hex');
  }
  const tracked = 'content/sources/sdk/go-webhooks/verify.go';
  await write(path.join(project, tracked), 'tracked');
  const snapshot = JSON.stringify(manifest);
  await write(path.join(project, 'content/snapshot.json'), snapshot);

  function prepare(cwd, success = true) {
    const result = spawnSync(process.execPath, ['scripts/sync-content.mjs', '--prepare'], {
      cwd,
      encoding: 'utf8',
    });
    assert.equal(result.status === 0, success, result.stderr);
  }
  prepare(project);
  for (const [source, { destination }] of generated)
    assert.equal(
      await fs.readFile(path.join(project, destination), 'utf8'),
      source === studio ? studioData : source,
    );
  assert.equal(await fs.readFile(path.join(project, tracked), 'utf8'), 'tracked');
  assert.equal(await fs.readFile(path.join(project, 'content/snapshot.json'), 'utf8'), snapshot);

  const guide = 'docs/consumer-api.md';
  const original = path.join(root, 'repo', guide);
  await fs.writeFile(original, 'edited');
  prepare(project);
  assert.equal(
    await fs.readFile(path.join(project, manifest[guide].destination), 'utf8'),
    'edited',
  );
  await fs.unlink(original);
  prepare(project, false);
  await write(original, guide);
  prepare(project);

  const isolated = path.join(root, 'isolated');
  await fs.rename(project, isolated);
  prepare(isolated);
  const reference = path.join(isolated, manifest['CONTRIBUTING.md'].destination);
  await fs.writeFile(reference, 'stale');
  prepare(isolated, false);
  await fs.unlink(reference);
  prepare(isolated, false);
});

test('checking a clean checkout follows links without writing generated files', async (t) => {
  const root = await fs.mkdtemp(path.join(tmpdir(), 'runloom-check-'));
  t.after(() => fs.rm(root, { recursive: true, force: true }));
  await setupStudio(root);
  const project = path.join(root, 'docs-site');
  const script = path.join(project, 'scripts/sync-content.mjs');
  await fs.mkdir(path.dirname(script), { recursive: true });
  await fs.copyFile(new URL('../scripts/sync-content.mjs', import.meta.url), script);
  await fs.symlink(
    new URL('../node_modules/', import.meta.url),
    path.join(project, 'node_modules'),
    'junction',
  );
  const snapshot = JSON.parse(
    await fs.readFile(new URL('../content/snapshot.json', import.meta.url)),
  );
  for (const [source, { destination }] of Object.entries(snapshot)) {
    if (
      !destination.startsWith('content/contracts/') &&
      !source.endsWith('.svg') &&
      source !== 'LICENSE'
    )
      continue;
    await fs.mkdir(path.dirname(path.join(root, source)), { recursive: true });
    await fs.writeFile(path.join(root, source), source);
  }
  await fs.mkdir(path.join(project, 'content'));
  await fs.writeFile(
    path.join(project, 'content/pages.json'),
    JSON.stringify([{ source: 'docs/guide.md' }]),
  );
  await fs.writeFile(path.join(root, 'docs/guide.md'), '[Example](example.json)');
  const example = path.join(root, 'docs/example.json');
  await fs.writeFile(example, '{}');

  const sync = (...args) => spawnSync(process.execPath, [script, ...args], { encoding: 'utf8' });
  const initial = sync();
  assert.equal(initial.status, 0, initial.stderr);
  for (const name of ['imported', 'sources', 'contracts'])
    await fs.rm(path.join(project, 'content', name), { recursive: true });
  await fs.unlink(path.join(root, studio));
  const check = sync('--check');
  await assert.rejects(fs.access(path.join(root, studio)), { code: 'ENOENT' });
  assert.equal(check.status, 0, check.stderr);
  assert.deepEqual((await fs.readdir(path.join(project, 'content'))).sort(), [
    'pages.json',
    'snapshot.json',
  ]);
  await fs.writeFile(example, '{"changed":true}');
  assert.match(sync('--check').stderr, /Snapshot manifest is stale/);
});
