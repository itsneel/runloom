import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

function render(...options) {
  return spawnSync('helm', ['template', 'private-http', 'charts/runloom', ...options], {
    cwd: fileURLToPath(new URL('../../', import.meta.url)),
    encoding: 'utf8',
  });
}

test('private HTTP hosts default to empty and reach only Workflows and worker', () => {
  for (const host of ['', 'orders.internal.example']) {
    const result = render(...(host ? ['--set', 'privateAccess.allowedHosts[0]=' + host] : []));
    assert.equal(result.status, 0, result.stderr);
    const services = [];
    for (const [, service, yaml] of result.stdout.matchAll(
      /^  (\w+)\.yaml: \|\n((?:    .*\n|\n)*)/gm,
    )) {
      if (!yaml.includes('RUNLOOM_PRIVATE_HTTP_HOSTS')) continue;
      services.push(service);
      assert.ok(yaml.includes(JSON.stringify(host ? [host] : [])));
    }
    assert.deepEqual(services.sort(), ['worker', 'workflows']);
  }
});

test('private HTTP hosts reject wildcards, schemes, addresses and ports', () => {
  for (const host of ['*.example.org', 'https://example.org', '10.0.0.1', 'example.org:8443']) {
    const result = render('--set-string', 'privateAccess.allowedHosts[0]=' + host);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /allowedHosts/);
  }
});
