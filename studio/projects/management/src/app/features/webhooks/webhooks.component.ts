import { DestinationPolicy } from '../../shared/destination-policy';
import { SpotlightTarget, SpotlightFocus } from '../../shared/spotlight-target';
import { CopyValue } from '../../shared/components/copy-value/copy-value.component';
import { Component, ElementRef, Input, OnChanges, ViewChild, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import { AuthService, injectDialogs, TableAction, UiIcon } from '@runloom/studio-platform';
import { KeyValuePipe } from '@angular/common';
import { Signing, defaultSigning, exampleDigest, exampleMessage } from './signing';
interface HeaderRow {
  key: string;
  value: string;
  prefix?: string;
}
interface Target {
  id?: string;
  name: string;
  url: string;
  description?: string;
  status: string;
  unsigned?: boolean;
  signing?: Signing;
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
  secret_headers?: Record<string, { secret: string; prefix?: string }>;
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
  developer_mode?: boolean;
};
@Component({
  selector: 'runloom-webhooks',
  imports: [SpotlightTarget, CopyValue, FormsModule, TableAction, KeyValuePipe, UiIcon],
  templateUrl: './webhooks.component.html',
  styleUrls: [
    '../../shared/styles/management-forms.scss',
    '../../shared/styles/credential-dialog.scss',
    './webhooks.component.scss',
    './destinations.scss',
  ],
})
export class Webhooks implements OnChanges {
  @Input() public teamId = '';
  @Input() public orgId = '';
  @ViewChild('editor') public editor?: ElementRef<HTMLDialogElement>;
  @ViewChild('reveal') public reveal?: ElementRef<HTMLDialogElement>;
  public readonly variableExample = '${env.WEBHOOK_URL}/events';
  public readonly authOptions = [
    ['none', 'None'],
    ['bearer', 'Bearer token'],
    ['api_key', 'API key'],
    ['basic', 'Basic authentication'],
    ['custom', 'Custom headers'],
    ['oauth2', 'OAuth 2.0 client credentials'],
  ];
  public readonly authLabels = new Map(this.authOptions.map(([key, label]) => [key, label]));
  public readonly pageSize = 15;

  public formatTime(at: number) {
    return new Date(at * 1000).toLocaleString();
  }
  public readonly auth = inject(AuthService);
  private readonly dialogs = injectDialogs();
  private http = inject(HttpClient);
  public readonly url = '/api/v1/studio/webhook-destinations';
  public list = signal<List>({ items: [], usage: {}, limit: 512, signing_required: false });
  public names = signal<string[]>([]);
  public notice = signal('');
  public busy = signal(false);
  public shown = signal('');
  public draft = blank();
  public imports = '';
  public headers: HeaderRow[] = [];
  public secretHeaders: HeaderRow[] = [];

  public readonly policy = new DestinationPolicy();

  public tokenMethod(method: string) {
    return ['api_key', 'bearer', 'oauth2'].includes(method);
  }

  public get invalidDestination() {
    return (
      this.usingHTTP ||
      this.policy.state() === 'checking' ||
      this.policy.state() === 'error' ||
      (this.policy.state() === 'private' &&
        (!this.auth.teamAdmin() || !this.tokenMethod(this.draft.authentication.type)))
    );
  }

  public get usingHTTP() {
    return /^http:\/\//i.test(this.draft.url);
  }

  public get headerError(): string {
    const auth = this.draft.authentication;
    const names = new Set<string>();
    if (auth.type === 'api_key' && auth.header) names.add(auth.header.trim().toLowerCase());
    if (['bearer', 'basic', 'oauth2'].includes(auth.type)) names.add('authorization');
    const rows = [...this.headers, ...this.secretHeaders];
    if (names.size + rows.length > 32) return 'Use at most 32 headers including authentication.';
    if (this.usingHTTP && (this.secretHeaders.length || names.size))
      return 'Credentials and secret headers require HTTPS.';
    for (const row of rows) {
      const name = row.key.trim().toLowerCase();
      if (!name) return 'Enter a name for each header or remove the unused row.';
      if (names.has(name))
        return 'Each header name must be unique, including authentication headers.';
      names.add(name);
    }
    const signature = this.draft.signing;
    if (signature && names.has(signature.header.toLowerCase()))
      return 'Runloom sets ' + signature.header + ' for signing. Remove the custom header.';
    if (signature && !/^[!-~]{0,32}$/.test(signature.prefix))
      return 'Use up to 32 printable characters without spaces in the signature prefix.';
    return '';
  }
  public query = inject(SpotlightFocus, { optional: true })?.id('webhook') || '';
  public status = '';
  public page = 0;
  public desc = false;

  public ngOnChanges() {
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

  public async load() {
    const team = this.teamId;
    if (!team) return;
    try {
      const data = await firstValueFrom(this.http.get<List>(this.url + '?usage=true'));
      if (team !== this.teamId) return;
      this.list.set(data);
      this.page = Math.min(
        this.page,
        Math.max(0, Math.ceil(this.filtered().length / this.pageSize) - 1),
      );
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

  public filtered() {
    const rows = this.list().items.filter(
      (t) =>
        (!this.status || t.status === this.status) &&
        (t.name + ' ' + t.id).toLowerCase().includes(this.query.toLowerCase()),
    );
    return rows.sort((a, b) => (this.desc ? -1 : 1) * a.name.localeCompare(b.name));
  }
  public legacy = false;
  public readonly exampleMessage = exampleMessage;
  public readonly digest = signal('');
  private previewID = 0;

  public async preview() {
    const n = ++this.previewID;
    const s = this.draft.signing;
    if (!s) return;
    this.digest.set('…');
    try {
      const value = await exampleDigest(s.content, s.encoding);
      if (n === this.previewID) this.digest.set(value);
    } catch {
      if (n === this.previewID)
        this.digest.set(s.encoding === 'hex' ? '<hex digest>' : '<Base64 digest>');
    }
  }

  public configureSigning() {
    this.draft.signing = defaultSigning();
    this.preview();
  }

  public open(d?: Target) {
    this.draft = d
      ? structuredClone(d)
      : { ...blank(), unsigned: this.list().signing_default === false };
    if (this.list().signing_required) this.draft.unsigned = false;
    this.policy.check('', this.teamId);
    this.policy.check(this.draft.url, this.teamId, true);
    this.legacy = !!d && !d.signing;
    if (!d) this.draft.signing = defaultSigning();
    this.preview();
    this.imports = '';
    this.notice.set('');
    this.headers = Object.entries(d?.headers ?? {}).map(([key, value]) => ({ key, value }));
    this.secretHeaders = Object.entries(d?.secret_headers ?? {}).map(([key, ref]) => ({
      key,
      value: ref.secret,
      prefix: ref.prefix,
    }));
    this.editor?.nativeElement.showModal();
    this.editor?.nativeElement.querySelector('.hook-body')?.scrollTo(0, 0);
  }

  public async save() {
    if (this.invalidDestination || this.headerError || this.busy()) return;
    const team = this.teamId,
      draft = this.draft;
    this.draft.headers = Object.fromEntries(this.headers.map((h) => [h.key.trim(), h.value]));
    this.draft.secret_headers = Object.fromEntries(
      this.secretHeaders.map((h) => [
        h.key.trim(),
        { secret: h.value, ...(h.prefix ? { prefix: h.prefix } : {}) },
      ]),
    );
    if (draft.id && draft.url !== this.list().items.find((t) => t.id === draft.id)?.url) {
      const count = Object.keys(this.list().usage[draft.id] || {}).length;
      const accepted = await this.dialogs.confirm(
        `Changing the URL for “${draft.name}” affects ${count} ${count === 1 ? 'workflow' : 'workflows'}.`,
        { title: 'Change destination URL?', confirmText: 'Change URL' },
      );
      if (!accepted || team !== this.teamId || draft !== this.draft) return;
    }
    if (this.legacy && draft.signing && !draft.unsigned) {
      const accepted = await this.dialogs.confirm(
        'This changes signing for every subscriber and ends any rotation overlap. Update the receiver to use the full signing key.',
        { title: 'Change webhook signing?', confirmText: 'Change signing', danger: true },
      );
      if (!accepted || team !== this.teamId || draft !== this.draft) return;
    }
    await this.act(draft, 'save');
  }

  public async act(
    t: Target,
    action: 'save' | 'test' | 'rotate' | 'revoke' | 'suspend' | 'resume' | 'delete',
  ) {
    if (this.busy()) return;
    const team = this.teamId;
    if (action !== 'save') {
      const label = {
        test: 'Send test event',
        rotate: 'Rotate signing key',
        revoke: 'Revoke signing key',
        suspend: 'Suspend webhook',
        resume: 'Resume webhook',
        delete: 'Delete destination',
      }[action];
      const message =
        action === 'test'
          ? `Runloom will send a real request with sample data to “${t.name}”. This may trigger actions at the destination.`
          : action === 'rotate' && t.signing
            ? `The old signing key for “${t.name}” will stop working immediately.`
            : `This affects “${t.name}” and every workflow subscribed to it.`;
      const accepted = await this.dialogs.confirm(message, {
        title: label + '?',
        confirmText: label,
        danger: action !== 'test' && action !== 'resume',
      });
      if (!accepted || team !== this.teamId || this.busy() || !this.list().items.includes(t))
        return;
    }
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
