export interface Signing {
  content: 'id_timestamp_body' | 'timestamp_body' | 'body';
  encoding: 'hex' | 'base64';
  header: string;
  prefix: string;
}

export function defaultSigning(): Signing {
  return {
    content: 'id_timestamp_body',
    encoding: 'hex',
    header: 'Webhook-Signature',
    prefix: 'sha256=',
  };
}

export function exampleMessage(content: Signing['content']): string {
  const id = content === 'id_timestamp_body' ? 'evt_123.' : '';
  const stamp = content === 'body' ? '' : '1797465600.';
  return id + stamp + '{"amount":500}';
}

// Use public sample data only. Never use a real or imported destination key for previews.
export async function exampleDigest(
  content: Signing['content'],
  encoding: Signing['encoding'],
): Promise<string> {
  const bytes = new TextEncoder();
  const key = await crypto.subtle.importKey(
    'raw',
    bytes.encode('sample-key-for-preview-only'),
    { name: 'HMAC', hash: 'SHA-256' },
    false,
    ['sign'],
  );
  const digest = new Uint8Array(
    await crypto.subtle.sign('HMAC', key, bytes.encode(exampleMessage(content))),
  );
  const encoded =
    encoding === 'hex'
      ? Array.from(digest, (b) => b.toString(16).padStart(2, '0')).join('')
      : btoa(String.fromCharCode(...digest));
  return encoded.slice(0, 18) + '…' + encoded.slice(-8);
}
