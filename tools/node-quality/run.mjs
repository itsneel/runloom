import { execFileSync, spawnSync } from 'node:child_process';
import { copyFileSync, lstatSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { ESLint } from 'eslint';
import * as prettier from 'prettier';

const root = resolve(import.meta.dirname, '../..');
process.chdir(root);
const mode = process.argv[2] ?? 'check';
if (!['check', 'write', 'staged', 'push'].includes(mode))
  throw new Error('Unknown quality command');
const fix = mode === 'write' || mode === 'staged';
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
  save(file, input, result);
}

function save(file, input, result) {
  if (result === input) return;
  if (!fix) return report(file, 'Run make format-node');
  // Never overwrite unstaged edits or stage lines that were deliberately left out.
  if (
    mode === 'staged' &&
    (!lstatSync(file, { throwIfNoEntry: false })?.isFile() || input !== readFileSync(file, 'utf8'))
  ) {
    return report(
      file,
      'Partially staged file needs formatting. Format and stage the intended changes.',
    );
  }
  writeFileSync(file, result);
  if (mode === 'staged') git('add', '--', file);
  console.log('Formatted ' + file);
}

// Format the index or lint the pushed tree without reading unstaged Go edits.
function checkGo(paths, head) {
  const revision = head ?? git('write-tree').trim();
  const dirs = new Set(
    paths
      .filter(
        (file) =>
          /^(?:server|tools|sdk|e2e)\/[^/]+\//.test(file) &&
          !excluded.test(file) &&
          (head || file.endsWith('.go')),
      )
      .map((file) => file.split('/').slice(0, 2).join('/')),
  );
  for (const dir of dirs) {
    if (spawnSync('git', ['cat-file', '-e', revision + ':' + dir + '/.golangci.yml']).status !== 0)
      continue;
    checkModule(dir, revision, paths, head);
  }
}

function checkModule(dir, revision, paths, head) {
  const temp = mkdtempSync(join(tmpdir(), 'runloom-go-'));
  const scope = join(temp, dir);
  try {
    const sources = [dir];
    if (head && dir === 'server/workflows') sources.push('server/api-docs/studio', 'spec');
    if (head && dir === 'server/assistant') sources.push('spec/workflow.schema.json');
    const input = execFileSync('git', ['archive', '--format=tar.gz', revision, '--', ...sources], {
      maxBuffer: 64 * 1024 * 1024,
    });
    execFileSync('tar', ['-xzf', '-', '-C', temp], { input });
    // Prepare ignored go:embed inputs from the pushed tree using the installed tooling.
    if (head && dir === 'server/assistant')
      copyFileSync(
        join(temp, 'spec/workflow.schema.json'),
        join(scope, 'internal/chat/workflow.schema.json'),
      );
    if (head && dir === 'server/workflows') {
      const bundler = 'server/api-docs/bundle-studio.mjs';
      copyFileSync(bundler, join(temp, bundler));
      execFileSync(process.execPath, [join(temp, bundler)]);
    }
    execFileSync('make', ['-C', dir, head ? 'quality' : 'format', 'SCOPE=' + scope], {
      stdio: 'inherit',
    });
    if (head) return;
    for (const file of paths) {
      if (!file.startsWith(dir + '/') || !file.endsWith('.go')) continue;
      const path = join(scope, file.slice(dir.length + 1));
      if (!excluded.test(file) && lstatSync(path, { throwIfNoEntry: false })?.isFile())
        save(file, git('cat-file', 'blob', ':' + file), readFileSync(path, 'utf8'));
    }
  } finally {
    rmSync(temp, { recursive: true, force: true });
  }
}

if (mode === 'push') {
  for (const line of readFileSync(0, 'utf8').trim().split('\n')) {
    const [, head, , base] = line.split(' ');
    if (!head || /^0+$/.test(head)) continue;
    const paths =
      /^0+$/.test(base) || spawnSync('git', ['cat-file', '-e', base]).status !== 0
        ? files('ls-tree', '-r', '--name-only', '-z', head)
        : files('diff', '--name-only', '-z', '--diff-filter=ACMR', base, head);
    checkGo(paths, head);
    for (const path of paths) await check(path, head);
  }
} else if (mode === 'staged') {
  const paths = files('diff', '--cached', '--name-only', '-z', '--diff-filter=ACMR');
  checkGo(paths);
  for (const path of paths) await check(path, '');
} else {
  for (const path of files('ls-files', '-z', '--cached', '--others', '--exclude-standard'))
    await check(path);
}
