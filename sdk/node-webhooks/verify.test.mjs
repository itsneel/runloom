import assert from 'node:assert/strict';
import test from 'node:test';
import { verify } from './verify.mjs';

test('accepts the previous signing key during rotation and rejects changed or stale events', () => {
  const headers = { 'webhook-id': 'evt_example', 'webhook-timestamp': '1800000000',
    'webhook-signature': 'v1,unrelated v1,tLAQK07IOS6T3fxFUFXor9asdNjdD9rfFAcUC5aXKQA=' };
  const key = 'whsec_' + Buffer.alloc(32).toString('base64');
  const now = 1800000000000;
  assert.ok(verify(headers, Buffer.from('{}'), key, now));
  assert.ok(!verify(headers, Buffer.from('{ }'), key, now));
  assert.ok(!verify(headers, Buffer.from('{}'), key, now + 301000));
  assert.ok(!verify(headers, Buffer.from('{}'), key, now - 301000));
});
