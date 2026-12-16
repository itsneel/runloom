import { Component, Input, OnChanges, ViewChild, ElementRef, inject, signal } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { FormsModule } from '@angular/forms';
import { CommonModule } from '@angular/common';
import { AuthService, TableAction } from '@runloom/studio-platform';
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
  ],
})
export class WebhookHistory implements OnChanges {
  @Input() teamId = '';
  @Input() runId = '';
  @Input() failed = false;
  @Input() names: Record<string, string> = {};
  @ViewChild('inspect') inspect?: ElementRef<HTMLDialogElement>;
  readonly auth = inject(AuthService);
  private http = inject(HttpClient);
  private url = '/api/v1/studio/webhook-deliveries';
  private generation = 0;
  readonly busy = signal(false);
  readonly notice = signal('');
  readonly page = signal<Page>({ items: [], counts: {}, total: 0 });
  readonly detail = signal<{ delivery: Delivery; payload?: unknown } | undefined>(undefined);
  readonly selection = new Set<string>();
  status = '';
  event = '';
  target = '';
  offset = 0;
  ngOnChanges(changes: Record<string, unknown>) {
    if (!['teamId', 'failed', 'runId'].some((k) => changes[k])) return;
    this.status = this.event = this.target = '';
    this.inspect?.nativeElement.close();
    this.detail.set(undefined);
    this.load(0);
  }
  active(d: Delivery) {
    return ['pending', 'retrying', 'suspended', 'delivering'].includes(d.status);
  }
  toggle(id: string) {
    if (!this.selection.delete(id)) this.selection.add(id);
  }
  async load(offset = this.offset, notice = '') {
    const generation = ++this.generation;
    this.page.set({ items: [], counts: {}, total: 0 });
    this.selection.clear();
    this.busy.set(true);
    this.notice.set(notice);
    this.offset = offset;
    try {
      const params = {
        run_id: this.runId,
        failed: String(this.failed),
        event: this.event.trim(),
        status: this.status,
        destination_id: this.target,
        offset,
      };
      const result = await firstValueFrom(this.http.get<Page>(this.url, { params }));
      if (generation === this.generation) this.page.set(result);
    } catch {
      if (generation === this.generation)
        this.notice.set('Could not load deliveries. Refresh to try again.');
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }
  async open(id: string) {
    const gen = ++this.generation;
    this.busy.set(true);
    try {
      const result = await firstValueFrom(
        this.http.get<{ delivery: Delivery; payload?: unknown }>(this.url, { params: { id } }),
      );
      if (gen === this.generation) {
        this.detail.set(result);
        this.inspect?.nativeElement.showModal();
      }
    } catch {
      if (gen === this.generation) this.notice.set('Could not load this delivery.');
    } finally {
      if (gen === this.generation) this.busy.set(false);
    }
  }
  async act(action: string, ids = [...this.selection]) {
    if (!ids.length || this.busy() || !this.auth.canEdit()) return;
    if (
      !confirm(
        action === 'cancel'
          ? 'Stop further attempts? Requests already sent cannot be recalled.'
          : 'Send ' + ids.length + ' real webhook request(s)? This can repeat an external action.',
      )
    )
      return;
    const gen = ++this.generation;
    this.busy.set(true);
    try {
      const r = await firstValueFrom(
        this.http.post<{ results: Record<string, string> }>(this.url, {
          ids,
          action,
          request_id: crypto.randomUUID(),
        }),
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
