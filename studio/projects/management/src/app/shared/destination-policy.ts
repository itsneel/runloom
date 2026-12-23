import { DestroyRef, inject, signal } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Subscription, switchMap, timer } from 'rxjs';

// Ask only about the origin. Never send paths or query strings while editing.
export class DestinationPolicy {
  private readonly http = inject(HttpClient);
  private pending?: Subscription;
  private current = '';
  public readonly state = signal<'idle' | 'checking' | 'private' | 'public' | 'error'>('idle');

  public constructor() {
    inject(DestroyRef).onDestroy(() => this.pending?.unsubscribe());
  }

  public check(value: unknown, team: string, allowVariable = false) {
    const url =
      typeof value === 'string'
        ? value.match(/^https:\/\/[^/?#\s@]+(?=[/?#]|$)/i)?.[0] ||
          (allowVariable && value.match(/^\$\{env\.[A-Za-z_][A-Za-z0-9_]*\}/)?.[0]) ||
          ''
        : '';
    const key = team + '|' + url;
    if (key === this.current && this.state() !== 'error') return;
    this.current = key;
    this.pending?.unsubscribe();
    if (!url || !team) {
      this.state.set('idle');
      return;
    }
    this.state.set('checking');
    this.pending = timer(200)
      .pipe(
        switchMap(() =>
          this.http.post<{ requires_auth: boolean }>(
            '/api/v1/studio/environment/check-url',
            { url },
            { headers: { 'X-Runloom-Team': team } },
          ),
        ),
      )
      .subscribe({
        next: (result) => this.state.set(result.requires_auth ? 'private' : 'public'),
        error: () => this.state.set('error'),
      });
  }
}
