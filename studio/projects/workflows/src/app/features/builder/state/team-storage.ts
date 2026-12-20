import { effect, inject, signal } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { AuthService } from '@runloom/studio-platform';

export interface StorageChoice {
  id: string;
  name?: string;
  provider: string;
  existing_files?: boolean;
  writable?: boolean;
}
interface StorageCatalog {
  items: StorageChoice[];
  default_id?: string;
}

// The editor and node picker share one list for the selected team.
export function injectTeamStorage() {
  const auth = inject(AuthService);
  const http = inject(HttpClient);
  const catalog = signal<StorageCatalog | null>(null);
  effect((onCleanup) => {
    const org = auth.organizationId();
    const team = auth.teamId();
    catalog.set(null);
    if (!org || !team) return;

    const url = `/api/v1/studio/orgs/${encodeURIComponent(org)}/teams/${encodeURIComponent(team)}/storage-connections`;
    const request = http.get<StorageCatalog>(url).subscribe({
      next: (result) => catalog.set(result),
      error: () => catalog.set(null),
    });
    onCleanup(() => request.unsubscribe());
  });
  return catalog.asReadonly();
}

interface OAuthChoice {
  id: string;
  name: string;
  enabled: boolean;
  oauth?: { origin: string; reconnect?: boolean };
}

export function injectOAuthChoices() {
  const auth = inject(AuthService);
  const http = inject(HttpClient);
  const choices = signal<OAuthChoice[]>([]);
  effect((cleanup) => {
    const org = auth.organizationId(),
      team = auth.teamId();
    choices.set([]);
    if (!org || !team) return;
    const request = http
      .get<{ items: OAuthChoice[] }>(
        '/api/v1/studio/orgs/' +
          encodeURIComponent(org) +
          '/teams/' +
          encodeURIComponent(team) +
          '/connections',
      )
      .subscribe({
        next: (r) => choices.set(r.items.filter((c) => c.oauth && c.enabled)),
        error: () => choices.set([]),
      });
    cleanup(() => request.unsubscribe());
  });
  return choices.asReadonly();
}
