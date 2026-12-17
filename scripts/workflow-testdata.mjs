import { execFileSync } from 'node:child_process';

// The live and isolation scripts run Go directly, outside the module Makefile.
export function syncWorkflowTestdata() {
  execFileSync('make', ['sync-workflow-testdata'], { cwd: new URL('../', import.meta.url) });
}
