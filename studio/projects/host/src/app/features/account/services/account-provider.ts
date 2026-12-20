import { Injectable, inject } from '@angular/core';
import { AuthService } from '@runloom/studio-platform';

interface AccountAttribute {
  name: string;
  readOnly?: boolean;
  required?: boolean;
}

export interface AccountDetails {
  username: string;
  firstName?: string;
  lastName?: string;
  email?: string;
  emailVerified?: boolean;
  attributes?: Record<string, string[]>;
  userProfileMetadata?: { attributes: AccountAttribute[] };
}

export interface AccountDevice {
  os?: string;
  sessions: { id: string; browser?: string; current?: boolean; lastAccess: number }[];
}

@Injectable({ providedIn: 'root' })
export class AccountProvider {
  private readonly auth = inject(AuthService);

  public get consoleUrl(): string | undefined {
    const config = this.auth.config;
    if (!config) return undefined;
    const base = new URL(config.url, window.location.origin);
    base.pathname =
      base.pathname.replace(/\/$/, '') +
      '/realms/' +
      encodeURIComponent(config.realm) +
      '/account/';
    base.search = base.hash = '';
    return base.href;
  }

  private async request(path: string, method = 'GET', body?: unknown): Promise<Response> {
    const base = this.consoleUrl;
    if (!base) throw new Error('Sign-in provider is unavailable.');
    const response = await fetch(base + path, {
      method,
      headers: {
        Authorization: 'Bearer ' + (await this.auth.bearer()),
        Accept: 'application/json',
        ...(body ? { 'Content-Type': 'application/json' } : {}),
      },
      body: body ? JSON.stringify(body) : undefined,
      cache: 'no-store',
      redirect: 'error',
    });
    if (!response.ok) throw new Error('The sign-in provider could not complete this request.');
    return response;
  }

  public async details(): Promise<AccountDetails> {
    return (await this.request('?userProfileMetadata=true')).json();
  }

  public async saveName(
    account: AccountDetails,
    firstName: string,
    lastName: string,
  ): Promise<void> {
    // The provider updates an entire profile. Retain custom attributes and the registered email.
    await this.request('', 'POST', {
      username: account.username,
      email: account.email,
      attributes: account.attributes,
      firstName,
      lastName,
    });
  }

  public async devices(): Promise<AccountDevice[]> {
    return (await this.request('sessions/devices')).json();
  }

  public async signOutOtherSessions(id?: string): Promise<void> {
    // Keycloak excludes the current session from the collection DELETE by default.
    await this.request(
      id ? 'sessions/' + encodeURIComponent(id) : 'sessions?current=false',
      'DELETE',
    );
  }

  public async passwordInfo(): Promise<{ local: boolean; created?: number }> {
    interface Container {
      type: string;
      userCredentialMetadatas?: { credential?: { createdDate?: number } }[];
    }
    const credentials: Container[] = await (await this.request('credentials')).json();
    const passwords = credentials.find((c) => c.type === 'password')?.userCredentialMetadatas ?? [];
    return { local: passwords.length > 0, created: passwords[0]?.credential?.createdDate };
  }
}
