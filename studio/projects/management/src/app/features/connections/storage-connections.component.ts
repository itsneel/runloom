import { SpotlightTarget } from '../../shared/spotlight-target';
import {
  CredentialUsage,
  CredentialUsageComponent,
} from '../../shared/components/credential-usage/credential-usage.component';
import { Component, ElementRef, Input, OnChanges, ViewChild, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import { AuthService, TableAction, injectDialogs } from '@runloom/studio-platform';

interface StorageConnection {
  platform_managed?: boolean;
  id: string;
  name?: string;
  provider: string;
  container: string;
  prefix: string;
  region: string;
  account: string;
  auth_mode?: 'secret' | 'workload_identity';
  secret: string;
  writable: boolean;
}

const blank = (): StorageConnection => ({
  id: '',
  name: '',
  provider: 's3',
  container: '',
  prefix: '/',
  region: '',
  account: '',
  auth_mode: 'secret',
  secret: '',
  writable: false,
});

@Component({
  selector: 'runloom-storage-connections',
  imports: [SpotlightTarget, CredentialUsageComponent, FormsModule, TableAction],
  templateUrl: './storage-connections.component.html',
  styleUrls: [
    '../../shared/styles/management-forms.scss',
    './connections.component.scss',
    '../../shared/styles/credential-dialog.scss',
  ],
})
export class StorageConnections implements OnChanges {
  @Input() public orgId = '';
  @Input() public teamId = '';
  @ViewChild('editor') private editor?: ElementRef<HTMLDialogElement>;
  public readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly dialogs = injectDialogs();
  public readonly usage = signal<CredentialUsage | undefined>(undefined);
  public readonly defaultId = signal('');
  public readonly items = signal<StorageConnection[]>([]);
  public readonly message = signal('');
  public readonly busy = signal(false);
  public readonly secretNames = signal<string[]>([]);
  public readonly secretError = signal('');
  public readonly docsOrigin = signal('');
  public readonly guideSections: Record<string, string> = {
    s3: 'amazon-s3',
    azure: 'azure-blob-storage',
    gcs: 'google-cloud-storage',
    nfs: 'mounted-nfs',
  };

  public constructor() {
    void fetch('/documentation.json', { cache: 'no-store', credentials: 'omit' })
      .then((response) => (response.ok ? response.json() : undefined))
      .then((config) => {
        if (typeof config?.url !== 'string') return;
        const url = new URL(config.url);
        if (
          ['http:', 'https:'].includes(url.protocol) &&
          url.pathname === '/' &&
          !url.username &&
          !url.password &&
          !url.search &&
          !url.hash
        )
          this.docsOrigin.set(url.origin);
      })
      .catch(() => {});
  }

  public async loadSecretNames() {
    const url = this.endpoint.replace(/storage-connections$/, 'secrets');
    const team = this.teamId;
    const org = this.orgId;
    this.secretError.set('');
    try {
      const data = await firstValueFrom(this.http.get<{ items: { name: string }[] }>(url));
      if (team === this.teamId && org === this.orgId)
        this.secretNames.set(data.items.map((item) => item.name).sort());
    } catch {
      if (team === this.teamId && org === this.orgId)
        this.secretError.set('Could not load team secret names. Try refreshing.');
    }
  }
  public draft = blank();
  public selectedId = '';
  private savedDraft = '';

  public get endpoint() {
    return (
      '/api/v1/studio/orgs/' +
      encodeURIComponent(this.orgId) +
      '/teams/' +
      encodeURIComponent(this.teamId) +
      '/storage-connections'
    );
  }

  public ngOnChanges() {
    this.items.set([]);
    this.usage.set(undefined);
    this.secretNames.set([]);
    this.secretError.set('');
    this.close();
    this.message.set('');
    this.busy.set(false);
    if (this.teamId) void this.reload();
  }

  public async reload() {
    const url = this.endpoint;
    try {
      const data = await firstValueFrom(
        this.http.get<{ items: StorageConnection[]; default_id?: string; usage?: CredentialUsage }>(
          url,
        ),
      );
      if (url === this.endpoint) {
        this.items.set(data.items);
        this.defaultId.set(data.default_id ?? '');
        this.usage.set(data.usage);
      }
    } catch {
      if (url === this.endpoint) this.message.set('Could not load storage connections.');
    }
  }

  public edit(c?: StorageConnection) {
    this.draft = c
      ? {
          ...c,
          auth_mode: c.auth_mode || 'secret',
          name: c.name || c.id,
          prefix: '/' + (c.prefix || ''),
        }
      : { ...blank(), id: 'conn-' + crypto.randomUUID() };
    this.selectedId = c?.id ?? '';
    this.savedDraft = JSON.stringify(this.draft);
    this.editor?.nativeElement.showModal();
    if (this.draft.provider !== 'nfs' && this.draft.auth_mode === 'secret')
      void this.loadSecretNames();
    this.message.set('');
  }

  private close() {
    this.editor?.nativeElement.close();
    this.draft = blank();
    this.selectedId = '';
  }

  public async dismiss() {
    if (this.busy()) return;
    const url = this.endpoint;
    if (
      JSON.stringify(this.draft) !== this.savedDraft &&
      !(await this.dialogs.confirm('Discard the changes to this storage connection?', {
        title: 'Discard changes?',
        confirmText: 'Discard',
      }))
    )
      return;
    if (url === this.endpoint) this.close();
  }

  public async save() {
    if (this.busy()) return;
    const url = this.endpoint;
    this.busy.set(true);
    try {
      await firstValueFrom(
        this.http.put(url + '/' + encodeURIComponent(this.draft.id), this.draft),
      );
      if (url === this.endpoint) {
        this.close();
        await this.reload();
      }
    } catch (e: any) {
      if (url === this.endpoint)
        this.message.set(e.error?.detail || 'Could not save storage connection.');
    } finally {
      if (url === this.endpoint) this.busy.set(false);
    }
  }

  public async test(connection: StorageConnection) {
    if (this.busy()) return;
    const url = this.endpoint;
    const name = connection.name || connection.id;
    this.busy.set(true);
    this.message.set('Testing ' + name + '…');
    try {
      await firstValueFrom(
        this.http.post(url + '/' + encodeURIComponent(connection.id) + '/test', {}),
      );
      if (url === this.endpoint) this.message.set(name + ': base path listing succeeded.');
    } catch (e: any) {
      if (url === this.endpoint)
        this.message.set(e.error?.detail || 'Storage connection test failed.');
    } finally {
      if (url === this.endpoint) this.busy.set(false);
    }
  }

  public async remove(connection: StorageConnection) {
    const url = this.endpoint;
    if (
      !(await this.dialogs.confirm(
        'Delete storage connection ' + (connection.name || connection.id) + '?',
      )) ||
      url !== this.endpoint
    )
      return;
    try {
      await firstValueFrom(this.http.delete(url + '/' + encodeURIComponent(connection.id)));
      if (url === this.endpoint) await this.reload();
    } catch (e: any) {
      if (url === this.endpoint)
        this.message.set(e.error?.detail || 'Could not delete storage connection.');
    }
  }
}
