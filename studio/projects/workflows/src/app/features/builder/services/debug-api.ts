import type { Command, DebugState, StartRequest } from '../state/debug-session';
import type { NodeRequest, NodeResponse } from '../state/debug-node';
import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { AuthService } from '@runloom/studio-platform';
import { firstValueFrom, takeUntil, fromEvent } from 'rxjs';
import type { WorkflowDefinition } from '../../../core/models/workflow.types';
import type { CheckReport } from '../state/debug-checks';

@Injectable()
export class DebugApi {
  private readonly http = inject(HttpClient);
  private readonly auth = inject(AuthService);
  private readonly team = this.auth.teamId();
  private readonly root = '/api/v1/studio';

  private headers(token = ''): Record<string, string> {
    if (this.auth.teamId() !== this.team || !this.auth.canEdit())
      throw new Error('Editor access changed');
    return { 'X-Runloom-Team': this.team, ...(token ? { 'X-Runloom-Edit-Token': token } : {}) };
  }

  public capabilities(): Promise<{ live_http: boolean }> {
    return firstValueFrom(
      this.http.get<{ live_http: boolean }>(this.root + '/debug-capabilities', {
        headers: this.headers(),
      }),
    );
  }

  public checks(
    definition: WorkflowDefinition,
    input?: Record<string, unknown>,
  ): Promise<CheckReport> {
    return firstValueFrom(
      this.http.post<CheckReport>(
        this.root + '/definitions/checks',
        { definition, input },
        { headers: this.headers() },
      ),
    );
  }

  public testNode(body: NodeRequest, signal: AbortSignal): Promise<NodeResponse> {
    return firstValueFrom(
      this.http
        .post<NodeResponse>(this.root + '/definitions/test-node', body, { headers: this.headers() })
        .pipe(takeUntil(fromEvent(signal, 'abort'))),
    );
  }

  private readonly sessions = this.root + '/debug-sessions';

  public start(body: StartRequest, token: string): Promise<DebugState> {
    return firstValueFrom(
      this.http.post<DebugState>(this.sessions, body, { headers: this.headers(token) }),
    );
  }

  public session(id: string, token: string): Promise<DebugState> {
    return firstValueFrom(
      this.http.get<DebugState>(this.sessions + '/' + encodeURIComponent(id), {
        headers: this.headers(token),
      }),
    );
  }

  public command(id: string, body: Command, token: string): Promise<DebugState> {
    return firstValueFrom(
      this.http.post<DebugState>(this.sessions + '/' + encodeURIComponent(id) + '/commands', body, {
        headers: this.headers(token),
      }),
    );
  }
}

// Store only an opaque pointer. Recovery still requires authenticated GET and a matching snapshot.
export function debugPointer(user: string, team: string, definition: string, id?: string): string {
  if (!user || !team || !definition) return '';
  const key = 'runloom.debug.' + JSON.stringify([user, team, definition]);
  try {
    if (id !== undefined) {
      if (id) sessionStorage.setItem(key, id);
      else sessionStorage.removeItem(key);
    }
    return sessionStorage.getItem(key) ?? '';
  } catch {
    return '';
  }
}
