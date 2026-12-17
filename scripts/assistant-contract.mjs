import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../', import.meta.url));

// These scripts invoke Go or Docker directly, bypassing the service Makefile.
export function syncAssistantContract(run = execFileSync) {
  run('make', ['-C', root, 'sync-assistant-contract']);
}
