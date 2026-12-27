import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { loadTypeScript } from './helpers/load-typescript.mjs';

const shellFile = (name) =>
  readFileSync(new URL(`../src/app/layout/shell/shell.component.${name}`, import.meta.url), 'utf8');

test('resource links share one popover above the existing Appearance and profile controls', () => {
  const template = shellFile('html');
  const footer = template.split('<div class="sidebar-footer">')[1];
  assert.match(
    footer,
    /popovertarget="studio-resources"[\s\S]*?id="studio-resources"[^>]*popover="auto"/,
  );
  assert.match(footer, /<\/nav>\s*<runloom-theme-picker[^>]*\/>\s*<div class="sidebar-profile">/);
  assert.match(footer, /<a href="\/review\/">/);
  assert.equal((footer.match(/target="_blank"\s+rel="noopener noreferrer"/g) || []).length, 2);
  assert.match(footer, /documentation.url\(\) \+ '\/api\/consumer'/);
});

test('Management is a static heading with permanently rendered navigation', () => {
  const template = shellFile('html');
  assert.match(
    template,
    /<h2 id="workspace-heading" class="section-heading nav-label">Workspace<\/h2>/,
  );
  assert.match(template, /<h2 class="section-heading nav-label">Management<\/h2>/);
  assert.match(template, /<div id="management-links" class="management-links">/);
  assert.doesNotMatch(template, /management-toggle|management-chevron|managementExpanded/);
  assert.doesNotMatch(shellFile('ts'), /managementExpanded/);
});

test('collapsed sidebar hides the Management label but retains its navigation icons', () => {
  const styles = shellFile('scss');
  assert.match(styles, /\.sidebar-collapsed \.nav-label,[^{]+\{\s*display: none;/);
  assert.doesNotMatch(styles, /\.management-links\[hidden\]/);
});

test('the primary navigation exposes one Workflows action', () => {
  const template = shellFile('html');
  assert.equal(template.match(/aria-label="Workflows"/g)?.length, 1);
  assert.match(template, /\(click\)="openWorkflowDashboard\(\)"/);
  assert.match(template, /<span class="nav-text">Workflows<\/span>/);
});

test('resource destinations use the selected workspace roles and independent review membership', () => {
  for (const [orgAdmin, teamAdmin, platformRole, reviewTeam, review, platform] of [
    [true, false, '', '', true, true],
    [false, true, '', '', true, false],
    [false, false, 'platform_admin', '', true, true],
    [false, false, 'platform_staff', '', false, true],
    [false, false, '', 'selected', true, false],
    [false, false, '', 'other', false, false],
  ]) {
    const { app } = shell();
    app.auth = {
      orgAdmin: () => orgAdmin,
      teamAdmin: () => teamAdmin,
      teamId: () => 'selected',
      profile: () => ({ user: { id: 'actor' } }),
    };
    app.platformAccess = { identity: () => ({ role: platformRole }) };
    app.reviewMembership = () => ({ user: 'actor', team: reviewTeam });
    app.documentation = { reviewDashboardEnabled: () => true };
    assert.equal(app.showReviewResource, review);
    assert.equal(app.showPlatformResource, platform);
    app.documentation = { reviewDashboardEnabled: () => false };
    assert.equal(app.showReviewResource, false);
  }
});

test('sidebar contains no route-dependent library or spacer and scrolls independently of its footer', () => {
  const template = shellFile('html');
  assert.doesNotMatch(template, /library-slot|sidebar-spacer|workflowNavigation|rail-only/);
  assert.match(template, /class="sidebar-navigation"/);
  assert.match(template, /class="sidebar-footer"/);
  assert.equal(template.match(/aria-label="Projects"/g)?.length, 1);
  assert.match(
    shellFile('scss'),
    /\.sidebar-navigation\s*\{[^}]*min-height: 0;[^}]*overflow-y: auto;/,
  );
  assert.doesNotMatch(
    shellFile('scss'),
    /\.sidebar-collapsed \.admin-navigation\s*\{[^}]*margin-top: auto/,
  );
});

function shell({
  manage = false,
  projectsView = false,
  allowed = true,
  busy = false,
  team = true,
} = {}) {
  const calls = [];
  const { Shell } = loadTypeScript(
    new URL('../src/app/layout/shell/shell.component.ts', import.meta.url),
    {
      modules: {
        '@angular/core': {
          Component: () => (value) => value,
          Injectable: () => (value) => value,
          ViewChild: () => () => {},
          HostListener: () => () => {},
        },
        '@angular/common': {},
        '@angular/forms': {},
        '@angular/router': {},
        '@runloom/studio-platform': {},
      },
    },
  );
  const app = Object.create(Shell.prototype);
  Object.assign(app, {
    manage,
    projectsView,
    working: busy,
    auth: { team: () => team },
    bridge: {
      workflow: () => ({
        showDashboard: async () => {
          calls.push('dashboard');
          return allowed;
        },
      }),
      management: () => undefined,
    },
    router: {
      parseUrl: (path) => ({ queryParamMap: new URL(path, 'https://studio.invalid').searchParams }),
      url: manage ? '/management/teams' : projectsView ? '/workflows/projects' : '/workflows',
      navigateByUrl: async (url) => {
        calls.push(url);
        return allowed;
      },
    },
    closeMobile: () => calls.push('close'),
  });
  return { app, calls };
}

test('platform identity resolves after authentication but before initial navigation is released', async () => {
  const { app, calls } = shell();
  app.auth = {
    initialize: async () => calls.push('auth'),
    signedIn: () => true,
    organizations: () => [],
  };
  app.platformAccess = {
    refresh: async () => {
      calls.push('identity');
      return { role: 'platform_staff' };
    },
  };
  app.location = { path: () => '/', replaceState: (path) => calls.push(path) };
  app.startupReady = { set: (value) => calls.push('ready:' + value) };
  app.cd = { markForCheck: () => {} };
  await app.ngOnInit();
  assert.deepEqual(calls, ['auth', 'identity', '/platform/health', 'ready:true']);
});

test('platform lookup failures do not invent access or block ordinary login', async () => {
  const { app, calls } = shell();
  app.auth = {
    initialize: async () => {},
    signedIn: () => true,
    organizations: () => [{ id: 'root' }],
  };
  app.platformAccess = {
    refresh: async () => {
      throw new Error('Unavailable');
    },
  };
  app.location = { path: () => '/', replaceState: () => assert.fail('must not redirect') };
  app.startupReady = { set: (value) => calls.push(value) };
  app.cd = { markForCheck: () => {} };
  await app.ngOnInit();
  assert.deepEqual(calls, [true]);
});

test('Platform console respects navigation cancellation, busy state and mobile dismissal', async () => {
  for (const allowed of [true, false]) {
    const { app, calls } = shell({ allowed });
    await app.openPlatform();
    assert.deepEqual(calls, allowed ? ['/platform', 'close'] : ['/platform']);
  }
  const { app, calls } = shell({ busy: true });
  await app.openPlatform();
  assert.deepEqual(calls, []);
});

test('Cmd/Ctrl+S is a no-op in the host on every screen, without blocking the editor listener', () => {
  for (const options of [{}, { manage: true }, { projectsView: true }, { team: false }]) {
    const { app, calls } = shell(options);
    for (const modifier of ['metaKey', 'ctrlKey']) {
      let prevented = 0;
      app.preventBrowserSave({
        key: 's',
        [modifier]: true,
        preventDefault: () => prevented++,
        stopPropagation: () => assert.fail('the editor must still receive Save'),
        stopImmediatePropagation: () => assert.fail('the editor must still receive Save'),
      });
      assert.equal(prevented, 1);
    }
    assert.deepEqual(calls, [], 'the host must not save, navigate, or submit');
  }
});

test('global Save suppression leaves other shortcuts and ordinary typing unchanged', () => {
  const { app } = shell();
  for (const event of [
    { key: 's' },
    { key: 'k', metaKey: true },
    { key: 's', metaKey: true, shiftKey: true },
    { key: 's', ctrlKey: true, altKey: true },
  ])
    app.preventBrowserSave({ ...event, preventDefault: () => assert.fail('unrelated key') });
});

test('Save suppression is registered in capture phase and removed on shell destruction', () => {
  const source = shellFile('ts');
  assert.match(source, /document\.addEventListener\('keydown', this\.preventBrowserSave, true\)/);
  assert.match(
    source,
    /document\.removeEventListener\('keydown', this\.preventBrowserSave, true\)/,
  );
});

test('dashboard navigation delegates to the builder guard and keeps canceled navigation open', async () => {
  for (const allowed of [true, false]) {
    const { app, calls } = shell({ allowed });
    await app.openWorkflowDashboard();
    assert.deepEqual(calls, allowed ? ['dashboard', 'close'] : ['dashboard']);
  }
});

test('dashboard navigation from Management uses the guarded router', async () => {
  for (const allowed of [true, false]) {
    const { app, calls } = shell({ manage: true, allowed });
    await app.openWorkflowDashboard();
    assert.deepEqual(calls, allowed ? ['/workflows', 'close'] : ['/workflows']);
  }
});

test('dashboard navigation cannot run when busy or without a team', async () => {
  for (const options of [{ busy: true }, { team: false }]) {
    const { app, calls } = shell(options);
    await app.openWorkflowDashboard();
    assert.deepEqual(calls, []);
  }
});

test('Projects has a guarded route and reselecting it resets the view only after discard confirmation', async () => {
  for (const allowed of [true, false]) {
    const first = shell({ allowed });
    await first.app.openProjects();
    assert.deepEqual(
      first.calls,
      allowed ? ['/workflows/projects', 'close'] : ['/workflows/projects'],
    );
    const current = shell({ allowed, projectsView: true });
    await current.app.openProjects();
    assert.deepEqual(current.calls, allowed ? ['dashboard', 'close'] : ['dashboard']);
    const dashboard = shell({ allowed, projectsView: true });
    await dashboard.app.openWorkflowDashboard();
    assert.deepEqual(dashboard.calls, allowed ? ['/workflows', 'close'] : ['/workflows']);
  }
  for (const options of [{ busy: true }, { team: false }]) {
    const { app, calls } = shell(options);
    await app.openProjects();
    assert.deepEqual(calls, []);
  }
});

test('Webhooks is grouped with Secrets & access and remains visible to read-only team members', () => {
  const html = shellFile('html');
  const group = html.split('aria-labelledby="management-secrets-heading"')[1].split('</div>')[0];
  assert.match(
    group,
    /@if \(auth.canEdit\(\)\)[^]*aria-label="Connections"[^]*\}\s*<button\s+aria-label="Webhooks"/,
  );
  assert.equal(html.match(/aria-label="Webhooks"/g)?.length, 1);
});

test('a Spotlight tab uses only a team the user can access, independently of the persisted team', async () => {
  for (const team of ['sales', 'unknown']) {
    const { app, calls } = shell();
    const teamId = Object.assign(() => 'general', { set: (id) => calls.push(id) });
    app.auth = {
      initialize: async () => {},
      signedIn: () => true,
      organizations: () => [{ id: 'root' }],
      teamId,
      organization: () => ({ teams: [{ id: 'sales' }] }),
    };
    app.platformAccess = { refresh: async () => undefined };
    app.location = {
      path: () => '/workflows/definitions/sample?spotlight_team=' + team,
      replaceState: (path) => calls.push(path),
    };
    app.startupReady = { set: (value) => calls.push(value) };
    app.cd = { markForCheck: () => {} };
    await app.ngOnInit();
    assert.deepEqual(calls, [team === 'sales' ? team : '/workflows', true]);
  }
});
