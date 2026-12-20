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
import { join } from 'node:path';
import test from 'node:test';

test('Assistant prepares the current schema before each tool and supports a prepared offline copy', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'runloom-schema-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const repo = join(dir, 'repo');
  const service = join(repo, 'server/assistant');
  const source = join(repo, 'spec/workflow.schema.json');
  mkdirSync(join(service, 'internal/chat'), { recursive: true });
  mkdirSync(join(repo, 'spec'));
  for (const file of ['Makefile', 'server/assistant/Makefile']) {
    copyFileSync(new URL('../../' + file, import.meta.url), join(repo, file));
  }
  // Stand in for the build tools and record the bytes available at invocation.
  writeFileSync(
    join(service, 'probe'),
    '#!/bin/sh\ncat internal/chat/workflow.schema.json > observed\n',
    { mode: 0o755 },
  );

  const make = (cwd, target) =>
    spawnSync('make', [target, 'GO=./probe', 'LINT=./probe', 'DOCKER=./probe'], {
      cwd,
      encoding: 'utf8',
    });
  for (const target of ['build', 'test', 'run', 'vet', 'race', 'docker-build']) {
    const data = JSON.stringify({ title: target });
    writeFileSync(source, data);
    const result = make(service, target);
    assert.equal(result.status, 0, result.stderr);
    assert.equal(readFileSync(join(service, 'observed'), 'utf8'), data);
  }
  rmSync(source);
  assert.notEqual(make(service, 'build').status, 0, 'missing source must stop a stale build');
  const isolated = join(dir, 'isolated');
  renameSync(service, isolated);
  assert.equal(make(isolated, 'test').status, 0);
  rmSync(join(isolated, 'internal/chat/workflow.schema.json'));
  assert.match(make(isolated, 'test').stderr, /sync-assistant-contract/);
});
