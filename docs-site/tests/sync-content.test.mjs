import test from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import fs from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const site = fileURLToPath(new URL('../', import.meta.url));
const repo = path.resolve(site, '..');
const read = (file) => fs.readFile(path.join(site, file));

test('published files match the repository and each contract is staged only once', async () => {
  const manifest = JSON.parse(await read('content/snapshot.json'));
  for (const [source, { destination }] of Object.entries(manifest)) {
    const original = await fs.readFile(path.join(repo, source));
    assert.deepEqual(await read('public/generated/sources/' + source), original, source);
    if (destination.startsWith('content/contracts/')) {
      assert.deepEqual(
        await read('public/generated/contracts/' + path.basename(destination)),
        original,
      );
      await assert.rejects(read('content/sources/' + source), { code: 'ENOENT' });
    }
  }
});

test('clean, stale, missing and unapproved inputs are handled without touching originals', async (t) => {
  const root = await fs.mkdtemp(path.join(tmpdir(), 'runloom-docs-'));
  t.after(() => fs.rm(root, { recursive: true, force: true }));
  const project = path.join(root, 'docs-site');
  const content = path.join(project, 'content');
  const script = path.join(project, 'scripts/sync-content.mjs');
  await fs.mkdir(path.dirname(script), { recursive: true });
  await fs.mkdir(content);
  await fs.copyFile(path.join(site, 'scripts/sync-content.mjs'), script);
  await fs.symlink(path.join(site, 'node_modules'), path.join(project, 'node_modules'), 'dir');
  for (const file of ['LICENSE', 'content/pages.json', 'Dockerfile.dockerignore'])
    await fs.copyFile(path.join(site, file), path.join(project, file));
  const rules = (await read('Dockerfile.dockerignore')).toString().split(/\r?\n/);
  for (const rule of rules.filter((r) => r.startsWith('!') && !r.startsWith('!docs-site/'))) {
    const file = rule.slice(1);
    assert.match(file, /^[a-zA-Z0-9_./-]+$/);
    assert(!file.includes('..') && !file.startsWith('/'));
    const dest = path.join(root, file);
    await fs.mkdir(path.dirname(dest), { recursive: true });
    await fs.cp(path.join(repo, file), dest, { verbatimSymlinks: true });
  }
  const run = (...args) =>
    spawnSync(process.execPath, [script, ...args], {
      cwd: project,
      encoding: 'utf8',
      env: { ...process.env, RUNLOOM_DOCS_ROOT: root },
    });
  assert.equal(run('--check').status, 0);
  await assert.rejects(fs.stat(path.join(content, 'snapshot.json')), { code: 'ENOENT' });
  const fresh = run();
  assert.equal(fresh.status, 0, fresh.stderr);
  const source = path.join(root, 'common/docs/workflow-api.md');
  const staged = path.join(content, 'imported/workflow-api.md');
  const obsolete = path.join(content, 'sources/obsolete.json');
  await fs.writeFile(obsolete, '{}');
  await fs.writeFile(path.join(root, 'private.json'), '{}');
  await fs.appendFile(source, '\n[Unreviewed file](../private.json)\n');
  assert.match(run('--check').stderr, /Stale snapshot/);
  assert.equal(run().status, 0);
  assert.deepEqual(await fs.readFile(staged), await fs.readFile(source));
  await assert.rejects(fs.stat(obsolete), { code: 'ENOENT' });
  await assert.rejects(fs.stat(path.join(content, 'sources/private.json')), { code: 'ENOENT' });
  assert.equal(run('--check').status, 0);
  await fs.unlink(source);
  assert.notEqual(run().status, 0);
  await fs.symlink('../../private.json', source);
  assert.match(run().stderr, /Unapproved documentation symlink/);
});
