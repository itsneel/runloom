import type { WorkflowStep } from '../../../core/models/workflow.types';

export type HTTPConfig = NonNullable<WorkflowStep['http']>;
type ListKey = 'allowed_secrets' | 'response_headers' | 'unredacted_keys';
export interface HTTPList {
  key: ListKey;
  header?: string;
  label: string;
  placeholder: string;
  names: string[];
  error: string;
  malformed: boolean;
}

export const listLimit = 16;
export const FIXED_SECRET_NAME = /^[a-z][a-z0-9-]{0,63}$/;
const secretExpression = /^\$\{[a-zA-Z0-9_.-]+\}$/;
const responseHeader = /^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$/;
const blockedHeader =
  /cookie|auth|session|password|passwd|credential|signature|signing|jwt|csrf|xsrf|bearer|phpsessid|token|secret|key|^(?:location|content-location|refresh)$/i;

// Mirror the key-name checks in internal/definition/http.go for inline feedback.
// The server still validates the definition and masks credentials at runtime.
const tokenPrefixes = new Set(
  (
    'page pagination next prev previous continuation cursor sync delta skip change start sort bookmark ' +
    'offset batch chunk scroll idempotency correlation count total prompt input output completion ' +
    'cached reasoning usage max min limit'
  ).split(' '),
);
const tokenSuffixes = new Set('count usage used limit total budget remaining details'.split(' '));

function safeKey(key: string): boolean {
  const parts = key
    .replace(/([\p{Ll}\p{Nd}])(\p{Lu})/gu, '$1 $2')
    .replace(/(\p{Lu})(\p{Lu}\p{Ll})/gu, '$1 $2')
    .toLowerCase()
    .split(/[^\p{L}\p{Nd}]+/u)
    .filter(Boolean);
  const joined = parts.join('');
  const words = joined.replace(
    /secretary|secretaries|secretariat|secretion|credentialing|credentialed/g,
    '',
  );
  if (
    /password|passwd|passphrase|passcode|secret|credential|apikey|privatekey|accesskey|signingkey|authorization|bearer|cookie/.test(
      words,
    )
  )
    return false;
  if (!joined.includes('token')) {
    return (
      !parts.some((part) =>
        /^(pwd|secrets?|sessions?|sessionid|jwts?|csrf|xsrf|oauth2?|signatures?|signing|auth|authn|authz|authcode|authkey|otp|hmac)$/.test(
          part,
        ),
      ) && !/(^| )(encryption|master) key( |$)/.test(parts.join(' '))
    );
  }
  if (parts.length === 1) return joined === 'tokenizer' || joined === 'tokenized';
  const index = parts.findIndex((part) => part === 'token' || part === 'tokens');
  return (
    index >= 0 &&
    parts.slice(0, index).every((part) => tokenPrefixes.has(part)) &&
    parts
      .slice(index + 1)
      .every((part) => tokenSuffixes.has(part) || (index > 0 && /^v[0-9]+$/.test(part)))
  );
}

function listError(key: ListKey, names: string[]): string {
  if (names.length > listLimit) return 'Remove extra entries. The limit is 16.';
  if (key === 'allowed_secrets' && !names.length) return 'Choose at least one team secret name.';
  const seen = new Set<string>();
  for (const name of names) {
    const lower = name.toLowerCase();
    if (seen.has(lower)) return 'Remove the duplicate name. Letter case is ignored.';
    seen.add(lower);
    if (key === 'allowed_secrets') {
      if (!FIXED_SECRET_NAME.test(name))
        return 'Start with a lowercase letter and use up to 64 lowercase letters, digits or hyphens.';
    } else if (key === 'response_headers') {
      if (!responseHeader.test(name))
        return 'Start with a letter or digit and use up to 100 letters, digits, hyphens or underscores.';
      if (lower !== 'idempotency-key' && blockedHeader.test(name))
        return 'Credential, authentication and redirect headers cannot be exposed.';
    } else {
      if (!name || name.trim() !== name || new TextEncoder().encode(name).length > 100)
        return 'Use a key of 1–100 bytes with no surrounding spaces.';
      if (!/token|secret|password|authorization|cookie|api_key/i.test(name))
        return 'This key is already visible. Only automatically masked keys need an exception.';
      if (!safeKey(name)) return 'Credentials and ambiguous token names must stay masked.';
    }
  }
  return '';
}

export function httpLists(http: HTTPConfig): HTTPList[] {
  const lists: HTTPList[] = [];

  function add(
    key: ListKey,
    label: string,
    placeholder: string,
    value: unknown = [],
    header?: string,
  ) {
    const malformed = !Array.isArray(value) || value.some((name) => typeof name !== 'string');
    const names = malformed ? [] : value;
    lists.push({
      key,
      header,
      label,
      placeholder,
      names,
      malformed,
      error: malformed
        ? 'Use an array of names in the request configuration JSON.'
        : listError(key, names),
    });
  }
  for (const [header, ref] of Object.entries(http.secret_headers ?? {})) {
    if (typeof ref?.secret !== 'string') continue;
    if (secretExpression.test(ref.secret)) {
      add(
        'allowed_secrets',
        'Allowed secrets for ' + header,
        'Team secret name',
        ref.allowed_secrets,
        header,
      );
    } else if (ref.allowed_secrets != null) {
      lists.push({
        key: 'allowed_secrets',
        header,
        label: 'Allowed secrets for ' + header,
        placeholder: '',
        names: [],
        malformed: true,
        error:
          'Use a single expression for the secret or remove allowed_secrets from the request JSON.',
      });
    }
  }
  add('response_headers', 'Response headers', 'X-Message-Id', http.response_headers);
  add('unredacted_keys', 'Visible response keys', 'page_tokens', http.unredacted_keys);
  return lists;
}

export function updateList(
  http: HTTPConfig,
  list: HTTPList,
  index: number,
  value: string | null,
): HTTPConfig {
  const names = [...list.names];
  if (value === null || (!value && index === names.length - 1)) names.splice(index, 1);
  else names[index] = value;
  if (list.key === 'allowed_secrets') {
    const header = list.header!;
    const ref = { ...http.secret_headers![header], allowed_secrets: names };
    return { ...http, secret_headers: { ...http.secret_headers, [header]: ref } };
  }
  const next = { ...http };
  if (names.length) next[list.key] = names;
  else delete next[list.key];
  return next;
}
