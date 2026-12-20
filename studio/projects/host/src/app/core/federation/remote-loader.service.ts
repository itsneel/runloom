import { inject, Injectable, InjectionToken, Type } from '@angular/core';
import type { initFederation } from '@angular-architects/native-federation';
import { ApplicationKind } from '@runloom/studio-platform';
export type HostedApplication = ApplicationKind | 'platform';

export type Federation = Awaited<ReturnType<typeof initFederation>>;
export const FEDERATION = new InjectionToken<Federation>('Studio federation');

interface RemoteApplication {
  contractVersion: number;
  Application: Type<unknown>;
}

@Injectable({ providedIn: 'root' })
export class RemoteLoader {
  private readonly runtime = inject(FEDERATION);
  private readonly loaded = new Map<HostedApplication, Promise<Type<unknown>>>();
  private attempts = 0;

  public load(kind: HostedApplication): Promise<Type<unknown>> {
    const cached = this.loaded.get(kind);
    if (cached) return cached;
    const result = this.fetch(kind).catch((error) => {
      this.loaded.delete(kind);
      throw error;
    });
    this.loaded.set(kind, result);
    return result;
  }

  private async fetch(kind: HostedApplication): Promise<Type<unknown>> {
    const response = await fetch('/federation.manifest.json', {
      cache: 'no-cache',
      signal: AbortSignal.timeout(15000),
    });
    if (!response.ok) throw new Error('Application manifest unavailable');
    const manifest = await response.json();
    if (typeof manifest[kind] !== 'string') throw new Error('Application not configured');
    const url = new URL(manifest[kind], window.location.origin);
    // Remote JavaScript has host privileges. Only operator-controlled, same-origin assets are accepted.
    if (
      url.origin !== window.location.origin ||
      !url.pathname.startsWith(`/remotes/${kind}/`) ||
      url.username ||
      url.password ||
      url.hash
    ) {
      throw new Error('Untrusted application location');
    }
    url.searchParams.set('load', String(++this.attempts));
    const federation = await this.runtime.initRemoteEntry(url.href, kind);
    const remote = await federation.loadRemoteModule<RemoteApplication>(kind, './Application');
    if (remote.contractVersion !== 1 || !remote.Application)
      throw new Error('Incompatible application contract');
    return remote.Application;
  }
}
