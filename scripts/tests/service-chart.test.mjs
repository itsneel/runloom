import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { execFileSync, spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../../', import.meta.url));

function render(settings = [], success = true) {
  const result = spawnSync('helm', ['template', 'split', 'charts/runloom', ...settings], {
    cwd: root,
    encoding: 'utf8',
  });
  // Rendered manifests can contain generated keys: do not log them on failure.
  assert.equal(result.status === 0, success, 'Unexpected Helm validation result');
  return result.stdout;
}

function deployment(manifest, component) {
  const doc = manifest
    .split(/\n---\n/)
    .find(
      (doc) =>
        doc.includes('kind: Deployment\n') && doc.includes(`  name: split-runloom-${component}\n`),
    );
  assert.ok(doc, `Missing ${component} Deployment`);
  return doc;
}

function config(manifest, component) {
  const doc = manifest
    .split(/\n---\n/)
    .find((doc) => doc.includes('  name: split-runloom-config\n'));
  return doc.split(`  ${component}.yaml: |\n`)[1]?.split(/\n  [a-z]+\.yaml: \|/)[0] || '';
}

test('development Temporal uses the same pinned CLI image as Compose and accepts an override', () => {
  const compose = readFileSync(root + 'compose/compose.yaml', 'utf8');
  const image = compose.match(
    /^  temporal:\s*\n    image: (temporalio\/temporal:\d+\.\d+\.\d+)$/m,
  )?.[1];
  assert.ok(image, 'Pin the Compose Temporal development image to a stable CLI release');

  function temporalImage(settings) {
    const manifest = render(settings);
    const pod = manifest
      .split(/\n---\n/)
      .find(
        (doc) =>
          doc.includes('kind: StatefulSet\n') && doc.includes('  name: split-runloom-temporal\n'),
      );
    return pod?.match(/- name: temporal\s+image: "([^"]+)"/)?.[1];
  }
  assert.equal(temporalImage([]), image);
  const custom = 'registry.example.com/temporal:custom';
  assert.equal(temporalImage(['--set', 'development.temporalImage=' + custom]), custom);
  assert.equal(temporalImage(['-f', 'charts/runloom/values-production.yaml']), undefined);
});

test('MongoDB pool limit is per application, defaults to five and can only be lowered', () => {
  const mongo = ['--set', 'database.driver=mongodb'];
  const key = 'RUNLOOM_MONGODB_MAX_POOL_SIZE';
  const idleKey = 'RUNLOOM_MONGODB_MAX_IDLE_TIME_SECONDS';
  for (const size of [5, 1, 3]) {
    const args = size === 5 ? mongo : [...mongo, '--set', `database.mongodb.maxPoolSize=${size}`];
    const seconds = size === 5 ? 60 : 15;
    if (size !== 5) args.push('--set', `database.mongodb.maxIdleTimeSeconds=${seconds}`);
    const manifest = render(args);
    for (const role of ['auth', 'management', 'workflows', 'worker']) {
      assert.ok(config(manifest, role).includes(`${key}: "${size}"`), role);
      assert.ok(config(manifest, role).includes(`${idleKey}: "${seconds}"`), role);
    }
    assert.ok(!config(manifest, 'api').includes(key));
    const assistant = manifest
      .split('---')
      .find((doc) => doc.includes('RUNLOOM_ASSISTANT_PROVIDER:'));
    assert.ok(assistant?.includes(`${key}: "${size}"`));
    assert.ok(assistant?.includes(`${idleKey}: "${seconds}"`));
    assert.ok(!config(manifest, 'api').includes(idleKey));
  }
  assert.ok(!render().includes(idleKey));
  for (const seconds of [0, 86401, 1.5]) {
    render([...mongo, '--set', `database.mongodb.maxIdleTimeSeconds=${seconds}`], false);
  }
  for (const size of [0, 6, 1.5]) {
    render([...mongo, '--set', `database.mongodb.maxPoolSize=${size}`], false);
  }
  assert.ok(!render().includes(key));
});

test('both database drivers render independently owned deployments and credential mounts', () => {
  for (const driver of ['mongodb', 'postgres']) {
    const manifest = render([
      '--set',
      `database.driver=${driver}`,
      '--set',
      'consumer.provisioning.enabled=true',
      '--set',
      'consumer.provisioning.adminURL=http://keycloak:8080/auth',
      '--set',
      'consumer.provisioning.existingSecret=provisioner',
    ]);
    for (const role of ['auth', 'workflows', 'management', 'worker']) {
      const owner = role === 'worker' ? 'workflows' : role;
      const doc = deployment(manifest, role);
      assert.ok(doc.includes(`image: "runloom-${role}:local"`));
      assert.ok(doc.includes(`command: ["/runloom-${role}"]`));
      assert.ok(doc.includes(`secretName: runloom-${owner}-database`));
      for (const other of ['auth', 'workflows', 'management'].filter((x) => x !== owner))
        assert.ok(!doc.includes(`secretName: runloom-${other}-database`));
      assert.ok(doc.includes(`secretName: runloom-${role}-token`));
      assert.ok(doc.includes('name: runloom-service-trust'));
      assert.ok(doc.includes('path: /readyz'));
      assert.equal(doc.includes('path: /readyz/vault'), ['workflows', 'worker'].includes(role));
      assert.equal(doc.includes('name: provisioner'), role === 'auth');
      assert.equal(doc.includes('name: workflow-secrets'), ['workflows', 'worker'].includes(role));
      const cfg = config(manifest, role);
      assert.ok(cfg.includes(`RUNLOOM_DATABASE_NAME: runloom_${owner}`));
      assert.ok(cfg.includes(`RUNLOOM_DATABASE_DRIVER: ${driver}`));
      assert.equal(cfg.includes('TEMPORAL_ADDRESS:'), ['workflows', 'worker'].includes(role));
      assert.equal(cfg.includes('RUNLOOM_KEYCLOAK_PROVISIONER_SECRET_FILE:'), role === 'auth');
      assert.equal(
        cfg.includes('RUNLOOM_SECRETS_KEY_FILE:'),
        ['workflows', 'worker'].includes(role),
      );
    }
    const gateway = deployment(manifest, 'api');
    assert.ok(gateway.includes('image: "runloom-gateway:local"'));
    assert.ok(gateway.includes('command: ["/runloom-gateway"]'));
    assert.ok(!gateway.includes('secret:'));
    assert.ok(!gateway.includes('name: service-trust'));
    assert.ok(!/DATABASE|TOKEN|SECRET|TEMPORAL/.test(config(manifest, 'api')));
    for (const role of ['ui', 'workflows-ui', 'management-ui', 'platform-ui'])
      assert.ok(!deployment(manifest, role).includes('secret:'));
    assert.ok(
      !manifest.includes('  name: split-runloom-database\n'),
      'Removed shared application database must not be created',
    );
  }
});

test('database bootstrap is a blocking install/upgrade hook with admin access confined to the Job', () => {
  for (const driver of ['mongodb', 'postgres']) {
    const manifest = render([
      '--set',
      `database.driver=${driver}`,
      '--set',
      'databaseSetup.enabled=true',
      '--set',
      'databaseSetup.existingSecret=bootstrap-secret',
      '--set',
      'images.database-setup.tag=bootstrap-test',
    ]);
    const job = manifest
      .split(/\n---\n/)
      .find(
        (doc) =>
          doc.includes('kind: Job\n') && doc.includes('name: split-runloom-database-setup\n'),
      );
    assert.ok(job);
    for (const fragment of [
      'helm.sh/hook: pre-install,pre-upgrade',
      'backoffLimit: 2',
      'activeDeadlineSeconds: 300',
      'ttlSecondsAfterFinished: 86400',
      'automountServiceAccountToken: false',
      'runAsNonRoot: true',
      'defaultMode: 0440',
      'name: "bootstrap-secret"',
      'image: "runloom-database-setup:bootstrap-test"',
    ])
      assert.ok(job.includes(fragment), fragment);
    for (const role of ['auth', 'workflows', 'management'])
      assert.ok(job.includes(`path: ${role}-database-url`));
    assert.ok(!job.includes('database-root-password'));
    assert.ok(!job.includes('mongodb-replica-key'));
    for (const role of ['auth', 'workflows', 'management', 'worker', 'api'])
      assert.ok(!deployment(manifest, role).includes('bootstrap-secret'));
    const cfg = manifest
      .split(/\n---\n/)
      .find((doc) => doc.includes('name: split-runloom-database-setup-config\n'));
    assert.ok(cfg.includes('helm.sh/hook-weight: "-10"'));
    assert.ok(cfg.includes(driver));
  }
  assert.ok(!render().includes('kind: Job\n'));
  render(['--set', 'databaseSetup.enabled=true'], false);
  render(
    [
      '--set',
      'databaseSetup.enabled=true',
      '--set',
      'databaseSetup.existingSecret=bootstrap',
      '--set',
      'splitServices.databases.auth.name=custom_auth',
    ],
    false,
  );
});

test('service scaling overrides are independent and inherit resource defaults', () => {
  const manifest = render([
    '--set',
    'splitServices.auth.replicas=2',
    '--set',
    'splitServices.management.resources.requests.cpu=250m',
  ]);
  assert.ok(deployment(manifest, 'auth').includes('replicas: 2'));
  assert.ok(deployment(manifest, 'workflows').includes('replicas: 1'));
  assert.ok(deployment(manifest, 'workflows').includes('cpu: 100m'));
  assert.ok(deployment(manifest, 'management').includes('cpu: 250m'));
  assert.ok(deployment(manifest, 'management').includes('memory: 128Mi'));
});

test('development identity bounds JVM memory and CPU and permits operator overrides', () => {
  const defaults = deployment(render(), 'keycloak');
  assert.ok(defaults.includes('name: JAVA_OPTS_KC_HEAP, value: "-Xms128m -Xmx384m"'));
  assert.ok(defaults.includes('name: JAVA_OPTS_APPEND, value: "-XX:ActiveProcessorCount=2"'));
  const custom = deployment(
    render([
      '--set-string',
      'development.keycloakJavaOptsHeap=-Xms128m -Xmx512m',
      '--set-string',
      'development.keycloakJavaOptsAppend=-XX:ActiveProcessorCount=1',
    ]),
    'keycloak',
  );
  assert.ok(custom.includes('value: "-Xms128m -Xmx512m"'));
  assert.ok(custom.includes('value: "-XX:ActiveProcessorCount=1"'));
  assert.ok(!render(['-f', 'charts/runloom/values-production.yaml']).includes('JAVA_OPTS_KC_HEAP'));
});

test('hosted renders use external dependencies for both database engines', () => {
  for (const driver of ['mongodb', 'postgres']) {
    const manifest = render([
      '-f',
      'charts/runloom/values-production.yaml',
      '--set',
      `database.driver=${driver}`,
    ]);
    assert.ok(!manifest.includes('kind: StatefulSet'));
    assert.ok(
      config(manifest, 'worker').includes(
        'TEMPORAL_ADDRESS: temporal-frontend.temporal.svc.cluster.local:7233',
      ),
    );
    assert.ok(
      config(manifest, 'auth').includes(
        'RUNLOOM_OIDC_ISSUER: https://accounts.example.com/auth/realms/runloom',
      ),
    );
    assert.ok(config(manifest, 'auth').includes('RUNLOOM_KEYCLOAK_PROVISIONER_SECRET_FILE:'));
  }
  render(
    ['-f', 'charts/runloom/values-production.yaml', '--set', 'consumer.provisioning.enabled=false'],
    false,
  );
});

test('chart rejects monolith keys, missing references, shared credentials and invalid images', () => {
  for (const setting of [
    'splitServices.enabled=false',
    'splitServices.trustConfigMap=',
    'splitServices.databases.auth.existingSecret=',
    'splitServices.databases.auth.secretKey=',
    'splitServices.databases.auth.name=invalid-name',
    'splitServices.databases.management.name=runloom_auth',
    'splitServices.databases.management.existingSecret=runloom-auth-database',
    'splitServices.credentials.worker=runloom-auth-token',
    'splitServices.credentials.auth=',
    'splitServices.auth.replicas=0',
    'images.backend.repository=removed-monolith',
    'database.existingSecret=removed-shared-database',
    ...['auth', 'workflows', 'management', 'gateway'].flatMap((role) => [
      `images.${role}.repository=`,
      `images.${role}.pullPolicy=invalid`,
    ]),
  ])
    render(['--set', setting], false);
});

test('bundled Keycloak defaults to the Compose image and accepts a Helm override', () => {
  const compose = readFileSync(root + 'compose/compose.yaml', 'utf8');
  const image = compose.match(
    /^  keycloak:\s*\n    image: (quay\.io\/keycloak\/keycloak:\d+\.\d+\.\d+(?:-\d+)?)$/m,
  )?.[1];
  assert.equal(image, 'quay.io/keycloak/keycloak:26.8.4');

  const keycloakImage = (settings) =>
    deployment(render(settings), 'keycloak').match(/image: "([^"]+)"/)?.[1];
  assert.equal(keycloakImage([]), image);
  assert.equal(
    keycloakImage([
      '-f',
      'charts/runloom/values-production.yaml',
      '--set',
      'keycloak.enabled=true,keycloak.existingSecret=kc-passwords',
    ]),
    image,
  );
  const override = 'registry.example.com/keycloak:custom';
  assert.equal(keycloakImage(['--set', 'development.keycloakImage=' + override]), override);
});

function importedRealm(manifest) {
  return JSON.parse(manifest.split('runloom-realm.json: |')[1].split('\n---')[0]);
}

test('Compose and development Helm import the same Keycloak realm from the chart', () => {
  const realmPath = root + 'charts/runloom/files/runloom-realm.json';
  const compose = JSON.parse(
    execFileSync(
      'docker',
      [
        'compose',
        '--project-directory',
        root,
        '-f',
        'compose/compose.yaml',
        'config',
        '--format',
        'json',
      ],
      { cwd: root, encoding: 'utf8' },
    ),
  );
  const mount = compose.services.keycloak.volumes.find(
    (v) => v.target === '/opt/keycloak/data/import/runloom-realm.json',
  );
  assert.equal(mount?.type, 'bind');
  assert.equal(mount.source, realmPath);
  assert.equal(mount.read_only, true);
  assert.deepEqual(importedRealm(render()), JSON.parse(readFileSync(realmPath, 'utf8')));
});

test('Keycloak selection controls its realm, database, proxy and issuer independently of Temporal', () => {
  const local = render();
  assert.match(deployment(local, 'keycloak'), /args: \[start, --import-realm\]/);
  const hosted = ['-f', 'charts/runloom/values-production.yaml'];
  const bundled = render([
    ...hosted,
    '--set',
    'keycloak.enabled=true,keycloak.existingSecret=kc-passwords',
  ]);
  assert.match(deployment(bundled, 'keycloak'), /KC_HTTP_ENABLED/);
  assert.match(bundled, /kind: StatefulSet\s+metadata:\s+name: split-runloom-identity-db/);
  assert.match(bundled, /location \/auth\//);
  assert.match(bundled, /"organizationsEnabled": true/);
  const realm = importedRealm(bundled);
  const bootstrapRole = 'runloom-bootstrap-platform-admin';
  assert.ok(realm.roles.client.runloom.some((role) => role.name === bootstrapRole));
  assert.ok(!JSON.stringify(realm.users).includes(bootstrapRole));
  assert.ok(!JSON.stringify(realm.defaultRole || {}).includes(bootstrapRole));
  const adminClients = realm.clients.filter((c) => c.defaultClientScopes?.includes('kc-admin-api'));
  assert.deepEqual(
    adminClients.map((c) => c.clientId),
    ['runloom-provisioner'],
  );
  assert.match(bundled, /helm.sh\/hook: post-install,post-upgrade/);
  assert.match(
    config(bundled, 'auth'),
    /RUNLOOM_KEYCLOAK_ADMIN_URL: http:\/\/split-runloom-keycloak:8080\/auth/,
  );
  assert.doesNotMatch(bundled, /development-only|args: \[start-dev|name: split-runloom-temporal\n/);
  render([...hosted, '--set', 'keycloak.enabled=true'], false);
  const external = render([...hosted, '--set', 'development.enabled=true,keycloak.enabled=false']);
  assert.match(external, /name: split-runloom-temporal\n/);
  assert.doesNotMatch(
    external,
    /name: split-runloom-(keycloak|identity-db|login-theme|realm)\n|location \/auth\//,
  );
  assert.match(config(external, 'auth'), /RUNLOOM_OIDC_ISSUER: https:\/\/accounts.example.com/);
});

test('hosted registration follows the same policy on install and upgrade', () => {
  const hosted = [
    '-f',
    'charts/runloom/values-production.yaml',
    '--set',
    'keycloak.enabled=true,keycloak.existingSecret=kc-passwords',
  ];
  for (const enabled of [false, true]) {
    const settings = enabled ? [...hosted, '--set', 'auth.selfRegistrationEnabled=true'] : hosted;
    const manifest = render([...settings, '--is-upgrade']);
    assert.equal(importedRealm(manifest).registrationAllowed, enabled);
    const settingsJson = manifest.match(/account-settings\.json: (.+)/)[1];
    assert.equal(JSON.parse(JSON.parse(settingsJson)).selfRegistration, enabled);
    assert.ok(manifest.includes(`-s registrationAllowed=${enabled}`));
    assert.equal(config(manifest, 'auth').includes('RUNLOOM_PROVISION_INVITED_USERS'), !enabled);
  }
  assert.equal(importedRealm(render()).registrationAllowed, true);
  const external = render(['-f', 'charts/runloom/values-production.yaml']);
  assert.ok(!external.includes('RUNLOOM_PROVISION_INVITED_USERS'));
});

test('bundled Keycloak reconciles Studio access on provisioned Helm upgrades', () => {
  const hosted = ['-f', 'charts/runloom/values-production.yaml'];
  const local = [
    '--set',
    'consumer.provisioning.enabled=true,consumer.provisioning.existingSecret=local-provisioner,consumer.provisioning.adminURL=http://split-runloom-keycloak:8080/auth',
  ];

  const hook = (settings) =>
    render(['--is-upgrade', ...settings])
      .split(/\n---\n/)
      .find(
        (doc) =>
          doc.includes('kind: Job\n') && doc.includes('name: split-runloom-keycloak-scopes\n'),
      );
  assert.equal(hook([]), undefined, 'Local setup has no provisioner on its initial pass');
  assert.equal(hook(hosted), undefined, 'External realms stay under operator control');
  const production = hook([
    ...hosted,
    '--set',
    'keycloak.enabled=true,keycloak.existingSecret=kc-passwords',
  ]);
  assert.match(production, /kc get client-scopes/);
  assert.match(production, /kc create "clients\/\$studio\/roles"/);
  const job = hook(local);
  assert.match(job, /helm.sh\/hook: post-install,post-upgrade/);
  assert.match(job, /secretKeyRef: \{name: "local-provisioner", key: "client-secret"\}/);
  assert.doesNotMatch(job, /client-scopes|development-only|role-mappings|kc delete/);
  const role = 'runloom-bootstrap-platform-admin';
  assert.ok(job.includes(`name: ROLE, value: "${role}"`));

  // Execute the rendered script with a stand-in for kcadm. All other calls fail.
  const script = job
    .split('args:\n')[1]
    .split('\n          env:')[0]
    .split('\n')
    .slice(1)
    .join('\n')
    .replace(
      /^ +kc\(\).*$/m,
      `
      kc() {
        case "$1 $2" in
          "config credentials") [[ "$*" == *" --secret test-secret" ]] || exit 2 ;;
          "get clients") echo "$STUDIO" ;;
          "get clients/studio-id") echo '{"authenticationFlowBindingOverrides":{"browser":"current"}}' ;;
          "get authentication/flows/current") echo runloom-platform-v1-mock ;;
          "get authentication/flows/runloom-platform-v1-mock/executions")
            printf '%s\\n' '2,conditional-level-of-authentication,REQUIRED' '2,auth-otp-form,REQUIRED' ;;
          "get clients/studio-id/roles") echo "$ROLES" ;;
          "create clients/studio-id/roles") echo "$@" ;;
          *) return 1 ;;
        esac
      }`,
    );

  const run = (roles, studio = 'studio-id') =>
    spawnSync('bash', ['-ec', script], {
      encoding: 'utf8',
      timeout: 3000,
      env: {
        ROLE: role,
        ROLE_DESCRIPTION: 'setup',
        ROLES: roles,
        STUDIO: studio,
        CLIENT_SECRET: 'test-secret\n',
      },
    });
  const missing = run(role + '-other');
  assert.equal(missing.status, 0);
  assert.equal(
    missing.stdout.trim(),
    `create clients/studio-id/roles -r runloom -s name=${role} -s description=setup`,
  );
  const existing = run('other\n' + role);
  assert.equal(existing.status, 0);
  assert.equal(existing.stdout, '');
  for (const studio of ['', 'one\ntwo']) assert.equal(run('', studio).status, 1);
});

test('chart-managed Keycloak can use a separate hosted PostgreSQL database', () => {
  const externalDB =
    'keycloak.database.mode=external,keycloak.database.existingSecret=identity-connection';
  const hosted = render([
    '-f',
    'charts/runloom/values-production.yaml',
    '--set',
    `keycloak.enabled=true,keycloak.existingSecret=bootstrap-admin,keycloak.database.caConfigMap=postgres-ca,${externalDB}`,
  ]);
  const keycloak = deployment(hosted, 'keycloak');
  for (const [name, secret, key] of [
    ['KC_DB_URL', 'identity-connection', 'jdbc-url'],
    ['KC_DB_USERNAME', 'identity-connection', 'username'],
    ['KC_DB_PASSWORD', 'identity-connection', 'password'],
    ['KC_BOOTSTRAP_ADMIN_PASSWORD', 'bootstrap-admin', '"admin-password"'],
  ]) {
    assert.match(
      keycloak,
      new RegExp(`name: ${name}\\s+valueFrom:\\s+secretKeyRef: {name: "${secret}", key: ${key}}`),
    );
  }
  assert.match(keycloak, /name: db-ca, mountPath: \/etc\/keycloak\/db-ca, readOnly: true/);
  assert.match(
    keycloak,
    /configMap:\s+name: "postgres-ca"\s+items: \[\{key: ca.crt, path: ca.crt\}\]/,
  );
  assert.doesNotMatch(hosted, /split-runloom-identity-db/);
  assert.match(hosted, /"organizationsEnabled": true/);

  const local = render(['--set', externalDB]);
  assert.match(local, /name: split-runloom-temporal\n/);
  assert.doesNotMatch(local, /split-runloom-identity-db|name: db-ca/);
  assert.match(
    deployment(render(), 'keycloak'),
    /jdbc:postgresql:\/\/split-runloom-identity-db:5432\/keycloak/,
  );
  for (const invalid of [
    'mode=external',
    'mode=unknown',
    'caConfigMap=postgres-ca',
    'existingSecret=identity-connection',
  ]) {
    render(['--set', `keycloak.database.${invalid}`], false);
  }
});

test('credential limits are independently configurable and rendered for the owning service', () => {
  const limits = [
    ['secrets', 'SECRETS', 'workflows'],
    ['databaseConnections', 'DATABASE_CONNECTIONS', 'workflows'],
    ['slackConnections', 'SLACK_CONNECTIONS', 'workflows'],
    ['storageConnections', 'STORAGE_CONNECTIONS', 'workflows'],
    ['serviceAccounts', 'SERVICE_ACCOUNTS', 'auth'],
  ];
  const defaults = render();
  const custom = render(
    limits.flatMap(([name], i) => ['--set', `credentialLimits.${name}=${i + 2}`]),
  );
  for (const [i, [, key, owner]] of limits.entries()) {
    const field = `RUNLOOM_MAX_${key}_PER_TEAM`;
    assert.ok(config(defaults, owner).includes(`${field}: "512"`));
    assert.ok(config(custom, owner).includes(`${field}: "${i + 2}"`));
    for (const other of ['worker', 'auth', 'workflows', 'management'].filter(
      (role) => role !== owner,
    )) {
      assert.ok(!config(custom, other).includes(field));
    }
  }
  render(['--set', 'credentialLimits.secrets=0'], false);
});

test('workflows defaults to rolling updates and accepts a Recreate override', () => {
  const defaults = render();
  const wfDefault = deployment(defaults, 'workflows');
  assert.match(wfDefault, /replicas: 1/);
  assert.match(wfDefault, /strategy:\n\s+type: RollingUpdate/);
  assert.match(wfDefault, /maxSurge: 1/);
  assert.match(wfDefault, /maxUnavailable: 0/);
  assert.match(deployment(defaults, 'auth'), /strategy:\n\s+type: RollingUpdate/);
  assert.match(deployment(defaults, 'management'), /strategy:\n\s+type: RollingUpdate/);

  const hosted = render(['--is-upgrade', '-f', 'charts/runloom/values-production.yaml']);
  assert.match(deployment(hosted, 'workflows'), /strategy:\n\s+type: RollingUpdate/);

  const recreate = render([
    '--is-upgrade',
    '--set',
    'splitServices.workflows.strategy.type=Recreate',
  ]);
  const wfRecreate = deployment(recreate, 'workflows');
  assert.match(wfRecreate, /strategy:\n\s+type: Recreate/);
  assert.doesNotMatch(wfRecreate, /rollingUpdate:/);
});

test('consumer.runRetentionDays is omitted by default and renders RUNLOOM_CONSUMER_RUN_RETENTION_DAYS to workflows.yaml when set', () => {
  const defaults = render();
  assert.ok(!config(defaults, 'workflows').includes('RUNLOOM_CONSUMER_RUN_RETENTION_DAYS'));
  assert.ok(!defaults.includes('RUNLOOM_CONSUMER_RUN_RETENTION_DAYS'));

  const enabled = render(['--set', 'consumer.runRetentionDays=45']);
  assert.ok(config(enabled, 'workflows').includes('RUNLOOM_CONSUMER_RUN_RETENTION_DAYS: "45"'));
  for (const other of ['auth', 'management', 'worker']) {
    assert.ok(!config(enabled, other).includes('RUNLOOM_CONSUMER_RUN_RETENTION_DAYS'));
  }

  for (const invalid of [
    'consumer.runRetentionDays=0',
    'consumer.runRetentionDays=30',
    'consumer.runRetentionDays=36501',
  ]) {
    render(['--set', invalid], false);
  }
});

test('Auth receives the per-organization team limit including the default team', () => {
  const key = 'RUNLOOM_MAX_TEAMS_PER_ORGANIZATION';
  for (const limit of [5, 1, 12]) {
    const manifest = render(limit === 5 ? [] : ['--set', `organizationLimits.maxTeams=${limit}`]);
    assert.ok(config(manifest, 'auth').includes(`${key}: "${limit}"`));
    for (const other of ['api', 'management', 'worker', 'workflows']) {
      assert.ok(!config(manifest, other).includes(key));
    }
  }
  for (const invalid of [0, -1, 1.5, 'bad']) {
    render(['--set', `organizationLimits.maxTeams=${invalid}`], false);
  }
});
