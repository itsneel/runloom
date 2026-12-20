import assert from 'node:assert/strict';
import test from 'node:test';
import { loadTypeScript } from './helpers/load-typescript.mjs';

function loader(entry, initRemoteEntry) {
  const runtime = { initRemoteEntry };
  const { RemoteLoader } = loadTypeScript(
    new URL('../src/app/core/federation/remote-loader.service.ts', import.meta.url),
    {
      modules: {
        '@angular/core': {
          inject: () => runtime,
          Injectable: () => (target) => target,
          InjectionToken: class {},
        },
      },
      globals: {
        window: { location: { origin: 'https://studio.example.test' } },
        URL,
        AbortSignal,
        fetch: async () => ({ ok: true, json: async () => ({ workflows: entry }) }),
      },
    },
  );
  return new RemoteLoader();
}

test('only the selected same-origin application can be registered', async () => {
  for (const entry of [
    'https://other.example.test/remotes/workflows/remoteEntry.json',
    '/remotes/management/remoteEntry.json',
    '/remotes/workflows/../host/remoteEntry.json',
    'https://user@studio.example.test/remotes/workflows/remoteEntry.json',
  ]) {
    await assert.rejects(
      loader(entry, () => assert.fail('unexpected registration')).load('workflows'),
      /Untrusted application location/,
    );
  }
});

test('coalesce concurrent loads, reject incompatible applications and retry with a fresh URL', async () => {
  const urls = [];
  const Application = class {};
  const service = loader('/remotes/workflows/remoteEntry.json', async (url, kind) => {
    urls.push(url);
    assert.equal(kind, 'workflows');
    return {
      loadRemoteModule: async (name, exposed) => {
        assert.equal(name, kind);
        assert.equal(exposed, './Application');
        return { Application, contractVersion: urls.length === 1 ? 2 : 1 };
      },
    };
  });
  const first = service.load('workflows');
  assert.equal(first, service.load('workflows'));
  await assert.rejects(first, /Incompatible application contract/);
  assert.equal(await service.load('workflows'), Application);
  assert.equal(await service.load('workflows'), Application);
  assert.equal(urls.length, 2);
  assert.notEqual(urls[0], urls[1]);
});
