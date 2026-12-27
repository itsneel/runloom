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

test('Studio, consumer and cluster endpoints stay reserved even when allowed', () => {
  const result = render(
    '--namespace',
    'finance',
    '--set',
    'auth.publicURL=https://studio.example.com:8443',
    '--set',
    'consumerIngress.enabled=true,consumerIngress.host=api.example.com',
    '--set',
    'privateAccess.allowedHosts[0]=api.example.com',
    '--set',
    'privateAccess.additionalRunloomHosts[0]=alias.example.com',
  );
  assert.equal(result.status, 0, result.stderr);
  const services = [];
  for (const [, service, yaml] of result.stdout.matchAll(
    /^  (\w+)\.yaml: \|\n((?:    .*\n|\n)*)/gm,
  )) {
    const raw = yaml.match(/RUNLOOM_SELF_HTTP_HOSTS: '(.*)'/);
    if (!raw) continue;
    services.push(service);
    const hosts = JSON.parse(raw[1]);
    for (const host of [
      'studio.example.com',
      'api.example.com',
      'alias.example.com',
      'private-http-runloom-api.finance.svc.cluster.local',
      'private-http-runloom-auth.finance.svc',
    ])
      assert.ok(hosts.includes(host), host);
  }
  assert.deepEqual(services.sort(), ['worker', 'workflows']);
});

test('disabled ingress names are not reserved and explicit IPs are supported', () => {
  const result = render(
    '--set',
    'auth.publicURL=https://studio.example.com,ingress.host=unused.example.com',
    '--set',
    'consumerIngress.host=retired.example.com',
    '--set-string',
    'privateAccess.additionalRunloomHosts[0]=2001:db8::1',
  );
  assert.equal(result.status, 0, result.stderr);
  const hosts = JSON.parse(result.stdout.match(/RUNLOOM_SELF_HTTP_HOSTS: '(.*)'/)[1]);
  assert.ok(hosts.includes('studio.example.com'));
  assert.ok(hosts.includes('2001:db8::1'));
  assert.ok(!hosts.includes('unused.example.com'));
  assert.ok(!hosts.includes('retired.example.com'));
});

test('invalid Runloom aliases fail Helm validation before rollout', () => {
  for (const host of ['bad..host', 'example.org:8443', 'https://example.org', ':::', '-host']) {
    const result = render('--set-string', 'privateAccess.additionalRunloomHosts[0]=' + host);
    assert.notEqual(result.status, 0, host);
    assert.match(result.stderr, /additionalRunloomHosts/);
  }
});
