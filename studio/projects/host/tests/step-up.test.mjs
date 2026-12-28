import assert from 'node:assert/strict';
import test from 'node:test';
import * as rxjs from 'rxjs';
import { loadTypeScript } from './helpers/load-typescript.mjs';

function setup({ confirm = [true, true], subject = 'operator', blocked = false } = {}) {
  const prompts = [],
    calls = [],
    replies = [];
  const popup = {
    closed: false,
    close() {
      this.closed = true;
    },
  };
  const window = {
    location: { origin: 'https://studio.example', href: 'https://studio.example/management/teams' },
    open(url) {
      if (blocked) return null;
      const nonce = new URL(url).searchParams.get('verify');
      queueMicrotask(() => {
        const data = {
          nonce,
          subject,
          token: 'elevated',
          exp: Math.floor(Date.now() / 1000) + 100,
        };
        const origin = this.location.origin;
        this.receive({
          source: popup,
          origin: 'https://other.example',
          data: { ...data, token: 'bad-origin' },
        });
        this.receive({ source: {}, origin, data: { ...data, token: 'bad-source' } });
        this.receive({
          source: popup,
          origin,
          data: { ...data, nonce: 'other', token: 'bad-state' },
        });
        this.receive({ source: popup, origin, data });
      });
      return popup;
    },
    addEventListener(_, handler) {
      this.receive = handler;
    },
    removeEventListener() {
      this.receive = null;
    },
  };
  class AuthService {
    profile() {
      return { user: { id: 'operator' } };
    }

    teamId() {
      return 'team';
    }

    organizationId() {
      return 'org';
    }

    request(path) {
      return 'unchanged:' + path;
    }
  }
  class HttpClient {}
  class HttpErrorResponse extends Error {
    constructor(props) {
      super();
      Object.assign(this, props);
    }
  }
  const auth = new AuthService();
  const http = {
    request(...args) {
      calls.push(args);
      return rxjs.of({ ok: true });
    },
  };
  let step;
  const { stepUpInterceptor, StepUp, StudioAuthService } = loadTypeScript(
    new URL('../src/app/core/api/step-up.ts', import.meta.url),
    {
      modules: {
        '@angular/common/http': { HttpErrorResponse, HttpClient },
        '@angular/core': {
          Injectable: () => () => {},
          inject: (type) => (type === AuthService ? auth : type === HttpClient ? http : step),
        },
        '@runloom/studio-platform': {
          AuthService,
          injectDialogs: () => ({
            confirm: async (_, options) => {
              prompts.push(options.title);
              return confirm.shift();
            },
          }),
        },
        rxjs,
      },
      globals: { window, URL },
    },
  );
  step = new StepUp();
  const request = {
    method: 'POST',
    url: '/api/v1/studio/mcp/access/connections',
    body: { name: 'A' },
    clone({ setHeaders, body = this.body }) {
      return { ...this, body, ...setHeaders };
    },
  };
  const challenge = { code: 'mfa_required', step_up_acr: '2' };

  const send = (req = request, detail = challenge, failAgain = false, beforeError = () => {}) =>
    rxjs.firstValueFrom(
      stepUpInterceptor(req, (r) => {
        replies.push(r);
        beforeError();
        return r.Authorization && !failAgain
          ? rxjs.of('ok')
          : rxjs.throwError(() => new HttpErrorResponse({ status: 403, error: detail }));
      }),
    );
  return {
    send,
    request,
    challenge,
    replies,
    prompts,
    popup,
    window,
    calls,
    auth: new StudioAuthService(),
  };
}

test('Studio writes via AuthService share the HTTP interceptor, leaving other paths alone', async () => {
  const { auth, calls } = setup();
  const path = '/api/v1/studio/orgs/a/teams/b/service-accounts';
  await auth.request(path, { name: 'account' });
  assert.equal(calls[0][0], 'POST');
  assert.equal(calls[0][1], path);
  assert.equal(calls[0][2].body.name, 'account');
  assert.equal(await auth.request(path), 'unchanged:' + path);
  assert.equal(await auth.request('/api/v1/platform/me', {}), 'unchanged:/api/v1/platform/me');
});

test('only a matching popup can confirm and retry a challenged Studio mutation once', async () => {
  const { send, prompts, replies, window, request, challenge } = setup();
  assert.equal(await send(request, JSON.stringify(challenge)), 'ok');
  assert.equal(replies.length, 2);
  assert.equal(replies[1].Authorization, 'Bearer elevated');
  assert.deepEqual(replies[1].body, request.body);
  assert.equal(prompts.length, 2);
  assert.equal(window.receive, null);
  assert.equal(await send(), 'ok');
  assert.equal(prompts.length, 2);
});

test('a failed retry is returned to the caller without looping', async () => {
  const { send, replies } = setup();
  await assert.rejects(send(undefined, undefined, true));
  assert.equal(replies.length, 2);
});

test('dismissal, popup blocking, identity mismatch or workspace change never send a write', async () => {
  for (const opts of [
    { confirm: [false] },
    { confirm: [true, false] },
    { blocked: true },
    { subject: 'changed' },
  ]) {
    const { send, replies } = setup(opts);
    await assert.rejects(send());
    assert.equal(replies.length, 1);
  }
  const { send, window, replies } = setup();
  const pending = send();
  queueMicrotask(() => (window.location.href += '/different'));
  await assert.rejects(pending);
  assert.equal(replies.length, 1);
});

test('ordinary permission errors, reads and unrelated requests do not trigger verification', async () => {
  const { send, request, prompts } = setup();
  await assert.rejects(send(request, { code: 'denied' }));
  await assert.rejects(send(request, 'not JSON'));
  await assert.rejects(send({ ...request, method: 'GET' }));
  await assert.rejects(send({ ...request, url: 'https://other.example/api/v1/studio/webhooks' }));
  assert.equal(prompts.length, 0);
});

test('editing a form during verification cannot change the request pending approval', async () => {
  const { send, replies, request } = setup();
  const result = send();
  request.body.name = 'other';
  await result;
  assert.equal(replies[1].body.name, 'A');
});

test('verification window requests fresh PKCE login and sends only the access token to Studio', async () => {
  const calls = [];
  const origin = 'https://studio.example';
  const window = { location: { origin }, opener: { postMessage: (...args) => calls.push(args) } };
  let ready = false;
  class Keycloak {
    subject = 'operator';
    token = 'access';
    refreshToken = 'refresh';
    tokenParsed = { exp: 7654321 };

    async init(options) {
      assert.equal(options.pkceMethod, 'S256');
      return ready;
    }

    async login(options) {
      calls.push(options);
    }
  }
  const { verificationWindow } = loadTypeScript(
    new URL('../src/app/core/api/verification-window.ts', import.meta.url),
    {
      modules: { 'keycloak-js': { __esModule: true, default: Keycloak } },
      globals: { window, fetch: async () => ({ ok: true, json: async () => ({}) }) },
    },
  );
  await verificationWindow('ticket', '2');
  assert.equal(calls[0].prompt, 'login');
  assert.equal(calls[0].acr.essential, true);
  assert.equal(calls[0].acr.values[0], '2');
  assert.equal(calls[0].redirectUri, origin + '/?verify=ticket&acr=2');
  ready = true;
  await verificationWindow('ticket', '2');
  assert.deepEqual(
    { ...calls[1][0] },
    { nonce: 'ticket', subject: 'operator', token: 'access', exp: 7654321 },
  );
  assert.equal(calls[1][1], origin);
});

test('a delayed challenge cannot authorize an action on a previous screen', async () => {
  const { send, window, prompts } = setup();
  const pending = send(undefined, undefined, false, () => {
    window.location.href += '/different';
  });
  await assert.rejects(pending);
  assert.equal(prompts.length, 0);
});

test('edits during the first HTTP attempt cannot change the request being confirmed', async () => {
  const { send, replies, request } = setup();
  await send(undefined, undefined, false, () => {
    request.body.name = 'B';
  });
  assert.equal(replies[1].body.name, 'A');
});
