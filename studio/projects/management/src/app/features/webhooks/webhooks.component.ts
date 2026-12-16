import { WebhookHistory } from './history.component';
import { Component, ElementRef, Input, OnChanges, ViewChild, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import { AuthService, TableAction } from '@runloom/studio-platform';
import { KeyValuePipe } from '@angular/common';
interface Target {
  id?: string;
  name: string;
  url: string;
  description?: string;
  status: string;
  unsigned?: boolean;
  revision?: number;
  rotating_until?: number;
  authentication: {
    type: string;
    secret?: string;
    username_secret?: string;
    header?: string;
    token_url?: string;
    scopes?: string;
  };
  delivery: {
    maximum_attempts?: number;
    timeout_seconds?: number;
    max_age_hours?: number;
    retry_conflict?: boolean;
  };
  headers?: Record<string, string>;
  secret_headers?: Record<string, { secret: string }>;
}
const blank = (): Target => ({
  name: '',
  url: '',
  status: 'active',
  authentication: { type: 'none' },
  delivery: {},
});
type List = {
  items: Target[];
  usage: Record<string, Record<string, string>>;
  limit: number;
  signing_required: boolean;
  signing_default?: boolean;
};
@Component({
  selector: 'runloom-webhooks',
  imports: [WebhookHistory, FormsModule, TableAction, KeyValuePipe],
  templateUrl: './webhooks.component.html',
  styleUrls: [
    '../../shared/styles/management-forms.scss',
    '../../shared/styles/credential-dialog.scss',
    './webhooks.component.scss',
  ],
})
export class Webhooks implements OnChanges {
  @Input() teamId = '';
  @Input() orgId = '';
  @ViewChild('editor') editor?: ElementRef<HTMLDialogElement>;
  @ViewChild('reveal') reveal?: ElementRef<HTMLDialogElement>;
  readonly example = '{"X-API-Key":{"secret":"api-key"}}';
  formatTime(at: number) {
    return new Date(at * 1000).toLocaleString();
  }
  readonly auth = inject(AuthService);
  private http = inject(HttpClient);
  readonly url = '/api/v1/studio/webhook-destinations';
  list = signal<List>({ items: [], usage: {}, limit: 512, signing_required: false });
  names = signal<string[]>([]);
  notice = signal('');
  busy = signal(false);
  shown = signal('');
  draft = blank();
  imports = '';
  headers = '';
  secretHeaders = '';
  tab = 'Destinations';
  get targets() {
    return Object.fromEntries(this.list().items.map((t) => [t.id!, t.name])) as Record<
      string,
      string
    >;
  }
  query = '';
  status = '';
  page = 0;
  desc = false;
  ngOnChanges() {
    this.editor?.nativeElement.close();
    this.reveal?.nativeElement.close();
    this.shown.set('');
    this.names.set([]);
    this.list.update((l) => ({ ...l, items: [], usage: {} }));
    this.busy.set(false);
    this.notice.set('');
    this.page = 0;
    this.load();
  }
  async load() {
    const team = this.teamId;
    if (!team) return;
    try {
      const data = await firstValueFrom(this.http.get<List>(this.url + '?usage=true'));
      if (team !== this.teamId) return;
      this.list.set(data);
      if (this.auth.canEdit()) {
        const secrets = await firstValueFrom(
          this.http.get<{ items: { name: string }[] }>(
            '/api/v1/studio/orgs/' +
              encodeURIComponent(this.orgId) +
              '/teams/' +
              encodeURIComponent(team) +
              '/secrets',
          ),
        );
        if (team === this.teamId) this.names.set(secrets.items.map((i) => i.name));
      }
    } catch {
      if (team === this.teamId)
        this.notice.set('Could not load destinations or team secret names. Refresh to try again.');
    }
  }
  filtered() {
    const rows = this.list().items.filter(
      (t) =>
        (!this.status || t.status === this.status) &&
        (t.name + ' ' + t.id).toLowerCase().includes(this.query.toLowerCase()),
    );
    return this.desc ? rows.reverse() : rows;
  }
  open(d?: Target) {
    this.draft = d ? structuredClone(d) : { ...blank(), unsigned: this.list().signing_default === false };
    if (this.list().signing_required) this.draft.unsigned = false;
    this.imports = '';
    this.notice.set('');
    this.headers = JSON.stringify(d?.headers || {}, null, 2);
    this.secretHeaders = JSON.stringify(d?.secret_headers || {}, null, 2);
    this.editor?.nativeElement.showModal();
  }
  save() {
    try {
      this.draft.headers = JSON.parse(this.headers);
      this.draft.secret_headers = JSON.parse(this.secretHeaders);
    } catch {
      this.notice.set('Use JSON objects for headers.');
      return;
    }
    if (
      this.draft.id &&
      this.draft.url !== this.list().items.find((t) => t.id === this.draft.id)?.url &&
      !confirm(
        'Change the URL for all ' +
          Object.keys(this.list().usage[this.draft.id] || {}).length +
          ' referencing workflows?',
      )
    )
      return;
    this.act(this.draft, 'save');
  }
  async act(t: Target, action: string) {
    if (
      this.busy() ||
      (action !== 'save' &&
        !confirm(
          action === 'test'
            ? 'Send a real synthetic HTTPS request to ' + t.name + '?'
            : action + ' ' + t.name + ' for every subscribed workflow?',
        ))
    )
      return;
    const team = this.teamId;
    this.busy.set(true);
    this.notice.set('');
    try {
      const method = action === 'delete' ? 'DELETE' : action === 'save' && t.id ? 'PUT' : 'POST';
      const path =
        this.url +
        (t.id ? '/' + t.id : '') +
        (['delete', 'save'].includes(action) ? '' : '/' + action);
      const result = await firstValueFrom(
        this.http.request<{ signing_key?: string; status?: number; error?: string }>(method, path, {
          body: action === 'save' ? { ...t, signing_key: this.imports } : null,
        }),
      );
      if (team !== this.teamId) return;
      this.imports = '';
      this.editor?.nativeElement.close();
      if (result.signing_key) {
        this.shown.set(result.signing_key);
        this.reveal?.nativeElement.showModal();
      }
      this.notice.set(
        result.error ||
          (result.status ? 'Test delivered · HTTP ' + result.status : 'Destination updated.'),
      );
      await this.load();
    } catch (e: any) {
      if (team === this.teamId)
        this.notice.set(
          e.error?.detail ||
            e.error?.error ||
            'Unable to update this destination. Check the settings and try again.',
        );
    } finally {
      if (team === this.teamId) this.busy.set(false);
    }
  }
}
