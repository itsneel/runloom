import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { loadTypeScript } from './helpers/load-typescript.mjs';

const signal = (initial) => {
  let value = initial;

  const read = () => value;
  read.set = (next) => {
    value = next;
  };
  return read;
};

const load = () =>
  loadTypeScript(
    new URL('../src/app/features/platform/state/platform-console.ts', import.meta.url),
    { modules: { '@angular/core': { signal } } },
  ).PlatformConsoleState;
test('latest page owns the state and an obsolete response cannot restore data', async () => {
  const State = load();
  const pending = [];
  const state = new State({
    list: (...args) => new Promise((resolve) => pending.push({ args, resolve })),
  });
  const old = state.load('organizations');
  const current = state.load('staff');
  pending[1].resolve({ items: [{ id: 'staff' }], total: 1 });
  await current;
  pending[0].resolve({ items: [{ id: 'old-org' }], total: 1 });
  await old;
  assert.equal(state.staff()[0].id, 'staff');
  assert.equal(state.organizations().length, 0);
});
test('access failure clears displayed data and reports the actual error', async () => {
  const State = load();
  const state = new State({
    list: async () => {
      throw new Error('permission denied');
    },
  });
  state.organizations.set([{ id: 'previous' }]);
  state.health.set({ items: [{}] });
  await state.load('organizations');
  assert.equal(state.organizations().length, 0);
  assert.equal(state.health(), undefined);
  assert.equal(state.error(), 'permission denied');
  assert.equal(state.busy(), false);
});
test('destroy/revocation invalidates in-flight results', async () => {
  const State = load();
  let resolve;
  const state = new State({ health: () => new Promise((r) => (resolve = r)) });
  const pending = state.load('health');
  state.clear();
  resolve({ items: [{ service: 'auth' }] });
  await pending;
  assert.equal(state.health(), undefined);
  assert.equal(state.busy(), false);
});
test('independent remote uses separate templates and has no tenant-content affordances', () => {
  const template = readFileSync(
    new URL('../src/app/features/platform/platform-console.component.html', import.meta.url),
    'utf8',
  );
  const navigation = readFileSync(
    new URL(
      '../src/app/features/platform/components/platform-navigation/platform-navigation.component.html',
      import.meta.url,
    ),
    'utf8',
  );
  assert.match(navigation, /Platform console/);
  assert.match(navigation, /access.can\(tab.permission\)/);
  assert.doesNotMatch(template, /window\.confirm|window\.alert|secret value|impersonat/i);
  const entry = readFileSync(new URL('../src/app/federation/entry.ts', import.meta.url), 'utf8');
  assert.match(entry, /contractVersion = 1/);
});

test('organization policy and provisioning use separate platform requests', async () => {
  const calls = [];
  const { PlatformApi } = loadTypeScript(
    new URL('../src/app/features/platform/services/platform-api.ts', import.meta.url),
    {
      modules: {
        '@angular/core': {
          Injectable: () => () => {},
          inject: () => ({ request: (...args) => calls.push(structuredClone(args)) }),
        },
        '@runloom/studio-platform': {},
      },
    },
  );
  const api = new PlatformApi();
  await api.organizationSettings({ max_children: 3, creation_policy: 'locked' });
  await api.provisionOrganization('Acme', 'owner@example.test');
  assert.deepEqual(calls, [
    [
      '/api/v1/platform/organization-settings',
      { max_children: 3, creation_policy: 'locked' },
      'PUT',
    ],
    ['/api/v1/platform/organizations', { name: 'Acme', owner_email: 'owner@example.test' }, 'POST'],
  ]);
});

test('organization deletion checks the typed ID and reason and ignores duplicate submissions', async () => {
  const calls = [],
    results = [];
  let finish,
    closed = false,
    allowed = true;
  class PlatformApi {}
  const api = {
    deleteOrganization: (...args) => {
      calls.push(args);
      return new Promise((resolve) => {
        finish = resolve;
      });
    },
  };
  const { OrganizationDeletion } = loadTypeScript(
    new URL(
      '../src/app/features/platform/components/organization-deletion/organization-deletion.component.ts',
      import.meta.url,
    ),
    {
      modules: {
        '@angular/core': {
          Component: () => (target) => target,
          Input: () => () => {},
          Output: () => () => {},
          EventEmitter: class {
            emit(result) {
              results.push(result.status);
            }
          },
          signal: (value) =>
            Object.assign(() => value, {
              set: (next) => {
                value = next;
              },
            }),
          inject: (target) =>
            target === PlatformApi ? api : { canDeleteOrganizations: () => allowed },
        },
        '@angular/forms': {},
        '@runloom/studio-platform': {},
        '../../../../core/api/platform-access.service': {},
        '../../services/platform-api': { PlatformApi },
      },
    },
  );
  const editor = new OrganizationDeletion();
  const dialog = {
    showModal() {},
    close() {
      closed = true;
    },
  };
  editor.organization = { id: 'tenant-1' };
  editor.open(dialog);
  editor.reason = '  Offboarding  ';
  editor.confirmation = 'tenant-2';
  await editor.submit(dialog);
  assert.equal(calls.length, 0);
  editor.confirmation = 'tenant-1';
  allowed = false;
  await editor.submit(dialog);
  assert.equal(calls.length, 0);
  allowed = true;
  const first = editor.submit(dialog);
  await editor.submit(dialog);
  assert.deepEqual(calls, [['tenant-1', 'tenant-1', 'Offboarding']]);
  finish({ status: 'pending' });
  await first;
  assert.equal(closed, true);
  assert.deepEqual(results, ['pending']);
  editor.open(dialog);
  assert.equal(editor.valid(), false);
  assert.equal(editor.confirmation, '');
  assert.equal(editor.reason, '');
});
