import { appendFileSync, existsSync, readFileSync, renameSync, writeFileSync } from 'node:fs';
import { setTimeout as sleep } from 'node:timers/promises';
import { base } from './session.mjs';

// Only the host-locked runner compacts the journal. Workers append one record
// at a time. Never store tokens, request bodies or caller-provided URLs.
export function track(owner, kind, id) {
  const file = process.env.E2E_LEDGER;
  const line = [kind, owner, id].join(' ');
  parse(line);

  const append = (prefix) => appendFileSync(file, prefix + line + '\n', { mode: 0o600 });
  append('');
  return () => append('-');
}

const order = [
  'run',
  'schedule',
  'account',
  'connection',
  'access',
  'webhook',
  'definition',
  'project',
  'variable',
  'secret',
];
const synthetic = /^e2e-[a-f0-9]{8}-[a-f0-9]{4}-[a-z0-9-]+$/;

function parse(line) {
  // Accept workflow IDs from the original draft-only ledger.
  if (synthetic.test(line)) return { kind: 'definition', owner: line, id: line, line };
  const [kind, owner, id, ...rest] = line.split(' ');
  if (
    rest.length ||
    !order.includes(kind) ||
    kind === 'definition' ||
    !synthetic.test(owner || '') ||
    !id ||
    !/^[a-zA-Z0-9_-]{1,240}$/.test(id) ||
    (kind === 'variable' && id !== owner.toUpperCase().replaceAll('-', '_')) ||
    (kind === 'secret' && id !== owner) ||
    (kind === 'access' && id !== 'disabled')
  )
    throw Error('Invalid E2E journal entry');
  return { kind, owner, id, line };
}

async function remove(entry, auth, request) {
  const { kind, id, owner } = entry;
  const studio = base + '/api/v1/studio';
  const team =
    '/orgs/' + encodeURIComponent(auth.E2E_ORG) + '/teams/' + encodeURIComponent(auth.E2E_TEAM);

  const send = (path, method = 'DELETE', body) =>
    request(studio + path, {
      method,
      body: JSON.stringify(body),
      redirect: 'error',
      signal: AbortSignal.timeout(15000),
      headers: {
        Authorization: auth.E2E_AUTH,
        'X-Runloom-Team': auth.E2E_TEAM,
        'Content-Type': 'application/json',
      },
    });

  const gone = (r) => r.ok || r.status === 404;
  if (kind === 'definition') {
    const path = '/definitions/' + id;
    const deleted = await send(path);
    if (gone(deleted)) return true;
    if (deleted.status !== 409) return false;
    const draft = await send(path + '?version=0', 'GET');
    if (!draft.ok) return false;
    const saved = await draft.json();
    if (saved.id !== id || !saved.name) return false;
    return (
      await send(path + '/retire', 'POST', {
        through_version: 1,
        confirmation: 'retire/' + saved.name,
        reason: 'Clean up a published E2E fixture',
      })
    ).ok;
  }
  if (kind === 'run') {
    const path = '/runs/' + id;
    const result = await send(path, 'GET');
    if (!result.ok) return result.status === 404;
    const run = await result.json();
    if (run.temporal_status === 'running') {
      if (entry.cancelRequested) return false;
      // The live response nests definition_id inside state. Check the persisted
      // owner as well, since the workflow might still be initializing.
      if (run.state?.definition_id && run.state.definition_id !== owner) return false;
      const history = await send(path + '/history', 'GET');
      if (!history.ok) return false;
      const { run: record } = await history.json();
      if (record?.definition_id !== owner || record?.metadata?.team_id !== auth.E2E_TEAM)
        return false;
      entry.cancelRequested = (await send(path + '/cancel', 'POST', {})).ok;
      return false; // Confirm the terminal state on the next pass.
    }
    return ['completed', 'failed', 'terminated', 'canceled', 'cancelled', 'timed_out'].includes(
      run.temporal_status,
    );
  }
  if (kind === 'account')
    return gone(await send(team + '/service-accounts/' + id + '/revoke', 'POST', {}));
  if (kind === 'access') return (await send('/mcp/access/enabled', 'PUT', { enabled: false })).ok;
  const routes = {
    schedule: '/schedules/',
    connection: '/mcp/access/connections/',
    webhook: '/webhook-destinations/',
    project: '/projects/',
    variable: '/environment/',
    secret: team + '/secrets/',
  };
  return gone(await send(routes[kind] + id));
}

export async function cleanup(file, auth, request = fetch) {
  if (!existsSync(file)) return 0;
  const active = new Set();
  for (const line of readFileSync(file, 'utf8').split('\n').filter(Boolean)) {
    if (line.startsWith('-')) active.delete(line.slice(1));
    else active.add(line);
  }
  // Validate the entire ledger before making any requests. Keep parent-first
  // insertion order for workflows referencing test child drafts.
  let pending = [...active]
    .map(parse)
    .sort((a, b) => order.indexOf(a.kind) - order.indexOf(b.kind));
  for (const delay of [0, 350, 1000]) {
    if (delay) await sleep(delay);
    const failed = [];
    for (const entry of pending) {
      if (
        entry.kind === 'definition' &&
        failed.some((e) => e.kind === 'run' && e.owner === entry.id)
      ) {
        failed.push(entry);
        continue;
      }
      try {
        if (await remove(entry, auth, request)) continue;
      } catch {
        /* preserve for recovery */
      }
      failed.push(entry);
    }
    pending = failed;
    writeFileSync(file + '.new', pending.map((e) => e.line + '\n').join(''), {
      mode: 0o600,
    });
    renameSync(file + '.new', file);
    if (!pending.length) return active.size;
  }
  throw Error(
    'Cleanup incomplete (' +
      pending.map((e) => e.kind).join(', ') +
      '). Retry make e2e-cleanup after outstanding leases expire.',
  );
}

export async function withSuite(name, setup, run, teardown) {
  console.log(name + ' setup');
  const context = await setup();
  try {
    return await run(context);
  } finally {
    console.log(name + ' teardown');
    const count = await teardown(context);
    console.log(name + ' teardown complete (' + count + ' pending fixtures handled)');
  }
}
