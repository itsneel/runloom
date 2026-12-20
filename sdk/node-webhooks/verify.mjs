import { createHmac, timingSafeEqual } from 'node:crypto';

// Pass the incoming Node request headers and an unparsed Buffer.
export function verify(headers, body, secret, now = Date.now()) {
  const id = headers['webhook-id'];
  const stamp = headers['webhook-timestamp'];
  if (
    !id ||
    typeof stamp !== 'string' ||
    !/^\d+$/.test(stamp) ||
    !Number.isFinite(now) ||
    Math.abs(Math.floor(now / 1000) - Number(stamp)) > 300 ||
    !Buffer.isBuffer(body) ||
    !/^whsec_[A-Za-z0-9+/]{43}=$/.test(secret)
  )
    return false;
  const mac = createHmac('sha256', Buffer.from(secret.slice(6), 'base64'))
    .update(id + '.' + stamp + '.')
    .update(body)
    .digest('base64');
  const expected = Buffer.from('v1,' + mac);
  return String(headers['webhook-signature'] || '')
    .split(/\s+/)
    .some((value) => {
      const candidate = Buffer.from(value);
      return candidate.length === expected.length && timingSafeEqual(candidate, expected);
    });
}

// New Runloom destinations use the complete signing key and a hex digest.
// Deduplicate webhook-id after verification. Keep verify for Standard Webhooks.
export function verifyRunloom(headers, body, secret, now = Date.now()) {
  const id = headers['webhook-id'];
  const stamp = headers['webhook-timestamp'];
  const signature = headers['webhook-signature'];
  if (
    typeof id !== 'string' ||
    !id ||
    /[.,\s]/.test(id) ||
    typeof stamp !== 'string' ||
    !/^(0|[1-9]\d*)$/.test(stamp) ||
    !Number.isFinite(now) ||
    Math.abs(Math.floor(now / 1000) - Number(stamp)) > 300 ||
    !Buffer.isBuffer(body) ||
    !/^whsec_[A-Za-z0-9+/]{43}=$/.test(secret) ||
    typeof signature !== 'string' ||
    !/^sha256=[0-9a-f]{64}$/.test(signature)
  )
    return false;
  const mac = createHmac('sha256', secret)
    .update(id + '.' + stamp + '.')
    .update(body)
    .digest('hex');
  return timingSafeEqual(Buffer.from(signature), Buffer.from('sha256=' + mac));
}
