import type { AuthoringDraftRequest } from '@runloom/studio-platform';
import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import type { PromptEntry, PromptTemplate, VariableHint } from '../models/prompt.types';
import type { NodeCatalog } from '../models/integration.types';
import { AuthService } from '@runloom/studio-platform';
export interface EditLockStatus {
  locked: boolean;
  owner?: string;
  owner_name?: string;
  expires_at?: string;
  writing: boolean;
  ttl_seconds: number;
}
import {
  DefinitionSummary,
  NodeAttribution,
  DefinitionHistory,
  RunStatus,
  RunHistory,
  WorkflowRunRecord,
  WorkflowDefinition,
  WorkflowProject,
  RetirementConsent,
} from '../models/workflow.types';

@Injectable()
export class WorkflowApiService {
  public deleteProject(id: string): Promise<void> {
    return firstValueFrom(
      this.http.delete<void>(`/api/v1/studio/projects/${encodeURIComponent(id)}`),
    );
  }

  public deleteDraftWorkflow(id: string): Promise<void> {
    return firstValueFrom(
      this.http.delete<void>(`/api/v1/studio/definitions/${encodeURIComponent(id)}`, {
        headers: this.editHeaders(id),
      }),
    );
  }

  public nodeCatalog(): Promise<NodeCatalog> {
    return firstValueFrom(this.http.get<NodeCatalog>('/api/v1/studio/catalog'));
  }

  public prompts(): Promise<PromptEntry[]> {
    return firstValueFrom(this.http.get<PromptEntry[]>('/api/v1/studio/prompts'));
  }

  public prompt(id: string, version = 0): Promise<PromptEntry> {
    return firstValueFrom(
      this.http.get<PromptEntry>(
        `/api/v1/studio/prompts/${encodeURIComponent(id)}?version=${version}`,
      ),
    );
  }

  public promptHistory(id: string): Promise<PromptEntry[]> {
    return firstValueFrom(
      this.http.get<PromptEntry[]>(`/api/v1/studio/prompts/${encodeURIComponent(id)}/history`),
    );
  }

  public savePrompt(entry: Partial<PromptEntry>, publish: boolean): Promise<PromptEntry> {
    return firstValueFrom(
      this.http.post<PromptEntry>(
        `/api/v1/studio/prompts/${encodeURIComponent(entry.id!)}/${publish ? 'publish' : 'save'}`,
        entry,
      ),
    );
  }

  public previewPrompt(
    template: PromptTemplate,
    inputs: Record<string, unknown>,
  ): Promise<unknown> {
    return firstValueFrom(this.http.post('/api/v1/studio/prompts/preview', { template, inputs }));
  }

  public testPrompt(
    definition_id: string,
    template: PromptTemplate,
    inputs: Record<string, unknown>,
    model?: string,
  ): Promise<{ workflow_id: string }> {
    return firstValueFrom(
      this.http.post<{ workflow_id: string }>('/api/v1/studio/prompts/test', {
        definition_id,
        template,
        inputs,
        model,
      }),
    );
  }

  public variables(definition: WorkflowDefinition, step_id: string): Promise<VariableHint[]> {
    return firstValueFrom(
      this.http.post<VariableHint[]>('/api/v1/studio/variables', { definition, step_id }),
    );
  }
  private readonly editTokens = new Map<string, string>();

  public setEditToken(id: string, token?: string): void {
    if (token) this.editTokens.set(id, token);
    else this.editTokens.delete(id);
  }

  private editHeaders(id: string): Record<string, string> {
    const token = this.editTokens.get(id);
    return token ? { 'X-Runloom-Edit-Token': token } : {};
  }

  public editLock(id: string, method = 'GET', token = ''): Promise<EditLockStatus> {
    return firstValueFrom(
      this.client.request<EditLockStatus>(
        method,
        `/api/v1/studio/definitions/${encodeURIComponent(id)}/edit-lock`,
        {
          headers: {
            'X-Runloom-Team': this.team,
            ...(token ? { 'X-Runloom-Edit-Token': token } : {}),
          },
        },
      ),
    );
  }
  private readonly client = inject(HttpClient);
  // A studio instance stays bound to its original team, including async chains
  // which finish after the user switches to a different workspace.
  private readonly team = inject(AuthService).teamId();
  private readonly http = {
    get: <T>(url: string) => this.client.get<T>(url, { headers: { 'X-Runloom-Team': this.team } }),
    delete: <T>(url: string, options?: { headers?: Record<string, string> }) =>
      this.client.delete<T>(url, { headers: { ...options?.headers, 'X-Runloom-Team': this.team } }),
    post: <T>(
      url: string,
      body: unknown,
      options?: { headers?: Record<string, string>; timeout?: number },
    ) =>
      this.client.post<T>(url, body, {
        ...options,
        headers: { ...options?.headers, 'X-Runloom-Team': this.team },
      }),
  };

  public health(): Promise<{
    status: string;
    temporal: boolean;
    database?: boolean;
    database_driver?: string;
  }> {
    return firstValueFrom(
      this.http.get<{
        status: string;
        temporal: boolean;
        database?: boolean;
        database_driver?: string;
      }>('/api/v1/health'),
    );
  }

  public listDefinitions(): Promise<DefinitionSummary[]> {
    return firstValueFrom(this.http.get<DefinitionSummary[]>('/api/v1/studio/definitions'));
  }

  public testCode(
    code: { runtime: string; source: string },
    input: Record<string, unknown>,
  ): Promise<{ output: unknown }> {
    return firstValueFrom(
      // Allow for a 30s runner queue and the 6s process deadline, plus transport.
      this.http.post<{ output: unknown }>(
        '/api/v1/studio/code/test',
        { code, input },
        { timeout: 45000 },
      ),
    );
  }

  private readonly org = inject(AuthService).organizationId();

  public async secretNames(): Promise<string[]> {
    const path =
      '/api/v1/studio/orgs/' +
      encodeURIComponent(this.org) +
      '/teams/' +
      encodeURIComponent(this.team) +
      '/secrets';
    const { items } = await firstValueFrom(this.http.get<{ items: { name: string }[] }>(path));
    return items.map((item) => item.name);
  }

  public reviewGroups(): Promise<string[]> {
    return firstValueFrom(
      this.http.get<string[]>(
        '/api/v1/studio/orgs/' +
          encodeURIComponent(this.org) +
          '/teams/' +
          encodeURIComponent(this.team) +
          '/review-groups',
      ),
    );
  }

  public listProjects(): Promise<WorkflowProject[]> {
    return firstValueFrom(this.http.get<WorkflowProject[]>('/api/v1/studio/projects'));
  }

  public createProject(name: string): Promise<WorkflowProject> {
    return firstValueFrom(this.http.post<WorkflowProject>('/api/v1/studio/projects', { name }));
  }

  public renameProject(id: string, name: string): Promise<WorkflowProject> {
    return firstValueFrom(
      this.http.post<WorkflowProject>(`/api/v1/studio/projects/${encodeURIComponent(id)}/rename`, {
        name,
      }),
    );
  }

  public moveToProject(id: string, projectId: string): Promise<unknown> {
    return firstValueFrom(
      this.http.post(
        `/api/v1/studio/definitions/${encodeURIComponent(id)}/project`,
        { project_id: projectId },
        { headers: this.editHeaders(id) },
      ),
    );
  }

  public async applyAuthoringDraft(request: AuthoringDraftRequest): Promise<void> {
    const query = new URLSearchParams({
      authoring_version: '2',
      workflow_id: request.workflowId,
      org_id: request.orgId,
      team_id: request.teamId,
    });
    try {
      await firstValueFrom(
        this.http.post(
          '/api/v1/studio/assistant/conversations/' +
            encodeURIComponent(request.conversationId) +
            '/jobs/' +
            encodeURIComponent(request.jobId) +
            '/apply?' +
            query,
          {
            approved: true,
            proposal_hash: request.proposalHash,
            revert: (request as AuthoringDraftRequest & { revert?: boolean }).revert,
          },
          { headers: this.editHeaders(request.workflowId) },
        ),
      );
    } catch (error) {
      const detail = (error as { error?: { detail?: unknown } }).error?.detail;
      throw new Error(
        typeof detail === 'string'
          ? detail
          : 'Lumi could not save this draft. Check your connection and retry saving.',
      );
    }
  }

  public getDefinition(id: string, version?: number): Promise<WorkflowDefinition> {
    const suffix = version === undefined ? '' : `?version=${version}`;
    return firstValueFrom(
      this.http.get<WorkflowDefinition>(
        `/api/v1/studio/definitions/${encodeURIComponent(id)}${suffix}`,
      ),
    );
  }

  public validate(
    definition: WorkflowDefinition,
  ): Promise<{ valid: boolean; definition: WorkflowDefinition }> {
    return firstValueFrom(
      this.http.post<{ valid: boolean; definition: WorkflowDefinition }>(
        '/api/v1/studio/definitions/validate',
        definition,
      ),
    );
  }

  public save(
    definition: WorkflowDefinition,
    message: string,
    projectId: string,
    renames: Record<string, string> = {},
  ): Promise<WorkflowDefinition> {
    return firstValueFrom(
      this.http.post<WorkflowDefinition>('/api/v1/studio/definitions', definition, {
        headers: {
          ...this.editHeaders(definition.id),
          'X-Runloom-Actor': 'studio-user',
          'X-Runloom-Commit-Message': message,
          'X-Runloom-Project': projectId,
          ...(Object.keys(renames).length
            ? { 'X-Runloom-Node-Renames': JSON.stringify(renames) }
            : {}),
        },
      }),
    );
  }

  public retire(id: string, throughVersion: number, consent?: RetirementConsent): Promise<void> {
    return firstValueFrom(
      this.http.post<void>(
        `/api/v1/studio/definitions/${encodeURIComponent(id)}/retire`,
        { through_version: throughVersion, ...consent },
        { headers: this.editHeaders(id) },
      ),
    );
  }

  public publish(id: string, message: string, fingerprint?: string): Promise<WorkflowDefinition> {
    return firstValueFrom(
      this.http.post<WorkflowDefinition>(
        `/api/v1/studio/definitions/${encodeURIComponent(id)}/publish`,
        { message },
        {
          headers: {
            ...this.editHeaders(id),
            'X-Runloom-Actor': 'studio-user',
            ...(fingerprint ? { 'X-Runloom-Check-Fingerprint': fingerprint } : {}),
            ...(/^[\x20-\x7e]+$/.test(message) ? { 'X-Runloom-Commit-Message': message } : {}),
          },
        },
      ),
    );
  }

  public nodeAttribution(id: string, version: number): Promise<Record<string, NodeAttribution>> {
    return firstValueFrom(
      this.http.get<Record<string, NodeAttribution>>(
        `/api/v1/studio/definitions/${encodeURIComponent(id)}/node-attribution?version=${version}`,
      ),
    );
  }

  public definitionHistory(id: string): Promise<DefinitionHistory> {
    return firstValueFrom(
      this.http.get<DefinitionHistory>(
        `/api/v1/studio/definitions/${encodeURIComponent(id)}/history`,
      ),
    );
  }

  public restoreCommit(id: string, commitId: string, message: string): Promise<WorkflowDefinition> {
    return firstValueFrom(
      this.http.post<WorkflowDefinition>(
        `/api/v1/studio/definitions/${encodeURIComponent(id)}/commits/${encodeURIComponent(commitId)}/restore`,
        { message },
        { headers: { ...this.editHeaders(id), 'X-Runloom-Actor': 'studio-user' } },
      ),
    );
  }

  public startRun(
    definitionId: string,
    version: number | undefined,
    input: unknown,
  ): Promise<{ workflow_id: string }> {
    return firstValueFrom(
      this.http.post<{ workflow_id: string }>('/api/v1/studio/runs', {
        definition_id: definitionId,
        ...(version ? { version } : {}),
        input,
      }),
    );
  }

  public testDraft(
    definition: WorkflowDefinition,
    input: unknown,
  ): Promise<{ workflow_id: string; run_id?: string }> {
    return firstValueFrom(
      this.http.post<{ workflow_id: string; run_id?: string }>(
        `/api/v1/studio/definitions/${encodeURIComponent(definition.id)}/test`,
        { definition, input },
      ),
    );
  }

  public startWebhook(
    definitionId: string,
    path: string,
    input: unknown,
  ): Promise<{ workflow_id: string }> {
    return firstValueFrom(
      this.http.post<{ workflow_id: string }>(
        `/api/v1/studio/webhooks/${encodeURIComponent(definitionId)}/${encodeURIComponent(path)}`,
        input,
      ),
    );
  }

  public runStatus(workflowId: string): Promise<RunStatus> {
    return firstValueFrom(
      this.http.get<RunStatus>(`/api/v1/studio/runs/${encodeURIComponent(workflowId)}`),
    );
  }

  public recentCodeSamples(definitionId: string): Promise<WorkflowRunRecord[]> {
    const query = new URLSearchParams({ definition_id: definitionId, limit: '25' });
    return firstValueFrom(this.http.get<WorkflowRunRecord[]>('/api/v1/studio/runs?' + query));
  }

  public listRuns(limit = 20): Promise<WorkflowRunRecord[]> {
    return firstValueFrom(
      this.http.get<WorkflowRunRecord[]>(`/api/v1/studio/runs?limit=${limit}&include_usage=true`),
    );
  }

  public llmUsage(
    id: string,
    after = '',
    model = '',
    step = '',
  ): Promise<import('../models/workflow.types').LLMUsagePage> {
    const query = new URLSearchParams({ limit: '50', after, model, step_id: step });
    return firstValueFrom(
      this.http.get<import('../models/workflow.types').LLMUsagePage>(
        `/api/v1/studio/runs/${encodeURIComponent(id)}/llm-usage?${query}`,
      ),
    );
  }

  public runHistory(workflowId: string): Promise<RunHistory> {
    return firstValueFrom(
      this.http.get<RunHistory>(`/api/v1/studio/runs/${encodeURIComponent(workflowId)}/history`),
    );
  }

  public approval(
    workflowId: string,
    stepId: string,
    approved: boolean,
    comment: string,
  ): Promise<unknown> {
    return firstValueFrom(
      this.http.post(`/api/v1/studio/runs/${encodeURIComponent(workflowId)}/approvals`, {
        step_id: stepId,
        approved,
        comment,
        actor: 'studio-user',
      }),
    );
  }

  public callback(workflowId: string, stepId: string, payload: unknown): Promise<unknown> {
    return firstValueFrom(
      this.http.post(
        `/api/v1/studio/callbacks/${encodeURIComponent(workflowId)}/${encodeURIComponent(stepId)}`,
        {
          payload,
          actor: 'studio-simulator',
        },
      ),
    );
  }

  public resume(workflowId: string, stepId: string, payload: unknown): Promise<unknown> {
    return firstValueFrom(
      this.http.post(`/api/v1/studio/runs/${encodeURIComponent(workflowId)}/resume`, {
        step_id: stepId,
        payload,
        actor: 'studio-user',
      }),
    );
  }

  public signal(
    workflowId: string,
    signalName: string,
    payload: unknown,
    eventID?: string,
  ): Promise<unknown> {
    return firstValueFrom(
      this.http.post(
        `/api/v1/studio/runs/${encodeURIComponent(workflowId)}/signals/${encodeURIComponent(signalName)}`,
        { payload, actor: 'studio-user', ...(eventID ? { event_id: eventID } : {}) },
      ),
    );
  }

  public cancel(workflowId: string): Promise<unknown> {
    return firstValueFrom(
      this.http.post(`/api/v1/studio/runs/${encodeURIComponent(workflowId)}/cancel`, {}),
    );
  }
}
