import test from 'node:test';
import assert from 'node:assert/strict';
import { loadTypeScript } from './helpers/load-typescript.mjs';

test('platform verification requests fresh MFA and returns to the current console section', async () => {
  let login, init;
  class Keycloak {
    async init(options) {
      init = options;
    }

    async login(options) {
      login = options;
    }
  }
  const { PlatformAccess } = loadTypeScript(
    new URL('../src/app/core/api/platform-access.service.ts', import.meta.url),
    {
      modules: {
        '@angular/core': {
          Injectable: () => (target) => target,
          inject: () => ({ config: { clientId: 'studio' } }),
          signal: () => () => ({ step_up_acr: 'external-mfa', permissions: [] }),
        },
        '@runloom/studio-platform': {},
        'keycloak-js': Keycloak,
      },
      globals: {
        window: {
          location: {
            origin: 'https://studio.example.test',
            pathname: '/platform/staff',
            search: '?code=old&redirect_uri=https://elsewhere.example.test',
          },
        },
      },
    },
  );
  await new PlatformAccess().verify();
  assert.equal(init.pkceMethod, 'S256');
  assert.equal(init.responseMode, 'query');
  assert.equal(login.prompt, 'login');
  assert.equal(login.acr.essential, true);
  assert.deepEqual([...login.acr.values], ['external-mfa']);
  assert.equal(login.redirectUri, 'https://studio.example.test/platform/staff');
});

test('organization deletion is hidden unless MFA, platform admin and the installation opt-in agree', async () => {
  let current;
  const { PlatformAccess } = loadTypeScript(
    new URL('../src/app/core/api/platform-access.service.ts', import.meta.url),
    {
      modules: {
        '@angular/core': {
          Injectable: () => (target) => target,
          inject: () => ({}),
          signal: () => () => current,
        },
        '@runloom/studio-platform': {},
        'keycloak-js': {},
      },
    },
  );
  const access = new PlatformAccess();
  current = { role: 'platform_admin', permissions: ['platform.organizations.configure'] };
  assert.equal(access.canDeleteOrganizations(), false);
  current.organization_deletion_enabled = true;
  assert.equal(access.canDeleteOrganizations(), true);
  current.step_up_acr = '2';
  assert.equal(access.canDeleteOrganizations(), false);
  current = { role: 'platform_staff', permissions: [], organization_deletion_enabled: true };
  assert.equal(access.canDeleteOrganizations(), false);
});
