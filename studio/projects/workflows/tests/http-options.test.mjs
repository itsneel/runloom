import assert from 'node:assert/strict';
import test from 'node:test';
import { loadTypeScript } from './helpers/load-typescript.mjs';

const { httpLists, updateList } = loadTypeScript(
  new URL('../src/app/features/builder/model/http-options.ts', import.meta.url),
);

const error = (key, names) => httpLists({ [key]: names }).find((list) => list.key === key).error;

const secretErrors = (allowed_secrets) =>
  httpLists({ secret_headers: { Authorization: { secret: '${input.auth}', allowed_secrets } } })[0]
    .error;

test('each dynamic secret header owns its list and keeps other request settings intact', () => {
  const http = {
    method: 'POST',
    url: 'https://api.example.com',
    body: { id: '${input.id}' },
    handled_statuses: [409],
    headers: { Accept: 'application/json' },
    secret_headers: {
      authorization: { secret: '${input.secret}', prefix: 'Basic ', allowed_secrets: ['alpha'] },
      'X-Api-Key': { secret: '${input.key}' },
      'X-Static': { secret: 'fixed' },
    },
  };
  const lists = httpLists(http);
  assert.deepEqual(Array.from(lists, (list) => list.header).filter(Boolean), [
    'authorization',
    'X-Api-Key',
  ]);
  assert.match(lists[1].error, /at least one/);
  const changed = updateList(http, lists[1], 0, 'beta');
  assert.deepEqual(JSON.parse(JSON.stringify(changed)), {
    ...http,
    secret_headers: {
      ...http.secret_headers,
      'X-Api-Key': { secret: '${input.key}', allowed_secrets: ['beta'] },
    },
  });
  assert.equal(http.secret_headers['X-Api-Key'].allowed_secrets, undefined);
  assert.equal(httpLists(changed)[1].error, '');
  const fixed = httpLists({
    secret_headers: { Authorization: { secret: 'alpha', allowed_secrets: ['alpha'] } },
  });
  assert.match(fixed[0].error, /remove allowed_secrets/);
  assert.match(secretErrors(['alpha', 'alpha']), /duplicate/);
  assert.match(secretErrors(['Bad Name']), /lowercase/);
  assert.match(secretErrors(Array.from({ length: 17 }, (_, i) => 'key-' + i)), /16/);
});

test('response headers are unique without regard to case and limited to safe names', () => {
  const headers = (names) => error('response_headers', names);
  assert.equal(headers(['Link', 'X-Message-Id', 'Idempotency-Key']), '');
  assert.match(headers(['Link', 'LINK']), /duplicate/);
  for (const name of [
    'Authorization',
    'Set-Cookie',
    'Location',
    'X-Key',
    'Refresh',
    'X-Session',
    'a.b',
    '_bad',
  ]) {
    assert.ok(headers([name]), name);
  }
  const names = Array.from({ length: 16 }, (_, i) => 'X-' + i);
  assert.equal(headers(names), '');
  assert.match(headers([...names, 'X-Extra']), /16/);
  const http = { response_headers: ['Link'], unredacted_keys: ['page_tokens'] };
  const changed = updateList(http, httpLists(http)[0], 0, null);
  assert.equal('response_headers' in changed, false);
  assert.equal(changed.unredacted_keys, http.unredacted_keys);
});

test('visible response keys follow the server pagination and usage examples', () => {
  const keys = (names) => error('unredacted_keys', names);
  const names = [
    'page_tokens',
    'token_usage',
    'next_page_token',
    'nextPageToken',
    'input_tokens',
    'cursor_token',
    'promptTokenCount',
    'totalTokenCount',
    'cached_tokens',
    'reasoning_tokens',
    'tokens_used',
    'deltaToken',
    'skipToken',
    'change_token',
    'start_page_token',
    'page_token_v2',
  ];
  assert.equal(keys(names), '');
  assert.match(keys([...names, 'tokenizer']), /16/);
  assert.equal(
    keys([
      'tokenized',
      'tokenizer',
      'prompt_tokens_details',
      'secretary',
      'SECRETARIAT',
      'secretaries_count',
    ]),
    '',
  );
  assert.match(keys(['page_tokens', 'PAGE_TOKENS']), /duplicate/);
  for (const name of [
    'normal',
    'token',
    'pageTokenSecret',
    'access_token',
    'refreshToken',
    'api_key',
    'session_cookie',
    'AWSSECRETKEY',
    'DATABASEPASSWORD',
    'token_v2',
    'secretarypassword',
    ' token_usage',
  ]) {
    assert.ok(keys([name]), name);
  }
});

test('malformed imported lists are reported without rendering or coercing their contents', () => {
  for (const value of [null, 'text', { name: 'value' }, [1]]) {
    const [list] = httpLists({ secret_headers: { broken: null }, response_headers: value });
    assert.match(list.error, /array/);
    assert.equal(list.names.length, 0);
    assert.ok(list.malformed);
  }
});
