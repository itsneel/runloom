import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import {
  copyFileSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  renameSync,
  rmSync,
  writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import test from 'node:test';

const root = new URL('../../', import.meta.url);
const service = 'server/workflows';
const workflowSchema = 'spec/workflow.schema.json';
const files = readFileSync(new URL(service + '/testdata/.gitignore', root), 'utf8')
  .split('\n')
  .filter((line) => line.startsWith('/'))
  .map((line) => line.slice(1));

function write(path, value) {
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, value);
}

function checkout(t) {
  const dir = mkdtempSync(join(tmpdir(), 'runloom-fixtures-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const repo = join(dir, 'repo');
  const module = join(repo, service);
  const data = join(module, 'testdata');
  mkdirSync(data, { recursive: true });
  for (const path of ['Makefile', service + '/Makefile', service + '/testdata/.gitignore']) {
    copyFileSync(new URL(path, root), join(repo, path));
  }
  assert.equal(files.length, 21);
  assert.equal(new Set(files).size, files.length);
  assert.ok(
    files.includes(workflowSchema),
    'the workflow schema must come from the repository spec',
  );
  for (const path of files) write(join(repo, path), path);
  mkdirSync(join(module, 'internal/api'), { recursive: true });
  write(join(repo, 'server/api-docs/studio/openapi.json'), '{}');
  const bundler = 'server/api-docs/bundle-studio.mjs';
  copyFileSync(new URL(bundler, root), join(repo, bundler));
  return { dir, repo, module, data };
}

function make(cwd, target, expectedError) {
  const result = spawnSync('make', [target, 'GO=sh probe.sh'], { cwd, encoding: 'utf8' });
  if (expectedError) {
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, expectedError);
  } else {
    assert.equal(result.status, 0, result.stdout + result.stderr);
  }
}

test('test and race refresh all ignored inputs before invoking Go and preserve local fixtures', (t) => {
  const { repo, module, data } = checkout(t);
  const local = ['docs/workflow-api.md', 'histories/v0.2.5-baseline.json'];
  for (const path of local) {
    write(join(repo, path), 'different');
    write(join(data, path), 'local');
  }
  write(
    join(module, 'probe.sh'),
    'set -e\n' + files.map((path) => `cmp "../../${path}" "testdata/${path}"`).join('\n'),
  );
  make(module, 'test');
  write(join(repo, files[0]), 'updated');
  write(join(data, workflowSchema), 'stale');
  make(module, 'race');
  for (const path of local) assert.equal(readFileSync(join(data, path), 'utf8'), 'local');
  rmSync(join(repo, files[0]));
  make(module, 'test', /Missing or empty workflow test input/);
});

test('Workflows prepares a fresh bundle before Go and Docker commands', (t) => {
  const { module } = checkout(t);
  write(join(module, 'probe.sh'), 'test "$(cat internal/api/studio.openapi.json)" = "{}"');
  writeFileSync(join(module, 'lint'), '#!/bin/sh\nexec sh probe.sh\n', { mode: 0o755 });
  for (const target of [
    'build',
    'run',
    'test',
    'vet',
    'race',
    'docker-build-api',
    'docker-build-worker',
  ]) {
    write(join(module, 'internal/api/studio.openapi.json'), 'stale');
    const result = spawnSync(
      'make',
      [target, 'GO=sh probe.sh', 'LINT=./lint', 'DOCKER=sh probe.sh'],
      {
        cwd: module,
        encoding: 'utf8',
      },
    );
    assert.equal(result.status, 0, result.stdout + result.stderr);
  }
});

test('the root sync target prepares an offline service and incomplete copies fail clearly', (t) => {
  const { dir, repo, module } = checkout(t);
  make(repo, 'sync-workflow-testdata');
  const isolated = join(dir, 'isolated', 'workflows');
  mkdirSync(dirname(isolated));
  renameSync(module, isolated);
  make(isolated, 'sync-testdata');
  make(isolated, 'prepare-studio');
  rmSync(join(isolated, 'internal/api/studio.openapi.json'));
  make(isolated, 'prepare-studio', /Run make bundle-studio-openapi/);
  rmSync(join(isolated, 'testdata', workflowSchema));
  make(isolated, 'sync-testdata', /Run make sync-workflow-testdata/);
});

test('the root authoring target prepares both services before starting Node', (t) => {
  const { repo } = checkout(t);
  write(join(repo, 'spec/workflow.schema.json'), 'schema');
  mkdirSync(join(repo, 'server/assistant/internal/chat'), { recursive: true });
  write(
    join(repo, 'probe.sh'),
    [
      'set -e',
      'if [ "$1" = server/api-docs/bundle-studio.mjs ]; then exec node "$@"; fi',
      'cmp spec/workflow.schema.json server/assistant/internal/chat/workflow.schema.json',
      'cmp spec/workflow.schema.json server/workflows/testdata/spec/workflow.schema.json',
      'cmp examples/order-signals.json server/workflows/testdata/examples/order-signals.json',
      'touch ran-probe',
    ].join('\n'),
  );
  const result = spawnSync('make', ['test-authoring', 'NODE=sh probe.sh'], {
    cwd: repo,
    encoding: 'utf8',
  });
  assert.equal(result.status, 0, result.stdout + result.stderr);
  assert.equal(readFileSync(join(repo, 'ran-probe'), 'utf8'), '');
});
