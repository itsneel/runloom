import { computed, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { toObservable, toSignal } from '@angular/core/rxjs-interop';
import { catchError, of, startWith, switchMap } from 'rxjs';
import { AuthService } from '@runloom/studio-platform';

export interface StorageChoice {
  id: string;
  name?: string;
  provider: string;
  existing_files?: boolean;
}
interface StorageCatalog {
  items: StorageChoice[];
  default_id?: string;
}

// The editor and node picker share one list for the selected team.
export function injectTeamStorage() {
  const auth = inject(AuthService);
  const http = inject(HttpClient);
  const endpoint = computed(() => {
    const org = auth.organizationId();
    const team = auth.teamId();
    return org && team
      ? '/api/v1/studio/orgs/' +
          encodeURIComponent(org) +
          '/teams/' +
          encodeURIComponent(team) +
          '/storage-connections'
      : '';
  });
  return toSignal(
    toObservable(endpoint).pipe(
      switchMap((url) =>
        url
          ? http.get<StorageCatalog>(url).pipe(
              startWith(null),
              catchError(() => of(null)),
            )
          : of(null),
      ),
    ),
  );
}
