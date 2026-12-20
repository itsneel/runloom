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
