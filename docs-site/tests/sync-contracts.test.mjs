import test from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import fs from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';

test('contract preparation refreshes repository inputs and checks standalone copies', async (t) => {
  const root = await fs.mkdtemp(path.join(tmpdir(), 'runloom-docs-'));
  t.after(() => fs.rm(root, { recursive: true, force: true }));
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
    const contents = JSON.stringify({ source });
    await fs.mkdir(path.dirname(path.join(root, source)), { recursive: true });
    await fs.writeFile(path.join(root, source), contents);
    entry.sha256 = createHash('sha256').update(contents).digest('hex');
  }
  // A clean build needs no Markdown guides or backend tooling.
  prepare();
  for (const [source, entry] of contracts) {
    assert.equal(
      await fs.readFile(path.join(project, entry.destination), 'utf8'),
      JSON.stringify({ source }),
    );
  }
  const [source, entry] = contracts[0];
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
