import { Component, Input, OnChanges, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import { AuthService, TableAction, injectDialogs } from '@runloom/studio-platform';

interface StorageConnection {
  id: string;
  name?: string;
  provider: string;
  container: string;
  prefix: string;
  region: string;
  account: string;
  secret: string;
  writable: boolean;
}
const blank = (): StorageConnection => ({
  id: '',
  name: '',
  provider: 's3',
  container: '',
  prefix: '',
  region: '',
  account: '',
  secret: '',
  writable: false,
});

@Component({
  selector: 'runloom-storage-connections',
  imports: [FormsModule, TableAction],
  templateUrl: './storage-connections.component.html',
  styleUrls: ['../../shared/styles/management-forms.scss', './connections.component.scss'],
})
export class StorageConnections implements OnChanges {
  @Input() orgId = '';
  @Input() teamId = '';
  readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly dialogs = injectDialogs();
  readonly items = signal<StorageConnection[]>([]);
  readonly message = signal('');
  readonly busy = signal(false);
  draft = blank();
  editing = false;
  get endpoint() {
    return (
      '/api/v1/studio/orgs/' +
      encodeURIComponent(this.orgId) +
      '/teams/' +
      encodeURIComponent(this.teamId) +
      '/storage-connections'
    );
  }
  ngOnChanges() {
    this.items.set([]);
    this.editing = false;
    this.draft = blank();
    this.message.set('');
    this.busy.set(false);
    if (this.teamId) void this.reload();
  }
  async reload() {
    const url = this.endpoint;
    try {
      const data = await firstValueFrom(this.http.get<{ items: StorageConnection[] }>(url));
      if (url === this.endpoint) this.items.set(data.items);
    } catch {
      if (url === this.endpoint) this.message.set('Could not load storage connections.');
    }
  }
  edit(c?: StorageConnection) {
    this.draft = c ? { ...c, name: c.name || c.id } : { ...blank(), id: 'conn-' + crypto.randomUUID() };
    this.editing = true;
    this.message.set('');
  }
  async save() {
    const url = this.endpoint;
    this.busy.set(true);
    try {
      await firstValueFrom(
        this.http.put(url + '/' + encodeURIComponent(this.draft.id), this.draft),
      );
      if (url === this.endpoint) {
        this.editing = false;
        await this.reload();
      }
    } catch (e: any) {
      if (url === this.endpoint)
        this.message.set(e.error?.detail || 'Could not save storage connection.');
    } finally {
      if (url === this.endpoint) this.busy.set(false);
    }
  }
  async remove(connection: StorageConnection) {
    const url = this.endpoint;
    if (
      !(await this.dialogs.confirm('Delete storage connection ' + (connection.name || connection.id) + '?')) ||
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
