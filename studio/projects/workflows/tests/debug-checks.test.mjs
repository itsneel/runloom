import assert from 'node:assert/strict';
import test from 'node:test';
import { loadTypeScript } from './helpers/load-typescript.mjs';

const { DebugChecks, diagnosticLocation } = loadTypeScript(
  new URL('../src/app/features/builder/state/debug-checks.ts', import.meta.url),
);
const definition = {
  id: 'pay-first',
  steps: [{ id: 'decision', then: [{ id: 'charge', name: 'Charge payment' }] }],
};

test('Check ignores obsolete replies and opens the affected nested node without editing the draft', async () => {
  const pending = [];
  const state = new DebugChecks(
    () => new Promise((resolve) => pending.push(resolve)),
    () => 'team-pay',
    () => {},
  );
  const older = state.run(definition);
  const newer = state.run(definition);
  const issue = {
    node_path: 'charge',
    severity: 'error',
    message: 'PAYMENTS_API_URL is private.',
    action: 'Check the allowed host and URL variable authentication.',
  };
  pending[1]({ status: 'blocked', diagnostics: [issue] });
  await newer;
  pending[0]({ status: 'passed', diagnostics: [] });
  await older;
  assert.equal(state.report.status, 'blocked');
  assert.equal(state.report.diagnostics[0].action, issue.action);
  const location = diagnosticLocation(definition, issue.node_path);
  assert.equal(location.steps[location.index].name, 'Charge payment');
  assert.equal(diagnosticLocation(definition, 'unknown'), undefined);
});

test('Changed scope and dismissed reports discard in-flight results', async () => {
  let scope = 'team1';
  const state = new DebugChecks(
    async () => ({ status: 'passed', diagnostics: [] }),
    () => scope,
    () => {},
  );
  const pending = state.run(definition);
  scope = 'team2';
  await pending;
  assert.equal(state.report, undefined);
  const retry = state.run(definition);
  state.close();
  await retry;
  assert.equal(state.report, undefined);
});
