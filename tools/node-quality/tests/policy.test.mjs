import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import {
  cpSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  symlinkSync,
  writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import test from 'node:test';
import { ESLint } from 'eslint';

const source = resolve(import.meta.dirname, '..');

test('requires visibility on TypeScript classes and leaves JavaScript native', async () => {
  const eslint = new ESLint({ cwd: source });
  const [bad] = await eslint.lintText(
    'class Example { value = 1; constructor(readonly arg: string) {} get x() { return 1; } run() {} }\n',
    { filePath: 'example.ts' },
  );
  assert.equal(
    bad.messages.filter((m) => m.ruleId === '@typescript-eslint/explicit-member-accessibility')
      .length,
    5,
  );
  for (const [filePath, code] of [
    [
      'example.ts',
      'class Example { private value = 1;\n\nprotected constructor(public readonly arg: string) {}\n\npublic run() {} }\n',
    ],
    ['example.js', 'class Example { #value = 1;\n\nrun() {} }\n'],
  ]) {
    const [ok] = await eslint.lintText(code, { filePath });
    assert.deepEqual(ok.messages, []);
  }
});

test('requires a single newline at EOF and spacing before functions and methods', async () => {
  const eslint = new ESLint({ cwd: source, fix: true });
  const [fixed] = await eslint.lintText(
    'const i = 0;\nfunction f() {}\nexport const g = () => i;\nclass A {\n  private a = i;\n  public b() {}\n  protected c() {}\n}\n\n',
    { filePath: 'example.ts' },
  );
  assert.equal(
    fixed.output,
    'const i = 0;\n\nfunction f() {}\n\nexport const g = () => i;\nclass A {\n  private a = i;\n\n  public b() {}\n\n  protected c() {}\n}\n',
  );
});

function fixture(t) {
  const cwd = mkdtempSync(join(tmpdir(), 'runloom-hooks-'));
  t.after(() => rmSync(cwd, { recursive: true, force: true }));
  const env = Object.fromEntries(
    Object.entries(process.env).filter(([key]) => !key.startsWith('GIT_')),
  );
  env.GIT_CONFIG_GLOBAL = '/dev/null';
  env.GIT_CONFIG_NOSYSTEM = '1';

  function run(command, args, status = 0, input = '') {
    const result = spawnSync(command, args, { cwd, env, input, encoding: 'utf8' });
    assert.equal(result.status, status, result.stderr + result.stdout);
    return status ? result.stderr + result.stdout : result.stdout;
  }

  const git = (...args) => run('git', args);

  const write = (name, text) => writeFileSync(join(cwd, name), text);

  const read = (name) => readFileSync(join(cwd, name), 'utf8');
  git('init', '-q');
  cpSync(join(source, '../../lefthook.yml'), join(cwd, 'lefthook.yml'));
  const tools = join(cwd, 'tools/node-quality');
  cpSync(source, tools, {
    recursive: true,
    filter: (file) => file !== join(source, 'node_modules'),
  });
  symlinkSync(join(source, 'node_modules'), join(tools, 'node_modules'), 'dir');
  mkdirSync(join(cwd, 'e2e/catalog'), { recursive: true });
  const catalog = 'echo called > catalog-checked\n';
  write('e2e/catalog/pre-commit', catalog);
  write('.git/hooks/pre-commit', catalog);

  const install = (status) => run('sh', ['tools/node-quality/install-hooks.sh'], status);
  install();
  return { cwd, git, write, read, install, run };
}

test('installation chains the catalog, formats the index and respects custom hooks', (t) => {
  const { git, write, read, install } = fixture(t);
  install();
  write('file.ts', 'class A { private a=1; public b(){return this.a;} }');
  git('add', 'file.ts');
  git('hook', 'run', 'pre-commit');
  assert.equal(read('catalog-checked'), 'called\n');
  assert.equal(
    read('file.ts'),
    'class A {\n  private a = 1;\n\n  public b() {\n    return this.a;\n  }\n}\n',
  );
  assert.equal(git('show', ':file.ts'), read('file.ts'));
  write('.git/hooks/pre-push', 'custom');
  assert.match(install(1), /Keeping custom/);
  assert.equal(read('.git/hooks/pre-push'), 'custom');
});

test('partial staging is preserved and a missing visibility blocks commits and pushes', (t) => {
  const { git, write, read, run } = fixture(t);
  write('file.ts', 'const n=1');
  git('add', 'file.ts');
  write('file.ts', 'const n=2');
  assert.match(run('sh', ['.git/hooks/pre-commit'], 1), /unstaged changes/);
  assert.equal(read('file.ts'), 'const n=2');
  assert.equal(git('show', ':file.ts'), 'const n=1');
  write('file.ts', 'class A { run() {} }\n');
  git('add', 'file.ts');
  assert.match(run('sh', ['.git/hooks/pre-commit'], 1), /explicit-member-accessibility/);
  const head = git(
    '-c',
    'user.name=Test',
    '-c',
    'user.email=test@example.test',
    'commit-tree',
    git('write-tree').trim(),
    '-m',
    'snapshot',
  ).trim();
  write('file.ts', 'const n = 1;\n');
  git('update-ref', 'HEAD', head);
  const input = 'refs/heads/example ' + head + ' refs/heads/example ' + '0'.repeat(40) + '\n';
  assert.match(run('sh', ['.git/hooks/pre-push'], 1, input), /explicit-member-accessibility/);
});

test('Gateway formatting respects partial staging', (t) => {
  const { cwd, git, write, read, run } = fixture(t);
  mkdirSync(join(cwd, 'server/gateway'), { recursive: true });
  const file = 'server/gateway/main.go';
  write('server/gateway/.golangci.yml', 'version: "2"\n');
  write('server/gateway/Makefile', 'LINT := /bin/sh\nfmt:\n\t@:\n');
  write('server/gateway/fmt', 'echo formatted > "$1"\n');
  write(file, 'original');
  git('add', 'server/gateway');
  write(file, 'unstaged');
  assert.match(run('sh', ['.git/hooks/pre-commit'], 1), /unstaged changes/);
  assert.equal(read(file), 'unstaged');
  assert.equal(git('show', ':' + file), 'original');
  write(file, 'original');
  git('hook', 'run', 'pre-commit');
  assert.equal(git('show', ':' + file), 'formatted\n');
});

test('Go hooks isolate module snapshots and leave dependencies alone', (t) => {
  const { cwd, git, write, read, run } = fixture(t);
  const modules = ['sdk/go-auth', 'tools/database-setup', 'e2e/api'];
  for (const dir of modules) {
    mkdirSync(join(cwd, dir, 'vendor'), { recursive: true });
    write(dir + '/.golangci.yml', 'version: "2"\n');
    write(
      dir + '/Makefile',
      'LINT := /bin/sh\nquality:\n\t@grep -q formatted "$(SCOPE)/main.go"\n',
    );
    write(dir + '/fmt', 'echo formatted > "$1"\n');
    write(dir + '/main.go', 'before');
    write(dir + '/vendor/lib.go', 'dependency');
  }
  git('add', ...modules);
  git('-c', 'user.name=Test', '-c', 'user.email=test@example.invalid', 'commit', '-qm', 'test');
  for (const dir of modules) {
    assert.equal(read(dir + '/main.go'), 'formatted\n');
    assert.equal(read(dir + '/vendor/lib.go'), 'dependency');
    write(dir + '/main.go', 'unstaged');
  }
  const head = git('rev-parse', 'HEAD').trim();
  run(
    'sh',
    ['.git/hooks/pre-push'],
    0,
    'refs/heads/test ' + head + ' refs/heads/test ' + '0'.repeat(40) + '\n',
  );
});

test('the first push checks only changes since the fork, including committed content', (t) => {
  const { git, run, write } = fixture(t);

  const commit = (message, ...parents) =>
    git(
      '-c',
      'user.name=Test',
      '-c',
      'user.email=test@example.test',
      'commit-tree',
      git('write-tree').trim(),
      ...parents,
      '-m',
      message,
    ).trim();
  write('old.ts', 'class Old { missing() {} }');
  git('add', 'old.ts');
  const base = commit('base');
  git('update-ref', 'refs/remotes/origin/master', base);
  write('new file.ts', 'const answer = 42;\n');
  git('add', 'new file.ts');
  const head = commit('next', '-p', base);
  git('update-ref', 'HEAD', head);

  const push = (sha) => 'refs/heads/topic ' + sha + ' refs/heads/topic ' + '0'.repeat(40) + '\n';
  write('new file.ts', 'class Broken { missing() {} }');
  run('sh', ['.git/hooks/pre-push'], 0, push(head));
  git('add', 'new file.ts');
  const broken = commit('broken', '-p', head);
  write('new file.ts', 'const answer = 43;\n');
  assert.match(
    run('sh', ['.git/hooks/pre-push'], 1, push(broken)),
    /explicit-member-accessibility/,
  );
});

test('Lefthook restores unstaged changes after formatting a staged hunk', (t) => {
  const { git, write, read } = fixture(t);
  const middle = '\n// separate these edits\n'.repeat(8);
  const start = 'const first = 1;' + middle;
  const end = 'const last = 1;\n';
  write('numbers.ts', start + end);
  git('add', 'numbers.ts');
  git('-c', 'user.name=Test', '-c', 'user.email=test@example.test', 'commit', '-qm', 'base');
  const saved = read('numbers.ts');
  const staged = saved.replace('first = 1', 'first=2');
  write('numbers.ts', staged);
  git('add', 'numbers.ts');
  write('numbers.ts', staged.replace('last = 1', 'last = 2'));
  git('hook', 'run', 'pre-commit');
  assert.equal(git('show', ':numbers.ts'), saved.replace('first = 1', 'first = 2'));
  assert.equal(read('numbers.ts'), saved.replaceAll('= 1', '= 2'));
});

test('a Go push uses the module lint rules on changed packages from the pushed commit', (t) => {
  const { cwd, git, write, run } = fixture(t);
  const dir = 'server/gateway';
  mkdirSync(join(cwd, dir, 'internal/sample'), { recursive: true });
  write(dir + '/.golangci.yml', 'version: "2"\n');
  write(
    dir + '/Makefile',
    'LINT := /bin/sh\nCHANGED_LINES := decorder,funcorder\nquality:\n\t@echo module-checked\n',
  );
  write(
    dir + '/fmt',
    'test "$1" = --diff && test "$2" = ./internal/sample/main.go && test "$#" = 2\n',
  );
  write(
    dir + '/run',
    [
      'set -eu',
      'test "$1" = --enable=decorder,funcorder',
      'grep -q "^+package after" "${2#--new-from-patch=}"',
      'test "$3" = ./internal/sample && test "$#" = 3',
      'grep -qx "package after" internal/sample/main.go',
      'echo packages-checked',
    ].join('\n'),
  );
  const path = dir + '/internal/sample/main.go';

  const commit = (name) => {
    write(path, 'package ' + name + '\n');
    git('add', dir);
    git(
      '-c',
      'user.name=Test',
      '-c',
      'user.email=test@example.test',
      'commit',
      '--no-verify',
      '-qm',
      name,
    );
    return git('rev-parse', 'HEAD').trim();
  };
  const base = commit('before');
  git('update-ref', 'refs/remotes/origin/master', base);
  const head = commit('after');
  write(dir + '/go.mod', 'module example.com/gateway\n');
  const mixed = commit('after');
  rmSync(join(cwd, dir, '.golangci.yml'));
  write(path, 'package unstaged\n');
  const input = 'refs/heads/test ' + head + ' refs/heads/test ' + base + '\n';
  assert.match(run('sh', ['.git/hooks/pre-push'], 0, input), /packages-checked/);
  const output = run('sh', ['.git/hooks/pre-push'], 0, input.replace(head, mixed));
  assert.match(output, /module-checked/);
  assert.match(output, /packages-checked/);
});
