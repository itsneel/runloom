import test from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
const cwd = fileURLToPath(new URL('../../', import.meta.url));

function render(args = []) {
  return spawnSync('helm', ['template', 'security', 'charts/runloom', ...args], {
    cwd,
    encoding: 'utf8',
  });
}
test('payload keyring and Temporal TLS identities mount only into execution workloads', () => {
  const r = render([
    '--set',
    'executionSecurity.existingKeyringSecret=execution-keys',
    '--set',
    'temporal.tls.enabled=true',
    '--set',
    'temporal.tls.existingSecret=temporal-identity',
    '--set',
    'temporal.tls.certKey=tls.crt',
    '--set',
    'temporal.tls.keyKey=tls.key',
  ]);
  assert.equal(r.status, 0, 'render failed; output withheld');
  const deployments = r.stdout
    .split(/\n---\n/)
    .filter(
      (d) =>
        /^kind: Deployment$/m.test(d) &&
        /app.kubernetes.io\/component: (api|auth|workflows|management|worker|ui|workflows-ui|management-ui)\n/.test(
          d,
        ),
    );
  assert.equal(deployments.length, 8);
  for (const d of deployments) {
    const execution = /name: security-runloom-(workflows|worker)\n/.test(d);
    assert.equal(d.includes('secretName: execution-keys'), execution);
    assert.equal(d.includes('secretName: temporal-identity'), execution);
  }
  assert(
    r.stdout.includes('RUNLOOM_PAYLOAD_KEYRING_FILE: /var/run/runloom-payload-keys/keyring.json'),
  );
  assert(r.stdout.includes('TEMPORAL_TLS_ENABLED: "true"'));
  assert(r.stdout.includes('RUNLOOM_ALLOW_LEGACY_PAYLOADS: "false"'));
});
test('invalid security values fail rendering', () => {
  for (const args of [
    ['--set', 'temporal.tls.certKey=tls.crt'],
    ['--set', 'temporal.tls.certKey=tls.crt', '--set', 'temporal.tls.keyKey=tls.key'],
    ['--set', 'executionSecurity.sensitiveRunRoles[0]=everyone'],
    ['--set', 'auth.maxAuthAge=invalid'],
    ['--set', 'temporal.namespacePrefix=invalid/value'],
    ['--set', 'temporal.retentionDays=0'],
    ['-f', 'charts/runloom/values-production.yaml', '--set', 'workflowSecrets.existingSecret='],
  ])
    assert.notEqual(render(args).status, 0, 'accepted invalid security configuration');
});

test('org namespace configuration is shared by execution services only for both databases', () => {
  for (const driver of ['mongodb', 'postgres']) {
    const r = render([
      '--set',
      `database.driver=${driver}`,
      '--set',
      'temporal.namespacePrefix=runloom-test',
      '--set',
      'temporal.retentionDays=14',
    ]);
    assert.equal(r.status, 0, 'render failed; output withheld');
    assert.equal((r.stdout.match(/TEMPORAL_NAMESPACE_PREFIX: runloom-test/g) || []).length, 2);
    assert.equal((r.stdout.match(/TEMPORAL_RETENTION_DAYS: "14"/g) || []).length, 2);
  }
});

test('native mTLS is opt-in, uses private names and keeps signing credentials out of servers', () => {
  const plain = render();
  assert.equal(plain.status, 0);
  assert(!plain.stdout.includes('mtls-'));
  const secure = render(['--set', 'internalMTLS.enabled=true,webhooks.worker.dedicated=true']);
  assert.equal(secure.status, 0);
  const manifests = secure.stdout.split(/\n---\n/);
  const deployments = manifests.filter((d) => /^kind: Deployment$/m.test(d));
  for (const role of ['api', 'auth', 'management', 'workflows', 'worker', 'assistant']) {
    const d = deployments.find((d) => d.includes('name: security-runloom-' + role + '\n'));
    assert.ok(d?.includes('secretName: security-runloom-mtls-' + role));
    assert.equal(d.includes('"mtls-probe"'), role !== 'api');
    if (role !== 'api') assert.equal(d.match(/"mtls-probe"/g).length, 3);
    assert(secure.stdout.includes('RUNLOOM_INTERNAL_MTLS_NAME: security-runloom-' + role));
  }
  for (const role of ['auth', 'management', 'workflows', 'worker', 'assistant'])
    assert(secure.stdout.includes('https://security-runloom-' + role + ':'));
  assert(secure.stdout.includes('RUNLOOM_GATEWAY_URL: https://security-runloom-api:8443'));
  assert(deployments.every((d) => !d.includes('secretName: security-runloom-mtls-ca')));
  assert(!secure.stdout.includes('BEGIN PRIVATE KEY'));
  const role = manifests.find(
    (d) => /^kind: Role$/m.test(d) && d.includes('name: security-runloom-mtls'),
  );
  assert(role?.includes('verbs: ["get", "patch"]'));
  assert(role.includes('resourceNames:'));
  assert(!role.includes('*'));
});

test('renewal window controls the default UTC cadence and explicit schedules win', () => {
  for (const [days, cron] of [
    [30, '0 2 */10 * *'],
    [15, '0 2 */5 * *'],
    [6, '0 2 */2 * *'],
    [1, '0 */4 * * *'],
  ]) {
    const r = render(['--set', 'internalMTLS.enabled=true,internalMTLS.renewBeforeDays=' + days]);
    assert.equal(r.status, 0);
    assert(r.stdout.includes('schedule: "' + cron + '"'));
    assert(r.stdout.includes('concurrencyPolicy: Forbid'));
    assert(r.stdout.includes('timeZone: Etc/UTC'));
    assert(r.stdout.includes('--renew-days=' + days));
  }
  const override = render([
    '--set',
    'internalMTLS.enabled=true',
    '--set-string',
    'internalMTLS.rotationSchedule=5 1 * * 2',
  ]);
  assert.equal(override.status, 0);
  assert(override.stdout.includes('schedule: "5 1 * * 2"'));
  for (const invalid of [
    'renewBeforeDays=0',
    'renewBeforeDays=90',
    'caValidityDays=120',
    'rotationSchedule=invalid',
  ]) {
    assert.notEqual(
      render(['--set', 'internalMTLS.enabled=true,internalMTLS.' + invalid]).status,
      0,
    );
  }
});

test('external identities and bootstrap-only mode omit periodic issuer permissions or jobs', () => {
  const ext = render(['--set', 'internalMTLS.enabled=true,internalMTLS.autoGenerate=false']);
  assert.equal(ext.status, 0);
  assert(!ext.stdout.includes('/runloom-operator'));
  const missing = render(['--set', 'internalMTLS.enabled=true,images.operator=null']);
  assert.notEqual(missing.status, 0);
  assert.match(missing.stderr, /require images.operator/);
  assert(ext.stdout.includes('secretName: security-runloom-mtls-workflows'));
  const once = render([
    '--set',
    'internalMTLS.enabled=true,internalMTLS.autoRotate=false,assistant.enabled=false',
  ]);
  assert.equal(once.status, 0);
  assert(once.stdout.includes('/runloom-operator'));
  assert(!once.stdout.includes('security-runloom-mtls-assistant'));
  assert(!once.stdout.includes('kind: CronJob'));
});

test('credential Jobs use the operator image and distinct identities on install and upgrade', () => {
  for (const flags of [[], ['--is-upgrade']]) {
    const result = render([
      ...flags,
      '--set',
      'internalMTLS.enabled=true,serviceTokenRotation.enabled=true,images.operator.repository=example.org/operator,images.operator.tag=test,images.operator.pullPolicy=Always',
    ]);
    assert.equal(result.status, 0, result.stderr);
    const docs = result.stdout.split(/\n---\n/).filter((doc) => doc.includes('/runloom-operator'));
    assert.equal(docs.length, 4);
    for (const [kind, action] of [
      ['Job', 'bootstrap'],
      ['CronJob', 'rotate'],
    ]) {
      for (const [resource, identity] of [
        ['certificates', 'mtls'],
        ['tokens', 'tokens'],
      ]) {
        const job = docs.find(
          (doc) =>
            doc.includes('kind: ' + kind + '\n') &&
            doc.includes('serviceAccountName: security-runloom-' + identity + '\n'),
        );
        assert(job?.includes('image: "example.org/operator:test"'));
        assert(job.includes('imagePullPolicy: Always'));
        assert(!job.includes('runloom-gateway'));
        assert.match(job, new RegExp('args:\\s+- ' + resource + '\\s+- ' + action + '\\s'));
      }
    }
  }
});

test('credential bootstrap names track each Job spec even at a fixed GitOps revision', () => {
  function names(...args) {
    const result = render([
      '--set',
      'internalMTLS.enabled=true,serviceTokenRotation.enabled=true',
      ...args,
    ]);
    assert.equal(result.status, 0, result.stderr);
    const docs = result.stdout.split(/\n---\n/).filter((doc) => doc.includes('/runloom-operator'));
    assert.equal(docs.length, 4);

    const name = (kind, action) => {
      const doc = docs.find(
        (d) => d.includes('kind: ' + kind + '\n') && d.includes('- ' + action + '\n'),
      );
      assert.ok(doc);
      const value = doc.match(/^  name: (.+)$/m)[1];
      assert.ok(value.length <= 63, value);
      return value;
    };
    return {
      mtls: name('Job', 'certificates'),
      tokens: name('Job', 'tokens'),
      tlsSchedule: name('CronJob', 'certificates'),
      tokenSchedule: name('CronJob', 'tokens'),
    };
  }

  const original = names();
  assert.deepEqual(names(), original);
  const image = names('--set-string', 'images.operator.tag=release-two');
  assert.notEqual(image.mtls, original.mtls);
  assert.notEqual(image.tokens, original.tokens);
  assert.equal(image.tlsSchedule, original.tlsSchedule);
  assert.equal(image.tokenSchedule, original.tokenSchedule);
  assert.match(original.mtls, /^security-runloom-mtls-1-[a-f0-9]{12}$/);
  assert.match(original.tokens, /^security-runloom-tokens-1-[a-f0-9]{12}$/);
  const certs = names('--set', 'internalMTLS.renewBeforeDays=25');
  assert.notEqual(certs.mtls, original.mtls);
  assert.equal(certs.tokens, original.tokens);
  const tokens = names('--set', 'serviceTokenRotation.gracePeriodHours=12');
  assert.notEqual(tokens.tokens, original.tokens);
  assert.equal(tokens.mtls, original.mtls);
  assert.deepEqual(names('--set', 'serviceTokenRotation.suspend=true'), original);
  const upgrade = names('--is-upgrade');
  assert.equal(upgrade.mtls, original.mtls);
  assert.notEqual(upgrade.tokens, original.tokens);
  const long = names('--set-string', 'fullnameOverride=' + 'a'.repeat(48));
  assert.match(long.mtls, /-mtls-1-[a-f0-9]{12}$/);
  assert.match(long.tokens, /-tokens-1-[a-f0-9]{12}$/);
});

test('service token bootstrap separates managed bundles from immutable legacy credentials', () => {
  const plain = render();
  assert.equal(plain.status, 0);
  assert(!plain.stdout.includes('/runloom-operator'));
  assert(!plain.stdout.includes('RUNLOOM_SERVICE_RELOAD_SECONDS'));
  const args = [
    '--set',
    'serviceTokenRotation.enabled=true,internalMTLS.enabled=true,webhooks.worker.dedicated=true',
  ];
  const fresh = render(args);
  assert.equal(fresh.status, 0);
  const docs = fresh.stdout.split(/\n---\n/);
  const deployments = docs.filter((doc) => /^kind: Deployment$/m.test(doc));
  for (const role of ['auth', 'management', 'workflows', 'worker', 'webhook-worker']) {
    const doc = deployments.find((d) => d.includes('name: security-runloom-' + role + '\n'));
    const identity = role === 'webhook-worker' ? 'worker' : role;
    assert(doc?.includes('secretName: security-runloom-tokens-' + identity));
    assert(!doc.includes('service-trust'));
  }
  assert.equal((fresh.stdout.match(/RUNLOOM_SERVICE_RELOAD_SECONDS: "300"/g) || []).length, 4);
  assert(deployments.every((d) => !d.includes('tokens-state')));
  assert(fresh.stdout.includes('--mode=install'));
  assert(!fresh.stdout.includes('mountPath: /var/run/seed'));
  assert(fresh.stdout.includes('secretName: security-runloom-mtls-rotator'));
  const role = docs.find(
    (d) => /^kind: Role$/m.test(d) && d.includes('name: security-runloom-tokens'),
  );
  assert(role.includes('resources: ["pods"]'));
  assert(role.includes('resourceNames:'));
  assert(!role.includes('mtls-ca') && !role.includes('*'));
  const upgrade = render([...args, '--is-upgrade']);
  assert.equal(upgrade.status, 0);
  assert(upgrade.stdout.includes('--mode=upgrade'));
  assert.equal(upgrade.stdout.split('mountPath: /var/run/seed').length, 2);
  assert(upgrade.stdout.includes('name: "runloom-service-trust"'));
  assert(
    !upgrade.stdout
      .split(/\n---\n/)
      .filter((d) => d.includes('kind: CronJob'))
      .some((d) => d.includes('/var/run/seed')),
  );
});

test('token rotation cadence, configuration and mTLS-independent deployment', () => {
  const config = ['--set', 'serviceTokenRotation.enabled=true'];
  const fresh = render(config);
  assert.equal(fresh.status, 0);
  assert(fresh.stdout.includes('schedule: "0 */8 * * *"'));
  assert(fresh.stdout.includes('concurrencyPolicy: Forbid'));
  assert(!fresh.stdout.includes('mtls-rotator'));
  assert(
    render([...config, '--set', 'serviceTokenRotation.suspend=true']).stdout.includes(
      'suspend: true',
    ),
  );
  const custom = render([
    ...config,
    '--set-string',
    'serviceTokenRotation.rotationSchedule=5 * * * *',
  ]);
  assert.equal(custom.status, 0);
  assert(custom.stdout.includes('schedule: "5 * * * *"'));
  for (const value of [
    'rotationIntervalDays=15',
    'renewBeforeDays=0',
    'gracePeriodHours=360',
    'reloadIntervalSeconds=0',
    'rotationSchedule=invalid',
  ]) {
    assert.notEqual(render([...config, '--set', 'serviceTokenRotation.' + value]).status, 0);
  }
});
