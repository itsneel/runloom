import { inject, Injectable } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { AuthService } from '@runloom/studio-platform';
import { firstValueFrom, fromEvent, takeUntil, timeout, timer } from 'rxjs';

interface Conversation {
  jobs: { id: string; request_id: string; status: string }[];
  messages: { job_id: string; role: string; content: string }[];
}

// A fresh discussion per request. Omitting workflow_id and authoring_version keeps
// the workflow graph and authoring tools out of this conversation.
@Injectable()
export class CodeAssistant {
  private readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);

  public async ask(content: string, signal: AbortSignal): Promise<string> {
    if (new TextEncoder().encode(content).length > 8000)
      throw new Error('Shorten the request or source to fit the 8,000 byte Lumi limit.');
    const team = this.auth.teamId(),
      org = this.auth.organizationId(),
      user = this.auth.profile()?.user.id;
    const scope = new URLSearchParams({ team_id: team, org_id: org });
    const stop = fromEvent(signal, 'abort');

    const send = <T>(path: string, body?: unknown) => {
      signal.throwIfAborted();
      if (
        team !== this.auth.teamId() ||
        org !== this.auth.organizationId() ||
        user !== this.auth.profile()?.user.id
      )
        throw new Error('Session changed.');
      return firstValueFrom(
        this.http
          .request<T>(body ? 'POST' : 'GET', '/api/v1/studio/assistant/' + path + '?' + scope, {
            body,
            headers: { 'X-Runloom-Team': team },
          })
          .pipe(timeout(30000), takeUntil(stop)),
      );
    };
    if (!(await send<{ configured: boolean }>('config')).configured)
      throw new Error('Lumi is not configured. You can still edit and test manually.');
    const id = crypto.randomUUID(),
      request_id = crypto.randomUUID();
    await send('conversations', { id, title: 'Custom Code assistance' });
    const path = 'conversations/' + id;
    let chat = await send<Conversation>(path + '/messages', {
      request_id,
      content,
      mode: 'send',
      save_draft: false,
    });
    const until = Date.now() + 300000;
    while (Date.now() < until) {
      const job = chat.jobs.find((j) => j.request_id === request_id);
      if (job?.status === 'completed') {
        const answer = chat.messages.find(
          (m) => m.job_id === job.id && m.role === 'assistant',
        )?.content;
        if (answer) return answer;
      }
      if (!job || !['queued', 'running'].includes(job.status))
        throw new Error('Lumi could not complete this request.');
      await firstValueFrom(timer(1500).pipe(takeUntil(stop)));
      chat = await send<Conversation>(path);
    }
    throw new Error('Lumi timed out. Your code is unchanged.');
  }
}
