import { inject, Injectable, signal } from '@angular/core';
import Keycloak from 'keycloak-js';
import { AuthService } from '@runloom/studio-platform';

export interface PlatformIdentity {
  role: string;
  organization_deletion_enabled?: boolean;
  step_up_acr?: string;
  permissions: string[];
}

@Injectable({ providedIn: 'root' })
export class PlatformAccess {
  private readonly auth = inject(AuthService);
  public readonly identity = signal<PlatformIdentity>({ role: '', permissions: [] });

  public async refresh(): Promise<PlatformIdentity> {
    try {
      const identity = await this.auth.request<PlatformIdentity>('/api/v1/platform/me');
      this.identity.set(identity);
      return identity;
    } catch (error) {
      this.identity.set({ role: '', permissions: [] });
      throw error;
    }
  }

  public async verify(): Promise<void> {
    const acr = this.identity().step_up_acr;
    if (!acr || !this.auth.config) throw new Error('Reload the platform console and try again.');
    // Start a redirect only. Host's normal startup handles the callback and
    // redeems the shared Keycloak state, nonce and PKCE verifier.
    const client = new Keycloak(this.auth.config);
    await client.init({ pkceMethod: 'S256', checkLoginIframe: false, responseMode: 'query' });
    await client.login({
      redirectUri: window.location.origin + window.location.pathname,
      prompt: 'login',
      acr: { essential: true, values: [acr] },
    });
  }

  public canDeleteOrganizations(): boolean {
    const identity = this.identity();
    return (
      identity.role === 'platform_admin' &&
      identity.organization_deletion_enabled === true &&
      !identity.step_up_acr &&
      this.can('platform.organizations.configure')
    );
  }

  public can(permission: string): boolean {
    return this.identity().permissions.includes(permission);
  }
}
