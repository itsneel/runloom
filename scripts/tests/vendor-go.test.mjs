import assert from 'node:assert/strict';
import { mkdtemp, mkdir, readFile, writeFile, copyFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { spawnSync } from 'node:child_process';
import test from 'node:test';

const projects = [
  'server/auth',
  'server/workflows',
  'server/management',
  'server/gateway',
  'server/assistant',
  'tools/database-setup',
  'tools/runloom-operator',
];

for (const fail of [false, true]) {
  test(`vendor refresh ${fail ? 'preserves all vendors on preparation failure' : 'copies dependencies without permanent SDK replacements'}`, async () => {
    const root = await mkdtemp(join(tmpdir(), 'runloom-vendor-test-'));
    try {
      await mkdir(join(root, 'scripts'));
      await copyFile(
        new URL('../vendor-go.sh', import.meta.url),
        join(root, 'scripts/vendor-go.sh'),
      );
      for (const project of projects) {
        await mkdir(join(root, project, 'vendor'), { recursive: true });
        await writeFile(join(root, project, 'go.mod'), 'module fixture\n');
        await writeFile(join(root, project, 'go.sum'), 'original sums\n');
        await writeFile(join(root, project, 'vendor/original'), 'original vendor\n');
      }
      const go = join(root, 'mock-go');
      await writeFile(
        go,
        `#!/bin/sh
set -eu
[ "$GOWORK" = off ]
if [ "$2" = edit ]; then exit 0; fi
[ "$2" = vendor ]
${fail ? 'case "$PWD" in */tools/database-setup) exit 42;; esac' : ''}
mkdir -p "$5"
printf '# github.com/itsneel/runloom/sdk/go-auth v0.1.0 => /local/sdk\n## explicit\ngithub.com/itsneel/runloom/sdk/go-auth\n# github.com/itsneel/runloom/sdk/go-auth => /local/sdk\n' > "$5/modules.txt"
`,
        { mode: 0o755 },
      );
      const result = spawnSync('sh', [join(root, 'scripts/vendor-go.sh')], {
        env: { ...process.env, GO: go },
        encoding: 'utf8',
      });
      assert.equal(result.status, fail ? 42 : 0, result.stderr);
      for (const project of projects) {
        assert.equal(await readFile(join(root, project, 'go.mod'), 'utf8'), 'module fixture\n');
        assert.equal(await readFile(join(root, project, 'go.sum'), 'utf8'), 'original sums\n');
        if (fail)
          assert.equal(
            await readFile(join(root, project, 'vendor/original'), 'utf8'),
            'original vendor\n',
          );
        else
          assert.equal(
            await readFile(join(root, project, 'vendor/modules.txt'), 'utf8'),
            '# github.com/itsneel/runloom/sdk/go-auth v0.1.0\n## explicit\ngithub.com/itsneel/runloom/sdk/go-auth\n',
          );
      }
    } finally {
      await rm(root, { recursive: true, force: true });
    }
  });
}

test('vendored coverage.go files are not ignored', () => {
  for (const project of projects.filter((p) => p !== 'server/gateway')) {
    const result = spawnSync(
      'git',
      ['check-ignore', `${project}/vendor/golang.org/x/text/language/coverage.go`],
      { encoding: 'utf8' },
    );
    assert.equal(result.status, 1, result.stdout);
  }
});

test('Workflows and the operator vendor the same independent vault SDK', async () => {
  for (const project of ['server/workflows', 'tools/runloom-operator']) {
    const root = new URL('../../' + project + '/', import.meta.url);
    const manifest = await readFile(new URL('go.mod', root), 'utf8');
    assert.match(manifest, /github.com\/itsneel\/runloom\/sdk\/go-vault v/);
    assert.doesNotMatch(manifest, /github.com\/itsneel\/runloom\/workflows v/);
    for (const file of ['records.go', 'codec.go', 'recordset/recordset.go']) {
      const source = new URL('../../sdk/go-vault/' + file, import.meta.url);
      const copy = new URL('vendor/github.com/itsneel/runloom/sdk/go-vault/' + file, root);
      assert.deepEqual(await readFile(copy), await readFile(source), 'Refresh SDK vendor: ' + file);
    }
  }
});

test('each application storage consumer vendors the shared client without a local replacement', async () => {
  const root = new URL('../../', import.meta.url);
  const sdk = 'github.com/itsneel/runloom/sdk/go-storage';
  for (const service of ['auth', 'assistant', 'management', 'workflows']) {
    const vendor = new URL(`server/${service}/vendor/`, root);
    const modules = await readFile(new URL('modules.txt', vendor), 'utf8');
    const entries = modules.split('\n').filter((line) => line.startsWith(`# ${sdk} `));
    assert.equal(entries.length, 1, service);
    assert.ok(!entries[0].includes('=>'), service);
    for (const file of ['mongodb/client.go', 'postgres/pool.go']) {
      const source = await readFile(new URL(`sdk/go-storage/${file}`, root));
      assert.deepEqual(await readFile(new URL(`${sdk}/${file}`, vendor)), source, service);
    }
  }
});
