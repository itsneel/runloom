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
}
