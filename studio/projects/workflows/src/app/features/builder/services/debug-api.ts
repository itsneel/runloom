import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { AuthService } from '@runloom/studio-platform';
import { firstValueFrom } from 'rxjs';
import type { WorkflowDefinition } from '../../../core/models/workflow.types';
import type { CheckReport } from '../state/debug-checks';

@Injectable()
export class DebugApi {
  private readonly http = inject(HttpClient);
  private readonly team = inject(AuthService).teamId();
  private readonly root = '/api/v1/studio';

  private headers(token = ''): Record<string, string> {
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
}
