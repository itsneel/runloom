import test from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { readFileSync, readdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
const cwd = fileURLToPath(new URL('../../', import.meta.url));

function render(chart = 'runloom', args = [], success = true) {
  const result = spawnSync('helm', ['template', chart, `charts/${chart}`, ...args], {
    cwd,
    encoding: 'utf8',
  });
  assert.equal(
    result.status === 0,
    success,
    'Chart validation mismatch; potentially sensitive rendered output withheld',
  );
  return result.stdout;
}
test('the bundled ingress dependency matches the chart and lockfile', () => {
  const chart = 'charts/runloom-ingress';
  // Helm can exit successfully even when it reports a missing or wrong version.
  const list = execFileSync('helm', ['dependency', 'list', chart], { cwd, encoding: 'utf8' });
  const row = list
    .split('\n')
    .find((line) => line.startsWith('nginx-ingress'))
    ?.trim()
    .split(/\s+/);
  assert.equal(row?.[3], 'ok', list);
  const version = row[1];
  const lock = readFileSync(cwd + chart + '/Chart.lock', 'utf8');
  assert(
    lock.split('\n').some((line) => line.trim() === 'version: ' + version),
    'Update Chart.lock to match Chart.yaml',
  );
  const archives = readdirSync(cwd + chart + '/charts').filter((name) =>
    name.startsWith('nginx-ingress-'),
  );
  assert.deepEqual(archives, [`nginx-ingress-${version}.tgz`]);
});
test('controller and app ingress default off; the app never owns a controller', () => {
  assert.equal(render('runloom-ingress').trim(), '');
  const app = render();
  assert(!/^kind: Ingress$/m.test(app));
  assert(!/^kind: (IngressClass|ClusterRole|ClusterRoleBinding)$/m.test(app));
  assert(app.includes('proxy_set_header X-Forwarded-Proto http;'));
  assert(app.includes('proxy_set_header Host localhost:4200;'));
  assert(app.includes('proxy_set_header X-Forwarded-Port 4200;'));
});
test('optional pinned F5 controller has its own non-default class and no snippets', () => {
  const text = render('runloom-ingress', ['--set', 'nginx.enabled=true']);
  const chart = execFileSync('helm', ['show', 'chart', 'charts/runloom-ingress'], {
    cwd,
    encoding: 'utf8',
  });
  const version = chart.match(/^appVersion: (\S+)$/m)?.[1];
  assert.match(version, /^\d+\.\d+\.\d+$/);
  const image = text.match(/\bimage:\s+["']?nginx\/nginx-ingress:([^"'\s]+)/)?.[1];
  assert.equal(image, version, 'The controller image must match the ingress chart appVersion');
  assert(text.includes('kind: IngressClass'));
  assert(text.includes('name: runloom-nginx'));
  assert(text.includes('-enable-custom-resources=false'));
  assert(text.includes('-enable-snippets=false'));
  assert(text.includes('-enable-telemetry-reporting=false'));
  assert(!text.includes('is-default-class: "true"'));
  assert(!text.includes('PersistentVolumeClaim'));
});
test('both databases support bundled or external controller classes and TLS', () => {
  for (const driver of ['mongodb', 'postgres']) {
    for (const mode of ['local', 'external']) {
      const text = render('runloom', [
        '-f',
        `charts/runloom/values-ingress-${mode}.yaml`,
        '--set',
        `database.driver=${driver}`,
      ]);
      assert(text.includes('host: "studio.runloom.dev"'));
      assert(text.includes(`ingressClassName: "${mode === 'local' ? 'runloom-nginx' : 'nginx'}"`));
      assert(text.includes('secretName: runloom-local-tls'));
      assert(text.includes('proxy_set_header X-Forwarded-Proto https;'));
      assert(text.includes('proxy_set_header Host studio.runloom.dev;'));
      assert(text.includes('proxy_set_header X-Forwarded-Port 443;'));
      assert(!text.includes('proxy_set_header X-Forwarded-Proto $scheme'));
      assert(!text.includes('$http_x_forwarded_proto'));
      assert(!/^kind: IngressClass$/m.test(text));
    }
  }
});
test('externally managed routes create no ingress but retain the independent public origin', () => {
  const text = render('runloom', ['-f', 'charts/runloom/values-routing-external.yaml']);
  assert(!/^kind: Ingress$/m.test(text));
  assert(text.includes('https://studio.runloom.dev/auth/realms/runloom'));
  assert(text.includes('proxy_set_header X-Forwarded-Proto https;'));
});
test('other ingress classes and controller-specific annotations remain configurable', () => {
  const text = render('runloom', [
    '-f',
    'charts/runloom/values-ingress-external.yaml',
    '--set',
    'ingress.className=traefik',
    '--set',
    'ingress.annotations.example=preserved',
  ]);
  assert(text.includes('ingressClassName: "traefik"'));
  assert(text.includes('example: preserved'));
  assert.doesNotMatch(
    text,
    /studio-mcp, port:|RUNLOOM_MCP_STUDIO_HOST|port: 8084|path: \/api\/v1\/mcp/,
  );
  const explicit = render('runloom', [
    '-f',
    'charts/runloom/values-ingress-external.yaml',
    '--set',
    'ingress.className=traefik,ingress.controller.namespace=edge,ingress.controller.podLabels.app=traefik',
  ]);
  assert.match(explicit, /path: \/api\/v1\/mcp/);
  assert.match(explicit, /RUNLOOM_MCP_STUDIO_HOST: studio.runloom.dev/);
  assert.match(explicit, /app: traefik/);
});
test('only the Studio ingress controller is selected for the MCP port', () => {
  const policy = (...args) =>
    render('runloom', [...args, '-s', 'templates/studio-mcp-policy.yaml']);
  const local = policy('-f', 'charts/runloom/values-ingress-local.yaml');
  assert.match(local, /kubernetes.io\/metadata.name: "?runloom-ingress"?/);
  assert.match(local, /app.kubernetes.io\/instance: runloom-ingress/);
  assert.match(local, /app.kubernetes.io\/name: nginx/);
  assert.match(local, /port: 8084/);
  assert.doesNotMatch(local, /component: ui/);
  const external = policy('-f', 'charts/runloom/values-ingress-external.yaml');
  assert.match(external, /kubernetes.io\/metadata.name: "?ingress-nginx"?/);
  assert.match(external, /app.kubernetes.io\/component: controller/);
  assert.doesNotMatch(policy(), /port: 8084/);
  const custom = policy(
    '--set',
    'ingress.controller.namespace=private-edge,ingress.controller.podLabels.app=private-proxy',
  );
  assert.match(custom, /namespaceSelector:[\s\S]*metadata.name: "?private-edge"?/);
  assert.match(custom, /podSelector:[\s\S]*app: private-proxy/);
  assert.match(custom, /port: 8084/);
  assert.doesNotMatch(custom, /ingress-nginx/);
  for (const setting of [
    'ingress.controller.namespace=edge',
    'ingress.controller.podLabels.app=test',
  ]) {
    render('runloom', ['--set', setting], false);
  }
});

test('invalid public origins and mismatched ingress auth/TLS configuration fail closed', () => {
  for (const setting of [
    'ingress.className=',
    'auth.publicURL=https://different.example',
    'auth.publicURL=http://studio.runloom.dev',
    'ingress.tls[0].hosts[0]=different.example',
  ]) {
    render('runloom', ['-f', 'charts/runloom/values-ingress-local.yaml', '--set', setting], false);
  }
  for (const url of [
    'https://user:password@studio.runloom.dev',
    'https://studio.runloom.dev?x=y',
    'https://studio.runloom.dev;injected',
    'https://studio.runloom.dev/path',
    'https://studio.runloom.dev\ninvalid',
  ]) {
    render('runloom', ['--set-string', `auth.publicURL=${url}`], false);
  }
});

const hostedBundle = [
  '-f',
  'charts/runloom/values-production.yaml',
  '--set',
  'keycloak.enabled=true,keycloak.existingSecret=kc-passwords',
];

function studioProxy(args) {
  return render('runloom', args).split('  default.conf: |\n')[1].split('\n---')[0];
}

test('public Keycloak routes serve Studio and consumers without exposing administrative APIs', () => {
  for (const args of [
    [],
    hostedBundle,
    ['-f', 'charts/runloom/values-ingress-local.yaml'],
    ['--set', 'service.uiType=LoadBalancer'],
  ]) {
    const proxy = studioProxy(args);
    const routes = proxy.match(/map \$uri \$keycloak_allowed \{([^}]+)\}/)?.[1];
    assert.ok(routes, 'Keycloak needs an explicit route policy');
    assert.match(routes, /default 0;/);
    assert.match(proxy, /if \(\$keycloak_allowed = 0\) \{ return 404; \}/);
    assert.match(proxy, /proxy_pass http:\/\/runloom-keycloak:8080\/auth\/;/);
    const allowed = [...routes.matchAll(/~(\S+) 1;/g)].map(([, path]) => new RegExp(path));
    const realm = '/auth/realms/runloom/';
    for (const path of [
      '/auth/resources/hash/login/runloom/css/login.css',
      realm + 'broker/google/endpoint',
      realm + 'login-actions/reset-credentials',
      realm + 'login-actions/action-token',
      realm + 'account/',
      realm + 'account/sessions/devices',
      realm + 'account/credentials',
      ...['auth', 'token', 'certs', 'logout', 'registrations', '3p-cookies/step1.html'].map(
        (path) => realm + 'protocol/openid-connect/' + path,
      ),
    ]) {
      assert.ok(
        allowed.some((rule) => rule.test(path)),
        path,
      );
    }
    for (const path of [
      '/auth/',
      '/auth/admin/master/console/',
      '/auth/admin/realms/runloom/users',
      '/auth/realms/master/protocol/openid-connect/token',
      '/auth/realms/other/protocol/openid-connect/token',
      '/auth/metrics',
      '/auth/health/ready',
      realm + '.well-known/openid-configuration',
      realm + 'clients-registrations/openid-connect',
      realm + 'protocol/openid-connect/token/introspect',
      realm + 'account/..;/admin',
      realm + 'login-actions/%2e%2e/other',
    ]) {
      assert.ok(!allowed.some((rule) => rule.test(path)), path);
    }
    if (args.length) assert.doesNotMatch(proxy, /keycloak_local_admin/);
    else
      assert.match(
        proxy,
        /map \$remote_addr \$keycloak_local_admin \{\s*default 0;\s*127.0.0.1 1;/,
      );
  }
});

test('only an explicit Studio opt-in exposes bundled administration and master sign-in', () => {
  const toggle = 'auth.keycloakAdminAccess.enabled';
  const args = [...hostedBundle, '--set', toggle + '=true'];
  const admin = [
    '/auth/admin/',
    '/auth/admin/master/console/',
    '/auth/admin/realms/runloom/users',
    '/auth/realms/master/protocol/openid-connect/auth',
    '/auth/realms/master/protocol/openid-connect/token',
    '/auth/realms/master/protocol/openid-connect/login-status-iframe.html/init',
    '/auth/realms/master/login-actions/authenticate',
  ];
  for (const enabled of [false, true]) {
    const proxy = studioProxy(enabled ? args : [...hostedBundle, '--set', toggle + '=false']);
    const routes = proxy.match(/map \$uri \$keycloak_allowed \{([^}]+)\}/)[1];
    const rules = [...routes.matchAll(/~(\S+) 1;/g)].map(([, path]) => new RegExp(path));

    const allows = (path) => rules.some((rule) => rule.test(path));
    for (const path of admin) assert.equal(allows(path), enabled, path);
    for (const path of [
      '/auth/administrator/',
      '/auth/realms/runloom/.well-known/openid-configuration',
      '/auth/realms/master/clients-registrations/openid-connect',
      '/auth/realms/other/protocol/openid-connect/token',
      '/auth/metrics',
      '/auth/health/ready',
    ]) {
      assert.equal(allows(path), false, path);
    }
  }

  const consumer = render('runloom', [
    ...args,
    '--set',
    'consumerIngress.enabled=true,consumerIngress.host=api.example.com',
    '--show-only',
    'templates/consumer-ingress.yaml',
  ]);
  assert.deepEqual(
    [...consumer.matchAll(/- path: (.*)/g)].map(([, path]) => path),
    ['/api/v1/workflows', '/api/v1/runs'],
  );
  const external = studioProxy([
    '-f',
    'charts/runloom/values-production.yaml',
    '--set',
    toggle + '=true',
  ]);
  assert.doesNotMatch(external, /location \/auth\/|keycloak_allowed/);
  render('runloom', [...hostedBundle, '--set-string', toggle + '=false'], false);
});

test('bundled Keycloak gets the configured origin and only the immediate peer address', () => {
  for (const [args, origin, port] of [
    [[], 'http://localhost:4200', '4200'],
    [hostedBundle, 'https://runloom.example.com', '443'],
    [
      [...hostedBundle, '--set', 'auth.publicURL=https://runloom.example.com:8443'],
      'https://runloom.example.com:8443',
      '8443',
    ],
  ]) {
    const proxy = studioProxy(args).split('location /auth/ {')[1].split('\n      }')[0];
    const headers = Object.fromEntries(
      [...proxy.matchAll(/proxy_set_header (\S+) ([^;]+);/g)].map(([, key, value]) => [key, value]),
    );
    const url = new URL(origin);
    assert.equal(headers.Host, url.host);
    assert.equal(headers['X-Forwarded-Host'], url.host);
    assert.equal(headers['X-Forwarded-Port'], port);
    assert.equal(headers['X-Forwarded-Proto'], url.protocol.slice(0, -1));
    for (const key of ['X-Real-IP', 'X-Forwarded-For']) assert.equal(headers[key], '$remote_addr');
    for (const key of ['Forwarded', 'X-Forwarded-Prefix', 'X-Forwarded-Ssl'])
      assert.equal(headers[key], '""');
  }
});

test('an upgrade that changes only the proxy exposure rolls the Studio pod', () => {
  function checksum(args) {
    const ui = render('runloom', ['--is-upgrade', ...args])
      .split('\n---\n')
      .find((doc) => doc.includes('kind: Deployment\n') && doc.includes('  name: runloom-ui\n'));
    return ui.match(/checksum\/config: ([a-f0-9]+)/)[1];
  }
  assert.notEqual(checksum([]), checksum(['--set', 'service.uiType=LoadBalancer']));
});
