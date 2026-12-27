import { execFileSync, spawnSync } from 'node:child_process';
import { copyFileSync, lstatSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { ESLint } from 'eslint';
import * as prettier from 'prettier';

const root = resolve(import.meta.dirname, '../..');
process.chdir(root);
const mode = process.argv[2] ?? 'check';
// Keep previously installed Runloom hooks working across linked worktrees.
if (mode === 'staged' || mode === 'push') {
  const hook = mode === 'staged' ? 'pre-commit' : 'pre-push';
  const command = join(import.meta.dirname, 'node_modules/.bin/lefthook');
  const result = spawnSync(command, ['run', hook, '--no-auto-install', '--no-tty'], {
    stdio: 'inherit',
  });
  if (result.error) throw new Error('Run make setup-node-quality to install Lefthook.');
  process.exit(result.status ?? 1);
}
if (!['check', 'write', 'format-go', 'check-push'].includes(mode))
  throw new Error('Unknown quality command');
const fix = mode === 'write';
const eslint = new ESLint({
  overrideConfigFile: join(import.meta.dirname, 'eslint.config.mjs'),
  fix,
});
const config = join(import.meta.dirname, '.prettierrc');
const projects = [
  'Website',
  'docs-site',
  'e2e',
  'server/api-docs',
  'studio/libraries/platform',
  'studio/projects/host',
  'studio/projects/management',
  'studio/projects/platform-admin',
  'studio/projects/review',
  'studio/projects/workflows',
  'tools/node-quality',
];
const code = /\.(?:[jt]sx?|[cm][jt]s)$/;
const assets = /\.(?:html|scss|css|json)$/;
const excluded =
  /(^|\/)(vendor|node_modules|releases|generated|dist|build|coverage|\.angular|\.results|test-results|playwright-report)\/|\.(?:min|generated|bundle)\.[^.]+$|\/package-lock\.json$/;

function git(...args) {
  return execFileSync('git', args, { encoding: 'utf8', maxBuffer: 32 * 1024 * 1024 });
}

function files(...args) {
  return git(...args)
    .split('\0')
    .filter(Boolean);
}

function report(file, message) {
  console.error(file + ': ' + message);
  process.exitCode = 1;
}

// Each standalone build ships its own config. Prevent drift across the independent projects.
if (mode === 'check') {
  for (const project of projects) {
    for (const name of ['.prettierrc', 'eslint.config.mjs', '.prettierignore']) {
      const file = join(project, name);
      const baseline = readFileSync(join(import.meta.dirname, name), 'utf8');
      const actual = readFileSync(file, 'utf8');
      if (name === '.prettierignore' ? !actual.startsWith(baseline) : actual !== baseline) {
        report(file, 'Match the policy in tools/node-quality');
      }
    }
  }
}

async function check(file, revision = null) {
  const project = projects.find((dir) => file.startsWith(dir + '/'));
  if (file === 'server/workflows/internal/api/docs/swagger-ui-bundle.js') return;
  if (excluded.test(file) || (!code.test(file) && !(project && assets.test(file)))) return;
  const ignorePath = project ? join(project, '.prettierignore') : undefined;
  if ((await prettier.getFileInfo(file, { ignorePath })).ignored) return;
  if (revision === null && !lstatSync(file, { throwIfNoEntry: false })?.isFile()) return;
  const input =
    revision === null ? readFileSync(file, 'utf8') : git('cat-file', 'blob', revision + ':' + file);
  const options = { ...(await prettier.resolveConfig(file, { config })), filepath: file };
  let result = await prettier.format(input, options);
  if (code.test(file)) {
    const [lint] = await eslint.lintText(fix ? result : input, { filePath: file });
    for (const problem of lint.messages)
      report(file, `${problem.line}:${problem.column} ${problem.message} (${problem.ruleId})`);
    if (lint.errorCount) return;
    if (lint.output) result = await prettier.format(lint.output, options);
  }
  if (result === input) return;
  if (!fix) return report(file, 'Run make format-node');
  writeFileSync(file, result);
  console.log('Formatted ' + file);
}

// Lefthook hides unstaged hunks and restores them after staging fixes.
function checkGo(paths, head, base) {
  const modules = Map.groupBy(
    paths.filter(
      (f) =>
        /^(server|tools|sdk|e2e)\/[^/]+\//.test(f) &&
        !excluded.test(f) &&
        /(?:\.go|\/(?:go\.mod|go\.sum|\.golangci\.yml|Makefile))$/.test(f),
    ),
    (file) => file.split('/').slice(0, 2).join('/'),
  );
  for (const [dir, files] of modules) {
    const config = dir + '/.golangci.yml';
    if (spawnSync('git', ['cat-file', '-e', (head ?? '') + ':' + config]).status !== 0) continue;
    const changed = files.map((file) => './' + file.slice(dir.length + 1));
    const args = ['-C', dir, '-f', 'Makefile', '-f', '../../tools/node-quality/go.mk'];
    if (!head) {
      execFileSync('make', [...args, 'format-staged'], {
        input: changed.join('\0') + '\0',
        stdio: ['pipe', 'inherit', 'inherit'],
      });
    } else checkModule(dir, head, base, changed, args);
  }
}

// Lint the Git objects being pushed even when the checkout has other edits.
function checkModule(dir, revision, base, changed, args) {
  const temp = mkdtempSync(join(tmpdir(), 'runloom-go-'));
  const scope = join(temp, dir);
  try {
    const sources = [dir];
    if (dir === 'server/workflows') sources.push('server/api-docs/studio', 'spec');
    if (dir === 'server/assistant') sources.push('spec/workflow.schema.json');
    const input = execFileSync('git', ['archive', '--format=tar.gz', revision, '--', ...sources], {
      maxBuffer: 64 * 1024 * 1024,
    });
    execFileSync('tar', ['-xzf', '-', '-C', temp], { input });
    // Prepare ignored go:embed inputs from the pushed tree using the installed tooling.
    if (dir === 'server/assistant')
      copyFileSync(
        join(temp, 'spec/workflow.schema.json'),
        join(scope, 'internal/chat/workflow.schema.json'),
      );
    if (dir === 'server/workflows') {
      const bundler = 'server/api-docs/bundle-studio.mjs';
      copyFileSync(bundler, join(temp, bundler));
      execFileSync(process.execPath, [join(temp, bundler)]);
    }
    const goFiles = changed.filter((file) => file.endsWith('.go'));
    if (!base || goFiles.length !== changed.length) {
      execFileSync('make', ['-C', dir, 'quality', 'SCOPE=' + scope], { stdio: 'inherit' });
    }
    if (base && goFiles.length) {
      const patch = join(temp, 'changes.patch');
      writeFileSync(
        patch,
        git('diff', '--relative=' + dir, '--no-renames', base, revision, '--', dir),
      );
      const packages = [...new Set(goFiles.map(dirname))];
      writeFileSync(join(temp, 'files'), goFiles.join('\0') + '\0');
      writeFileSync(join(temp, 'packages'), packages.join('\0') + '\0');
      execFileSync('make', [...args, 'lint-push', 'SCOPE=' + scope, 'INPUTS=' + temp], {
        stdio: 'inherit',
      });
    }
  } finally {
    rmSync(temp, { recursive: true, force: true });
  }
}

if (mode === 'check-push') {
  for (const line of readFileSync(0, 'utf8').trim().split('\n')) {
    const [, head, , base] = line.split(' ');
    if (!head || /^0+$/.test(head)) continue;
    let from = base;
    if (/^0+$/.test(base)) {
      const fork = spawnSync('git', ['merge-base', 'origin/master', head], { encoding: 'utf8' });
      from = fork.status === 0 ? fork.stdout.trim() : null;
    } else if (spawnSync('git', ['cat-file', '-e', base]).status !== 0) from = null;
    const paths = from
      ? files('diff', '--name-only', '-z', '--diff-filter=ACMR', from, head)
      : files('ls-tree', '-r', '--name-only', '-z', head);
    checkGo(paths, head, from);
    for (const path of paths) await check(path, head);
  }
} else if (mode === 'format-go') {
  checkGo(process.argv.slice(3));
} else {
  const paths =
    process.argv.length > 3
      ? process.argv.slice(3)
      : files('ls-files', '-z', '--cached', '--others', '--exclude-standard');
  for (const path of paths) await check(path);
}
