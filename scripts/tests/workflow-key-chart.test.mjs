import test from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { readFileSync } from 'node:fs';

const root = fileURLToPath(new URL('../../', import.meta.url));

function render(args = []) {
  const result = spawnSync('helm', ['template', 'vault-check', 'charts/runloom', ...args], {
    cwd: root,
    encoding: 'utf8',
  });
  // Never include rendered Secrets in test output, including failure diagnostics.
  assert.ok(result.status === 0, 'Helm rendering failed');
  return result.stdout;
}

function verifyMounts(rendered, expectedName) {
  const deployments = rendered.split(/\n---\n/).filter((doc) => /^kind: Deployment$/m.test(doc));
  assert.ok(deployments.length >= 5);
  assert.equal(
    deployments.filter((doc) => /name: vault-check-runloom-(workflows|worker)\n/.test(doc)).length,
    2,
  );
  for (const doc of deployments) {
    const backend = /name: vault-check-runloom-(workflows|worker)\n/.test(doc);
    assert.equal(
      doc.includes('name: RUNLOOM_CONFIG_FILE'),
      /name: vault-check-runloom-(api|auth|workflows|management|assistant|worker)\n/.test(doc),
    );
    assert.equal(doc.includes('name: workflow-secrets'), backend && !!expectedName);
    if (backend && expectedName) {
      assert.ok(doc.includes(`secretName: ${expectedName}`));
      assert.ok(
        /name: workflow-secrets\s+mountPath: \/var\/run\/runloom-workflow-secrets\s+readOnly: true/.test(
          doc,
        ),
      );
      assert.ok(/secretName: [^\n]+\s+defaultMode: 0440/.test(doc));
      assert.ok(
        rendered.includes(
          'RUNLOOM_SECRETS_KEY_FILE: /var/run/runloom-workflow-secrets/encryption-key',
        ),
      );
    }
  }
}
test('development creates a retained 32-byte key mounted only into Workflows and worker', () => {
  const rendered = render();
  const key = rendered
    .split(/\n---\n/)
    .find((doc) => doc.includes('# Source: runloom/templates/workflow-key.yaml'));
  assert.ok(key, 'development key resource missing');
  assert.ok(key.includes('helm.sh/resource-policy: keep'));
  const encoded = key.match(/"encryption-key": "([A-Za-z0-9+/=]+)"/)?.[1];
  assert.ok(
    encoded && Buffer.from(encoded, 'base64').length === 32,
    'key must be exactly 32 bytes',
  );
  verifyMounts(rendered, 'vault-check-runloom-workflow-key');
});

test('connected upgrades refuse to silently replace a missing key on existing installations', () => {
  const source = readFileSync(
    new URL('../../charts/runloom/templates/workflow-key.yaml', import.meta.url),
    'utf8',
  );
  assert.ok(source.includes('lookup "apps/v1" "Deployment"'));
  assert.ok(source.includes('refusing to generate a replacement key'));
});
test('an explicit key overrides automatic provisioning; hosted defaults never generate keys', () => {
  for (const args of [[], ['-f', 'charts/runloom/values-production.yaml']]) {
    const rendered = render([
      ...args,
      '--set',
      'workflowSecrets.existingSecret=operator-key',
      '--set',
      'workflowSecrets.secretKey=custom-key',
    ]);
    assert.ok(!rendered.includes('# Source: runloom/templates/workflow-key.yaml'));
    verifyMounts(rendered, 'operator-key');
    assert.equal((rendered.match(/key: custom-key/g) || []).length, 2);
  }
  const hosted = render(['-f', 'charts/runloom/values-production.yaml']);
  assert.ok(!hosted.includes('# Source: runloom/templates/workflow-key.yaml'));
  verifyMounts(hosted, 'runloom-vault-key');
});

test('external secrets emit provider references, retain an immutable key and share its mount', () => {
  for (const hosted of [false, true]) {
    const rendered = render([
      ...(hosted ? ['-f', 'charts/runloom/values-production.yaml'] : []),
      '--set',
      'workflowSecrets.existingSecret=',
      '--set',
      'workflowSecrets.externalSecret.enabled=true',
      '--set',
      'workflowSecrets.externalSecret.targetName=externally-managed-key',
      '--set',
      'workflowSecrets.externalSecret.secretStoreRef.name=platform-store',
      '--set',
      'workflowSecrets.externalSecret.secretStoreRef.kind=SecretStore',
      '--set',
      'workflowSecrets.externalSecret.remoteRef.key=runloom/vault',
      '--set',
      'workflowSecrets.externalSecret.remoteRef.property=key',
    ]);
    assert.ok(!rendered.includes('# Source: runloom/templates/workflow-key.yaml'));
    const external = rendered.split(/\n---\n/).find((doc) => doc.includes('kind: ExternalSecret'));
    assert.ok(external);
    for (const fragment of [
      'apiVersion: external-secrets.io/v1',
      'refreshPolicy: CreatedOnce',
      'creationPolicy: Orphan',
      'deletionPolicy: Retain',
      'immutable: true',
      'name: "platform-store"',
      'kind: "SecretStore"',
      'key: "runloom/vault"',
      'property: "key"',
      'decodingStrategy: "Base64"',
    ])
      assert.ok(external.includes(fragment), fragment);
    verifyMounts(rendered, 'externally-managed-key');
  }
});

test('external mode fails for missing references, ambiguous ownership and invalid decoding', () => {
  const base = ['--set', 'workflowSecrets.externalSecret.enabled=true'];
  for (const args of [
    base,
    [...base, '--set', 'workflowSecrets.externalSecret.secretStoreRef.name=store'],
    [...base, '--set', 'workflowSecrets.existingSecret=other-key'],
    [...base, '--set', 'workflowSecrets.externalSecret.remoteRef.decodingStrategy=Auto'],
    [...base, '--set', 'workflowSecrets.externalSecret.secretStoreRef.kind=Invalid'],
  ]) {
    const result = spawnSync('helm', ['template', 'check', 'charts/runloom', ...args], {
      cwd: root,
      encoding: 'utf8',
    });
    assert.ok(result.status !== 0, 'invalid external secret configuration accepted');
  }
});

test('recovery policy requires opt-in and keeps reset and vault permissions separate', () => {
  assert.ok(!render().includes('name: vault-check-recovery'));
  const policy = render([
    '--set',
    'operator.recovery.enabled=true,operator.recovery.vaultRotation=true',
    '--set',
    'images.operator.repository=registry.test/operator,images.operator.tag=release,images.operator.pullPolicy=Never',
    '--show-only',
    'templates/recovery.yaml',
  ]);
  assert.ok(policy.includes('operatorImage: "registry.test/operator:release"'));
  assert.ok(policy.includes('operatorPullPolicy: "Never"'));
  assert.match(policy, /vault: "true"/);
  assert.match(policy, /users: "false"/);
  assert.match(policy, /realm: "runloom"/);
  assert.doesNotMatch(policy, /kind: (Job|Secret|Role|RoleBinding)/);
});

const rotate = [
  'workflowSecrets.externalSecret.enabled=true',
  'workflowSecrets.externalSecret.secretStoreRef.name=store',
  'workflowSecrets.externalSecret.remoteRef.key=keys/old',
  'workflowSecrets.rotation.enabled=true',
  'workflowSecrets.rotation.backupRef=snapshot-23',
  'workflowSecrets.rotation.targetName=vault-v2',
  'workflowSecrets.rotation.remoteRef.key=keys/new',
].flatMap((v) => ['--set', v]);

test('provider rotation gates all writers on the verified keyring', () => {
  const docs = render([
    ...rotate,
    '--set',
    'webhooks.enabled=true,webhooks.worker.dedicated=true',
    '--set',
    'executionSecurity.existingKeyringSecret=previous-ring',
  ]).split(/\n---\n/);
  assert.equal(docs.filter((d) => d.includes('kind: ExternalSecret')).length, 2);
  const job = docs.find((d) => d.includes('kind: Job') && d.includes('rotate-external'));
  assert.ok(job);
  for (const name of ['vault-check-runloom-workflow-key', 'vault-v2', 'previous-ring']) {
    assert.ok(job.includes('name: "' + name + '"'));
  }
  const writers = docs.filter((d) => d.includes('name: workflow-secrets'));
  assert.equal(writers.length, 3);
  for (const d of writers) {
    assert.match(d, /type: Recreate/);
    assert.match(d, /secretName: vault-v2-ring\s/);
    assert.match(d, /secretName: vault-v2\s/);
    assert.doesNotMatch(d, /secretName: previous-ring/);
  }
  assert.ok(docs.some((d) => d.includes('resourceNames: ["vault-v2-ring"]')));
});

test('provider rotation rejects aliasing and invalid references', () => {
  for (const override of [
    'workflowSecrets.rotation.remoteRef.key=keys/old',
    'workflowSecrets.rotation.remoteRef.key=',
    'workflowSecrets.externalSecret.enabled=false',
    'workflowSecrets.rotation.targetName=vault-check-runloom-workflow-key',
    'workflowSecrets.rotation.remoteRef.decodingStrategy=Auto',
    'operator.recovery.enabled=true,operator.recovery.vaultRotation=true',
  ]) {
    const result = spawnSync(
      'helm',
      ['template', 'vault-check', 'charts/runloom', ...rotate, '--set', override],
      { cwd: root },
    );
    assert.notEqual(result.status, 0, override);
  }
});

test('finalization keeps the verified keyring and provider target without a migration job', () => {
  const rendered = render([
    ...rotate,
    '--set',
    'workflowSecrets.rotation.enabled=false,workflowSecrets.externalSecret.remoteRef.key=keys/new',
    '--set',
    'workflowSecrets.externalSecret.targetName=vault-v2,executionSecurity.existingKeyringSecret=vault-v2-ring',
  ]);
  verifyMounts(rendered, 'vault-v2');
  assert.ok(!rendered.includes('rotate-external'));
  assert.match(rendered, /kind: ExternalSecret\s+metadata:\s+name: vault-v2\s/);
  assert.match(rendered, /secretName: vault-v2-ring/);
});

const generated = [
  'workflowSecrets.externalSecret.enabled=true',
  'workflowSecrets.externalSecret.secretStoreRef.name=store',
  'workflowSecrets.externalSecret.remoteRef.key=keys/old',
  'workflowSecrets.rotation.enabled=true',
  'workflowSecrets.rotation.remoteRef.key=keys/new',
].flatMap((v) => ['--set', v]);

function target(manifest) {
  const name = manifest.match(/--target=([a-z0-9-]+)"/)?.[1];
  assert.ok(name && name.length <= 50);
  return name;
}

test('generated targets are stable on retries and shared by all rotation resources', () => {
  const manifest = render(generated);
  const name = target(manifest);
  assert.doesNotMatch(manifest, /^  backup:/m);
  assert.ok(manifest.includes('name: ' + name + '-rotate'));
  assert.ok(manifest.includes('name: "' + name + '"'));
  assert.ok(manifest.includes('id: "provider-' + name + '"'));
  assert.ok(manifest.includes('runloom.io/vault-rotation: "' + name + '"'));
  verifyMounts(manifest, name);
  assert.ok(manifest.includes('secretName: ' + name + '-ring'));
  assert.equal(target(render([...generated, '--is-upgrade'])), name);
  const recorded = render([...generated, '--set', 'workflowSecrets.rotation.backupRef=backup-7']);
  assert.equal(target(recorded), name);
  assert.match(recorded, /backup: "backup-7"/);
  for (const change of [
    'workflowSecrets.rotation.remoteRef.key=keys/another',
    'workflowSecrets.rotation.remoteRef.property=another',
    'workflowSecrets.externalSecret.secretStoreRef.name=other',
  ]) {
    assert.notEqual(target(render([...generated, '--set', change])), name);
  }
});

test('promoting an automatic target preserves both mounts across the next rotation', () => {
  const name = target(render(generated));
  const promoted = [
    ...generated,
    '--set',
    'workflowSecrets.rotation.enabled=false',
    '--set',
    'workflowSecrets.externalSecret.rotated=true,workflowSecrets.externalSecret.remoteRef.key=keys/new',
  ];
  const final = render(promoted);
  verifyMounts(final, name);
  assert.ok(final.includes('secretName: ' + name + '-ring'));
  assert.ok(final.includes('RUNLOOM_PAYLOAD_KEYRING_FILE'));
  assert.ok(!final.includes('rotate-external'));
  const again = render([
    ...promoted,
    '--set',
    'workflowSecrets.rotation.enabled=true,workflowSecrets.rotation.remoteRef.key=keys/third',
  ]);
  assert.notEqual(target(again), name);
  assert.ok(again.includes('name: "' + name + '-ring"'));
  assert.ok(again.includes('--previous=true'));
});

test('workstation recovery can still stage explicit execution keys after a provider rotation', () => {
  const staged = render([
    ...generated,
    '--set',
    'workflowSecrets.rotation.enabled=false,workflowSecrets.externalSecret.rotated=true',
    '--set',
    'executionSecurity.existingKeyringSecret=manual-stage,executionSecurity.keyringSecretKey=stage.json',
  ]);
  assert.match(staged, /secretName: manual-stage/);
  assert.match(staged, /key: "stage.json"/);
});
