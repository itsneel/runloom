// The shared Git hooks already compute the staged or pushed paths. Work on a
// snapshot so formatting never reads unstaged edits and pushes check the right tree.
import { execFileSync, spawnSync } from 'node:child_process';
import { lstatSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const gateway = 'server/gateway';

export function checkGateway(paths, head) {
  const files = paths.filter(
    (path) => path.startsWith(gateway + '/') && !path.includes('/vendor/') && path.endsWith('.go'),
  );
  if (head ? !paths.some((path) => path.startsWith(gateway + '/')) : !files.length) return;
  const tree = head ?? execFileSync('git', ['write-tree'], { encoding: 'utf8' }).trim();
  // Other branches may predate the pilot.
  if (spawnSync('git', ['cat-file', '-e', tree + ':' + gateway + '/.golangci.yml']).status !== 0)
    return;
  const scope = mkdtempSync(join(tmpdir(), 'runloom-gateway-'));
  try {
    const archive = execFileSync('git', ['archive', '--format=tar.gz', tree + ':' + gateway], {
      maxBuffer: 64 * 1024 * 1024,
    });
    execFileSync('tar', ['-xzf', '-', '-C', scope], { input: archive });

    const source = (path) => join(scope, path.slice(gateway.length + 1));
    const staged = new Map();
    if (!head) {
      for (const path of files) {
        if (lstatSync(source(path), { throwIfNoEntry: false })?.isFile())
          staged.set(path, readFileSync(source(path)));
      }
    }
    // Use the checkout's tools, not a Makefile from a different ref.
    execFileSync('make', ['-C', gateway, head ? 'quality' : 'format', 'SCOPE=' + scope], {
      stdio: 'inherit',
    });
    for (const [path, input] of staged) {
      const result = readFileSync(source(path));
      if (input.equals(result)) continue;
      if (
        !lstatSync(path, { throwIfNoEntry: false })?.isFile() ||
        !input.equals(readFileSync(path))
      ) {
        throw new Error(
          path +
            ': Partially staged file needs formatting. Stage the intended changes after formatting.',
        );
      }
      writeFileSync(path, result);
      execFileSync('git', ['add', '--', path]);
    }
  } finally {
    rmSync(scope, { recursive: true, force: true });
  }
}
