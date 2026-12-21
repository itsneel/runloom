import { catalog } from './catalog.mjs';
import { spawnSync, execFileSync } from 'node:child_process';
import { email, password } from '../session.mjs';

export const tests = [
  ['StudioAssets', 'auth', true],
  ['SpotlightNode', 'workflows', true],
  ['SpotlightRun', 'workflows'],
  ['RetiredReadOnly', 'workflows'],
  ['ManagementOperations', 'management'],
  ['CanvasAnnotations', 'workflow-builder'],
  ['ReviewTeam', 'reviews'],
  ['TeamSession', 'auth', true],
  ['FilterWorkflows', 'workflows'],
  ['NodePicker', 'workflow-builder', true],
  ['EditNode', 'workflow-builder', true],
  ['CanvasControls', 'workflow-builder'],
  ['Shortcuts', 'workflow-builder'],
  ['PublishDraft', 'workflows'],
  ['RunDetails', 'workflows', true],
  ['WebhookDialog', 'webhooks'],
  ['ConnectionTypes', 'connections'],
  ['VariablesTab', 'management', true],
  ['ServiceAccountForm', 'consumer'],
  ['ProjectDialog', 'management'],
  ['PersonalAccess', 'mcp'],
].map(([name, group, smoke]) => ({ name, group, smoke, quick: true }));
tests.push(...catalog);

export function run(cases, env) {
  execFileSync('node_modules/.bin/tsc', ['-p', 'ui'], { stdio: 'inherit' });
  const pattern = '\\b(' + cases.map((c) => c.name).join('|') + ')$';
  const child = spawnSync(
    'node_modules/.bin/playwright',
    ['test', '--config', 'ui/playwright.config.ts', '--grep', pattern, '--reporter=json'],
    {
      env: {
        ...env,
        PLAYWRIGHT_NO_COPY_PROMPT: '1',
        E2E_USER: email,
        E2E_PASSWORD: password(),
      },
      encoding: 'utf8',
      timeout: 1000000,
      maxBuffer: 64 * 1024 * 1024,
    },
  );
  if (!child.stdout?.trim()) throw Error('No browser report');
  const report = JSON.parse(child.stdout);
  const rows = [];

  function walk(suite) {
    for (const spec of suite.specs || []) {
      const test = spec.tests[0],
        result = test.results[0];
      if (!result) continue;
      const start = Date.parse(result.startTime);
      const ok = result.status === 'passed';
      const where = result.error?.location;
      const issue = ok
        ? undefined
        : result.status +
          ' in ' +
          (where?.file?.split('/').pop() ?? spec.file) +
          ':' +
          (where?.line ?? spec.line);
      rows.push({
        name: spec.title,
        ok,
        start,
        stop: start + result.duration,
        issue,
        screenshot: result.attachments?.find((a) => a.name === 'failure')?.path,
      });
    }
    for (const sub of suite.suites || []) walk(sub);
  }
  walk(report);
  if (report.errors?.length || (child.status !== 0 && !rows.some((r) => !r.ok)))
    throw Error('Browser runner failed');
  return rows;
}
