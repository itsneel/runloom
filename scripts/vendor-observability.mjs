// Explicit maintainer operation; never called by normal builds or Dockerfiles.
// Builds local release archives, then pins independent vendored consumers.
import { mkdtemp, mkdir, cp, readFile, writeFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { execFileSync, spawnSync } from 'node:child_process';
const root = fileURLToPath(new URL('../', import.meta.url));
const versions = { 'go-auth': 'v0.1.6', 'go-observability': 'v0.2.4' };
const tmp = await mkdtemp(resolve(tmpdir(), 'runloom-sdk-release-'));

const run = (cmd, args, cwd, env = process.env) => {
  const r = spawnSync(cmd, args, { cwd, env, stdio: 'inherit' });
  if (r.status !== 0) throw new Error(`${cmd} failed`);
};
try {
  for (const [name, version] of Object.entries(versions)) {
    const module = `github.com/itsneel/runloom/sdk/${name}`;
    const staged = resolve(tmp, 'stage', module + '@' + version),
      dest = resolve(tmp, 'proxy', module, '@v');
    await cp(resolve(root, 'sdk', name), staged, {
      recursive: true,
      filter: (p) => !p.split('/').some((v) => ['vendor', '.git', 'bin'].includes(v)),
    });
    await mkdir(dest, { recursive: true });
    await writeFile(resolve(dest, version + '.mod'), await readFile(resolve(staged, 'go.mod')));
    await writeFile(
      resolve(dest, version + '.info'),
      JSON.stringify({
        Version: version,
        Time: name === 'go-observability' ? '2026-10-20T00:00:00Z' : '2026-10-14T00:00:00Z',
      }),
    );
    await writeFile(resolve(dest, 'list'), version + '\n');
    // Go's VCS module archives omit directory entries, which affect go.sum hashes.
    run(
      'zip',
      ['-qrD', resolve(dest, version + '.zip'), module + '@' + version],
      resolve(tmp, 'stage'),
    );
  }
  const env = {
    ...process.env,
    GOWORK: 'off',
    GONOSUMDB: 'github.com/itsneel/runloom/sdk/*',
    GOPROXY: `file://${tmp}/proxy,https://proxy.golang.org`,
    GOMODCACHE: resolve(tmp, 'cache'),
  };
  for (const project of [
    'server/auth',
    'server/workflows',
    'server/management',
    'server/gateway',
    'server/assistant',
    'tools/runloom-operator',
  ]) {
    const dir = resolve(root, project);
    const { Require = [] } = JSON.parse(
      execFileSync('go', ['mod', 'edit', '-json'], {
        cwd: dir,
        env,
        encoding: 'utf8',
      }),
    );
    for (const [name, version] of Object.entries(versions)) {
      const module = `github.com/itsneel/runloom/sdk/${name}`;
      if (Require.some((pin) => pin.Path === module))
        run('go', ['mod', 'edit', `-require=${module}@${version}`], dir, env);
    }
    if (project === 'tools/runloom-operator') {
      // vaultstore is released only as part of the vendored operator.
      const mod = resolve(tmp, 'operator.mod');
      const file = '-modfile=' + mod;
      const workflows = 'github.com/itsneel/runloom/workflows';
      await cp(resolve(dir, 'go.mod'), mod);
      await cp(resolve(dir, 'go.sum'), resolve(tmp, 'operator.sum'));
      run(
        'go',
        ['mod', 'edit', file, '-replace=' + workflows + '=' + resolve(root, 'server/workflows')],
        dir,
        env,
      );
      run('go', ['mod', 'tidy', file], dir, env);
      run('go', ['mod', 'edit', file, '-dropreplace=' + workflows], dir, env);
      await cp(mod, resolve(dir, 'go.mod'));
      await cp(resolve(tmp, 'operator.sum'), resolve(dir, 'go.sum'));
    } else {
      run('go', ['mod', 'tidy'], dir, env);
    }
  }
  run('sh', ['scripts/vendor-go.sh'], root, env);
} finally {
  run('go', ['clean', '-modcache'], root, {
    ...process.env,
    GOMODCACHE: resolve(tmp, 'cache'),
  });
  await rm(tmp, { recursive: true, force: true });
}
