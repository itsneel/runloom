import { Component, Input, OnChanges, ViewChild, ElementRef, inject, signal } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { FormsModule } from '@angular/forms';
import { CommonModule } from '@angular/common';
import { AuthService, injectDialogs, TableAction } from '@runloom/studio-platform';
import { firstValueFrom } from 'rxjs';
interface Delivery {
  id: string;
  event: string;
  event_id: string;
  destination_id: string;
  run_id: string;
  workflow_id: string;
  status: string;
  created_at: string;
  error?: string;
  attempts?: { at: string; status: number; error?: string; duration_ms: number }[];
}
interface Page {
  destinations?: Record<string, string>;
  items: Delivery[];
  counts: Record<string, number>;
  total: number;
}
@Component({
  selector: 'runloom-webhook-history',
  imports: [CommonModule, FormsModule, TableAction],
  templateUrl: './history.component.html',
  styleUrls: [
    '../../shared/styles/management-forms.scss',
    '../../shared/styles/credential-dialog.scss',
    './webhooks.component.scss',
    './history.component.scss',
  ],
})
export class WebhookHistory implements OnChanges {
  @Input({ required: true }) public teamId = '';
  @Input({ required: true }) public runId = '';
  @Input() public draftRun = false;
  public names: Record<string, string> = {};
  @ViewChild('inspect') public inspect?: ElementRef<HTMLDialogElement>;
  public readonly auth = inject(AuthService);
  private readonly dialogs = injectDialogs();
  private http = inject(HttpClient);
  private url = '/api/v1/studio/webhook-deliveries';
  private generation = 0;
  public readonly busy = signal(false);
  public readonly notice = signal('');
  public readonly page = signal<Page>({ items: [], counts: {}, total: 0 });
  public readonly detail = signal<{ delivery: Delivery; payload?: unknown } | undefined>(undefined);
  public readonly selection = new Set<string>();
  public status = '';
  public event = '';
  public target = '';
  public offset = 0;

  private get scope() {
    return { headers: { 'X-Runloom-Team': this.teamId }, params: { run_id: this.runId } };
  }

  public ngOnChanges() {
    this.names = {};
    this.status = this.event = this.target = '';
    this.inspect?.nativeElement.close();
    this.detail.set(undefined);
    this.load(0);
  }

  public active(d: Delivery) {
    return ['pending', 'retrying', 'suspended', 'delivering'].includes(d.status);
  }

  public toggle(id: string) {
    if (!this.selection.delete(id)) this.selection.add(id);
  }

  public async load(offset = this.offset, notice = '') {
    const generation = ++this.generation;
    this.page.set({ items: [], counts: {}, total: 0 });
    this.selection.clear();
    if (!this.runId || !this.teamId) {
      this.busy.set(false);
      return;
    }
    this.busy.set(true);
    this.notice.set(notice);
    this.offset = offset;
    try {
      const params = {
        ...this.scope.params,
        event: this.event.trim(),
        status: this.status,
        destination_id: this.target,
        offset,
      };
      const result = await firstValueFrom(this.http.get<Page>(this.url, { ...this.scope, params }));
      if (generation === this.generation) {
        this.names = result.destinations ?? {};
        this.page.set(result);
      }
    } catch {
      if (generation === this.generation)
        this.notice.set('Could not load deliveries. Refresh to try again.');
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }

  public async open(id: string) {
    const gen = ++this.generation;
    this.busy.set(true);
    try {
      const result = await firstValueFrom(
        this.http.get<{ delivery: Delivery; payload?: unknown }>(this.url, {
          ...this.scope,
          params: { ...this.scope.params, id },
        }),
      );
      if (gen === this.generation && result.delivery.run_id === this.runId) {
        this.detail.set(result);
        this.inspect?.nativeElement.showModal();
      }
    } catch {
      if (gen === this.generation) this.notice.set('Could not load this delivery.');
    } finally {
      if (gen === this.generation) this.busy.set(false);
    }
  }

  public async act(action: string, ids = [...this.selection]) {
    if (!ids.length || this.busy() || !this.auth.canEdit()) return;
    const generation = this.generation;
    const cancel = action === 'cancel';
    const label = cancel ? 'Cancel delivery' : action === 'retry' ? 'Retry now' : 'Replay';
    const count = ids.length === 1 ? '1 webhook request' : `${ids.length} webhook requests`;
    const accepted = await this.dialogs.confirm(
      cancel
        ? 'Runloom will stop further attempts. Requests already sent cannot be recalled.'
        : `Runloom will send ${count}. This may repeat an external action.`,
      {
        title: cancel
          ? 'Cancel delivery?'
          : action === 'retry'
            ? 'Retry delivery now?'
            : 'Replay webhook events?',
        confirmText: label,
        cancelText: cancel ? 'Keep delivery' : 'Cancel',
        danger: cancel,
      },
    );
    if (!accepted || generation !== this.generation || !this.auth.canEdit() || this.busy()) return;
    const gen = ++this.generation;
    this.busy.set(true);
    try {
      const r = await firstValueFrom(
        this.http.post<{ results: Record<string, string> }>(
          this.url,
          {
            ids,
            action,
            request_id: crypto.randomUUID(),
          },
          this.scope,
        ),
      );
      const errors = Object.entries(r.results).filter(([, v]) => v !== 'accepted');
      if (gen === this.generation)
        this.load(
          0,
          ids.length -
            errors.length +
            ' accepted. ' +
            errors.map(([id, v]) => id.slice(0, 12) + ' ' + v).join(', '),
        );
    } catch {
      if (gen === this.generation) {
        this.notice.set('Could not confirm the action. Refresh before retrying.');
        this.busy.set(false);
      }
    }
  }
}
