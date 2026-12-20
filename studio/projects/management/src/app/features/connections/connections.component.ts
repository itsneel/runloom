import { SpotlightTarget } from '../../shared/spotlight-target';
import {
  CredentialUsage,
  CredentialUsageComponent,
} from '../../shared/components/credential-usage/credential-usage.component';
import { StorageConnections } from './storage-connections.component';
import { FieldValidation } from '../../shared/forms/field-validation.directive';
import { CommonModule } from '@angular/common';
import {
  Component,
  ChangeDetectorRef,
  ElementRef,
  ViewChild,
  HostListener,
  Input,
  OnChanges,
  OnDestroy,
  inject,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import { TableAction, AuthService, Notice, UiIcon, injectDialogs } from '@runloom/studio-platform';

interface Connection {
  oauth?: {
    grant: string;
    client_id: string;
    scope?: string;
    token_url: string;
    origin: string;
    authorize_url?: string;
    reconnect?: boolean;
  };
  id: string;
  name: string;
  provider: string;
  host: string;
  port: number;
  database: string;
  username: string;
  password?: string;
  tls: boolean;
  root_ca_pem?: string;
  srv?: boolean;
  auth_source?: string;
  access: string;
  enabled: boolean;
  updated_at?: string;
}
interface Table {
  schema: string;
  name: string;
  columns: Array<{ name: string; type: string; nullable: boolean }>;
  inferred?: boolean;
}
const databaseNames = new Map([
  ['postgres', 'PostgreSQL'],
  ['mysql', 'MySQL'],
  ['mongodb', 'MongoDB'],
  ['supabase', 'Supabase'],
]);

const blank = (): Connection => ({
  id: '',
  name: '',
  provider: 'postgres',
  host: '',
  port: 5432,
  database: '',
  username: '',
  password: '',
  tls: true,
  access: 'read',
  enabled: true,
});

@Component({
  selector: 'runloom-connections',
  imports: [
    SpotlightTarget,
    CredentialUsageComponent,
    StorageConnections,
    FieldValidation,
    TableAction,
    CommonModule,
    FormsModule,
    Notice,
    UiIcon,
  ],
  templateUrl: './connections.component.html',
  styleUrls: [
    '../../shared/styles/management-forms.scss',
    './connections.component.scss',
    '../../shared/styles/credential-dialog.scss',
  ],
})
export class Connections implements OnChanges, OnDestroy {
  @Input() public orgId = '';
  @Input() public teamId = '';
  @ViewChild('editor') private editor?: ElementRef<HTMLDialogElement>;
  public readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly cd = inject(ChangeDetectorRef);
  private readonly dialogs = injectDialogs();
  private generation = 0;
  private leaving = false;
  private opener?: HTMLElement;
  @ViewChild('library') private library?: ElementRef<HTMLDialogElement>;
  public knowledge?: Connection;
  public documents: Array<{ id: string; name: string; chunks: number; state: string }> = [];
  public documentMessage = '';

  public async manageKnowledge(c: Connection, dialog: HTMLDialogElement) {
    this.knowledge = c;
    this.documents = [];
    this.documentMessage = '';
    dialog.showModal();
    await this.documentRequest('documents', {});
  }

  public async upload(file: File | undefined) {
    const c = this.knowledge;
    if (!c || !file || !this.auth.teamAdmin()) return;
    if (!/\.(md|txt)$/i.test(file.name) || file.size > 64000 || !file.size) {
      this.documentMessage = 'Choose a nonempty .txt or .md file up to 64,000 bytes.';
      return;
    }
    let text: string;
    try {
      text = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer());
    } catch {
      this.documentMessage = 'Choose a UTF-8 text file.';
      return;
    }
    if (c === this.knowledge) await this.documentRequest('index', { name: file.name, text });
  }

  public async purge(id: string) {
    const c = this.knowledge;
    if (
      (await this.dialogs.confirm(
        'Block future retrieval and permanently delete indexed passages?',
        { title: 'Remove document?', confirmText: 'Remove', danger: true },
      )) &&
      c === this.knowledge
    )
      await this.documentRequest('remove-document', { id });
  }

  public async documentRequest(action: string, body: object) {
    const c = this.knowledge;
    if (!c || this.busy) return;
    const url = this.endpoint + '/' + encodeURIComponent(c.id) + '/';
    const gen = this.generation;
    this.busy = true;
    this.documentMessage = '';
    try {
      if (action !== 'documents') {
        try {
          await firstValueFrom(this.http.post(url + action, body));
        } catch {
          if (gen === this.generation)
            this.documentMessage =
              'Document operation failed. Check credentials and access. Remove incomplete entries before retrying.';
        }
      }
      if (gen !== this.generation) return;
      const result = await firstValueFrom(
        this.http.post<{ items: Connections['documents'] }>(url + 'documents', {}),
      );
      if (gen === this.generation) this.documents = result.items;
    } catch {
      if (gen === this.generation)
        this.documentMessage = 'Could not refresh documents. Reopen the knowledge base to retry.';
    } finally {
      if (gen === this.generation) {
        this.busy = false;
        this.cd.markForCheck();
      }
    }
  }
  public items: Connection[] = [];
  public usage?: { databases: CredentialUsage; slack: CredentialUsage };
  public tables: Table[] = [];
  public draft = blank();
  public baseline = JSON.stringify(this.draft);
  public editing = false;
  public originalProvider = '';
  public formOpen = false;
  public busy = false;
  public testing = false;
  public configured = false;
  public message = '';
  public failed = false;
  public schemaFor = '';
  public search = '';
  public authorizationUrl = '';
  private channel?: BroadcastChannel;
  private expiry?: ReturnType<typeof setTimeout>;

  public get callbackUrl() {
    return location.origin + '/oauth-callback.html';
  }

  public stopConsent() {
    this.channel?.close();
    this.authorizationUrl = '';
    if (this.expiry) clearTimeout(this.expiry);
  }

  public async authorize(c: Connection) {
    if (!this.auth.teamAdmin() || this.busy) return;
    this.stopConsent();
    const g = this.generation;
    const endpoint = this.endpoint + '/' + encodeURIComponent(c.id);
    this.busy = true;
    this.failed = false;
    this.message = '';
    try {
      const result = await firstValueFrom(
        this.http.post<{ url: string }>(endpoint + '/authorize', {}),
      );
      if (g !== this.generation) return;
      const state = new URL(result.url).searchParams.get('state');
      if (!state) throw Error();
      this.channel = new BroadcastChannel('runloom-oauth-' + state);
      this.channel.onmessage = async ({ data }) => {
        if (data?.state !== state || g !== this.generation) return;
        this.stopConsent();
        this.busy = true;
        try {
          if (!data.code) throw Error();
          await firstValueFrom(this.http.post(endpoint + '/complete', { state, code: data.code }));
          if (g !== this.generation) return;
          this.message = 'Account connected.';
          this.failed = false;
        } catch {
          if (g === this.generation) {
            this.failed = true;
            this.message = 'Authorization failed or cancelled. Reconnect to try again.';
          }
        } finally {
          if (g === this.generation) {
            this.busy = false;
            await this.load();
            this.cd.markForCheck();
          }
        }
      };
      this.authorizationUrl = result.url;
      this.expiry = setTimeout(() => {
        this.stopConsent();
        this.failed = true;
        this.message = 'Authorization expired. Reconnect to try again.';
        this.cd.markForCheck();
      }, 600000);
    } catch {
      if (g === this.generation) {
        this.failed = true;
        this.message = 'Could not begin authorization. Check the provider and your permissions.';
      }
    } finally {
      if (g === this.generation) {
        this.busy = false;
        this.cd.markForCheck();
      }
    }
  }

  public get dirty(): boolean {
    return this.formOpen && (JSON.stringify(this.draft) !== this.baseline || this.busy);
  }

  public providerName(provider: string): string {
    return (
      (
        {
          oauth2: 'OAuth 2.0',
          qdrant: 'Qdrant',
          pgvector: 'pgvector',
          pinecone: 'Pinecone',
        } as Record<string, string>
      )[provider] ??
      databaseNames.get(provider) ??
      (provider === 'slack' ? 'Slack' : provider)
    );
  }

  public isVector(provider: string) {
    return ['qdrant', 'pgvector', 'pinecone'].includes(provider);
  }

  public get sections() {
    const query = this.search.trim().toLowerCase();
    const databases: Connection[] = [];
    const connectors: Connection[] = [];
    const vectors: Connection[] = [];
    for (const connection of this.items) {
      const { name, provider, host } = connection;
      if (
        ![name, this.providerName(provider), host].some((value) =>
          value?.toLowerCase().includes(query),
        )
      )
        continue;
      const rows = this.isVector(provider)
        ? vectors
        : databaseNames.has(provider)
          ? databases
          : connectors;
      rows.push(connection);
    }
    return [
      {
        title: 'Databases',
        database: true,
        rows: databases,
        empty: query ? 'No matching databases.' : 'No database connections yet.',
      },
      {
        title: 'Vector databases',
        database: false,
        rows: vectors,
        empty: query ? 'No matching vector databases.' : 'No vector databases yet.',
      },
      {
        title: 'Other connectors',
        database: false,
        rows: connectors,
        empty: query ? 'No matching connectors.' : 'No other connectors yet.',
      },
    ];
  }

  public get endpoint(): string {
    return `/api/v1/studio/orgs/${encodeURIComponent(this.orgId)}/teams/${encodeURIComponent(this.teamId)}/connections`;
  }

  public ngOnChanges(): void {
    this.stopConsent();
    this.generation++;
    this.library?.nativeElement.close();
    this.knowledge = undefined;
    this.documents = [];
    this.documentMessage = '';
    this.editor?.nativeElement.close();
    this.draft = blank();
    this.baseline = JSON.stringify(this.draft);
    this.formOpen = false;
    this.items = [];
    this.usage = undefined;
    this.tables = [];
    this.busy = false;
    this.testing = false;
    this.message = '';
    this.configured = false;
    void this.load();
  }

  public ngOnDestroy(): void {
    this.stopConsent();
    this.generation++;
    this.draft.password = '';
  }

  @HostListener('window:beforeunload', ['$event']) public beforeUnload(e: BeforeUnloadEvent): void {
    if (this.dirty && !this.leaving) {
      e.preventDefault();
      e.returnValue = '';
    }
  }

  public async confirmDiscard(): Promise<boolean> {
    if (!this.dirty) return true;
    const snapshot = JSON.stringify(this.draft),
      generation = this.generation;
    return (
      (await this.dialogs.confirm('Discard your unsaved connection settings?', {
        title: 'Discard connection changes?',
        confirmText: 'Discard',
        danger: true,
      })) &&
      snapshot === JSON.stringify(this.draft) &&
      generation === this.generation
    );
  }

  public async withConfirmedExit(action: () => Promise<void>): Promise<void> {
    this.leaving = true;
    try {
      await action();
    } finally {
      this.leaving = false;
    }
  }

  public async load(): Promise<void> {
    if (!this.orgId || !this.teamId) return;
    const g = this.generation;
    try {
      const r = await firstValueFrom(
        this.http.get<{ configured: boolean; items: Connection[]; usage?: Connections['usage'] }>(
          this.endpoint,
        ),
      );
      if (g === this.generation) {
        this.items = r.items;
        this.usage = r.usage;
        this.configured = r.configured;
      }
    } catch {
      if (g === this.generation) {
        this.message = 'Could not load connections.';
        this.failed = true;
      }
    } finally {
      this.cd.markForCheck();
    }
  }

  public async edit(c?: Connection): Promise<void> {
    if (
      this.busy ||
      !this.auth.canEdit() ||
      (c && !this.auth.teamAdmin()) ||
      !(await this.confirmDiscard())
    )
      return;
    this.draft = c ? { ...c, password: '' } : { ...blank(), id: 'conn-' + crypto.randomUUID() };
    this.baseline = JSON.stringify(this.draft);
    this.editing = !!c;
    this.originalProvider = c?.provider ?? '';
    this.opener = this.editor?.nativeElement.ownerDocument.activeElement as HTMLElement | undefined;
    this.formOpen = true;
    this.message = '';
    this.cd.detectChanges();
    this.editor?.nativeElement.showModal();
  }

  public async close(): Promise<void> {
    if (this.busy || !(await this.confirmDiscard())) return;
    this.dismissEditor();
  }

  private dismissEditor(): void {
    this.editor?.nativeElement.close();
    this.draft.password = '';
    this.formOpen = false;
    const opener = this.opener;
    this.opener = undefined;
    if (opener)
      requestAnimationFrame(() => {
        if (!this.formOpen && opener.isConnected && !opener.ownerDocument.querySelector(':modal'))
          opener.focus();
      });
    this.cd.markForCheck();
  }

  public providerChanged(): void {
    this.draft.password = '';
    delete this.draft.oauth;
    if (this.draft.provider === 'oauth2') {
      const { name, id, provider, enabled } = this.draft;
      this.draft = {
        ...blank(),
        name,
        id,
        provider,
        enabled,
        oauth: { grant: 'authorization_code', client_id: '', token_url: '', origin: '' },
      };
      return;
    }
    if (this.isVector(this.draft.provider)) {
      const { name, id, provider, enabled } = this.draft;
      this.draft = {
        ...blank(),
        name,
        id,
        provider,
        enabled,
        port: provider === 'pgvector' ? 5432 : 443,
      };
      return;
    }
    this.draft.port =
      this.draft.provider === 'mysql' ? 3306 : this.draft.provider === 'mongodb' ? 27017 : 5432;
    this.draft.srv = false;
  }

  public async save(): Promise<void> {
    if (
      this.busy ||
      !this.auth.canEdit() ||
      (this.editing && !this.auth.teamAdmin()) ||
      !this.configured
    )
      return;
    const d = this.draft;
    if (
      !/^[a-z][a-z0-9-]{0,63}$/.test(d.id) ||
      !d.name.trim() ||
      (!d.oauth &&
        d.provider !== 'slack' &&
        (!d.host.trim() ||
          !d.database ||
          (!d.username && !['pinecone', 'qdrant'].includes(d.provider)))) ||
      (!this.editing && !d.password)
    ) {
      this.message = d.oauth
        ? 'Provide a name and a client secret.'
        : d.provider === 'slack'
          ? 'Provide a name and bot token.'
          : 'Provide a name, host, database, username and password.';
      this.failed = true;
      return;
    }
    const g = this.generation;
    const endpoint = `${this.endpoint}/${encodeURIComponent(d.id)}`;
    this.busy = true;
    this.message = '';
    const body = d.oauth
      ? {
          id: d.id,
          name: d.name,
          provider: d.provider,
          enabled: d.enabled,
          password: d.password,
          oauth: {
            ...d.oauth,
            authorize_url:
              d.oauth.grant === 'authorization_code' ? d.oauth.authorize_url : undefined,
          },
        }
      : d.provider === 'slack'
        ? { id: d.id, name: d.name, provider: d.provider, enabled: d.enabled, password: d.password }
        : { ...d };
    if (
      'root_ca_pem' in body &&
      (!d.tls || (d.provider !== 'postgres' && d.provider !== 'supabase'))
    ) {
      delete body.root_ca_pem;
    }
    this.draft.password = '';
    let dismissOnSave = false;
    try {
      await firstValueFrom(this.http.put(endpoint, body));
      if (g !== this.generation) return;
      this.editing = true;
      this.originalProvider = d.provider;
      this.baseline = JSON.stringify(this.draft);
      this.failed = false;
      if (body.enabled && d.oauth?.grant === 'authorization_code') {
        this.message = 'Saved. Use the key action on the connection to authorize this account.';
        dismissOnSave = true;
      } else if (body.enabled) {
        this.testing = true;
        this.message = 'Connection saved. Testing credentials…';
        this.cd.markForCheck();
        try {
          await firstValueFrom(this.http.post(`${endpoint}/test`, {}));
          if (g !== this.generation) return;
          this.message = d.oauth
            ? 'Saved. OAuth token obtained.'
            : this.isVector(d.provider)
              ? 'Vector connection saved and tested.'
              : d.provider === 'slack'
                ? 'Connection saved and Slack verified the bot token.'
                : 'Connection saved and connection test passed. Query permissions are checked when you discover schemas or run database nodes.';
          dismissOnSave = true;
        } catch (error) {
          if (g !== this.generation) return;
          this.failed = true;
          this.message = `Connection saved, but its test failed. ${this.errorDetail(error, 'Could not reach the connection-test API. Check your session and try Test again.')} ${this.auth.teamAdmin() ? 'Update the settings and save to test again.' : 'Ask a team admin to change the saved settings.'}`;
          dismissOnSave = !this.auth.teamAdmin();
        }
      } else {
        this.message = 'Connection saved as disabled. Enable it and save to test the credentials.';
        dismissOnSave = true;
      }
      body.password = '';
      await this.load();
    } catch (error) {
      if (g === this.generation) {
        this.message = `${this.errorDetail(error, 'Could not save connection. Check your network connection and permissions.')} Re-enter the credential if you were adding or replacing it.`;
        this.failed = true;
      }
    } finally {
      body.password = '';
      if (g === this.generation) {
        this.busy = false;
        this.testing = false;
        if (dismissOnSave) {
          this.cd.detectChanges();
          this.dismissEditor();
        }
      }
      this.cd.markForCheck();
    }
  }

  public async test(c: Connection, discover = false): Promise<void> {
    if (this.busy || !this.auth.canEdit()) return;
    const g = this.generation;
    this.busy = true;
    this.message = '';
    this.tables = [];
    try {
      if (discover) {
        const r = await firstValueFrom(
          this.http.get<{ tables: Table[] }>(`${this.endpoint}/${encodeURIComponent(c.id)}/schema`),
        );
        if (g !== this.generation) return;
        this.tables = r.tables;
        this.schemaFor = c.name;
        this.message = `Discovered ${r.tables.length} tables or collections.`;
      } else {
        await firstValueFrom(
          this.http.post(`${this.endpoint}/${encodeURIComponent(c.id)}/test`, {}),
        );
        if (g !== this.generation) return;
        this.message = c.oauth
          ? 'OAuth token available. API permissions are checked when the node runs.'
          : `Connected to ${c.name}.`;
      }
      this.failed = false;
    } catch (error) {
      if (g === this.generation) {
        this.message = this.errorDetail(
          error,
          'Could not reach the connection-test API. Check your session and network connection, then try again.',
        );
        this.failed = true;
      }
    } finally {
      if (g === this.generation) this.busy = false;
      this.cd.markForCheck();
    }
  }

  private errorDetail(error: unknown, fallback: string): string {
    const detail = (error as { error?: { detail?: unknown } })?.error?.detail;
    return typeof detail === 'string' && detail.trim() ? detail.slice(0, 2000) : fallback;
  }

  public async remove(c: Connection): Promise<void> {
    const g = this.generation;
    if (
      this.busy ||
      !this.auth.teamAdmin() ||
      !(await this.dialogs.confirm(
        'Future runs using this connection will fail. Existing database data will not be deleted.',
        { title: 'Delete connection?', confirmText: 'Delete connection', danger: true },
      )) ||
      g !== this.generation
    )
      return;
    this.busy = true;
    try {
      await firstValueFrom(this.http.delete(`${this.endpoint}/${encodeURIComponent(c.id)}`));
      if (g === this.generation) {
        this.tables = [];
        this.message = 'Connection deleted. External data was not changed.';
        this.failed = false;
        await this.load();
      }
    } catch {
      if (g === this.generation) {
        this.message = 'Could not delete connection.';
        this.failed = true;
      }
    } finally {
      if (g === this.generation) this.busy = false;
      this.cd.markForCheck();
    }
  }
}
