import Keycloak from 'keycloak-js';

// Complete the browser flow inside the popup so Studio never serializes a pending form.
export async function verificationWindow(nonce: string, acr: string): Promise<void> {
  const opener = window.opener;
  const origin = window.location.origin;
  try {
    const response = await fetch('/api/v1/auth/config', { cache: 'no-store' });
    if (!response.ok) throw new Error('Sign-in unavailable');
    const client = new Keycloak(await response.json());
    const authenticated = await client.init({
      checkLoginIframe: false,
      pkceMethod: 'S256',
      responseMode: 'fragment',
    });
    if (!authenticated) {
      await client.login({
        redirectUri: origin + '/?' + new URLSearchParams({ verify: nonce, acr }),
        prompt: 'login',
        acr: { essential: true, values: [acr] },
      });
      return;
    }
    opener.postMessage(
      { nonce, subject: client.subject, token: client.token, exp: client.tokenParsed?.exp },
      origin,
    );
  } catch {
    opener.postMessage({ nonce }, origin);
  }
}
