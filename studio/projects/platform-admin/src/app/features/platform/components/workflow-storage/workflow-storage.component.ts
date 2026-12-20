import { Component, ElementRef, OnInit, ViewChild, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { AuthService, TableAction, injectDialogs } from '@runloom/studio-platform';

interface StorageLocation {
  team_id: string;
  default?: boolean;
  existing_files?: boolean;
  disabled?: boolean;
  connection: {
    id: string;
    name: string;
    provider: string;
    container: string;
    region?: string;
    account?: string;
    prefix?: string;
    writable: boolean;
  };
}
interface Catalog {
  items: StorageLocation[];
  teams: { id: string; label: string }[];
}
@Component({
  selector: 'runloom-workflow-storage',
  imports: [FormsModule, TableAction],
  templateUrl: './workflow-storage.component.html',
  styleUrl: './workflow-storage.component.scss',
})
export class WorkflowStorage implements OnInit {
  private readonly auth = inject(AuthService);
  private readonly dialogs = injectDialogs();
  private readonly endpoint = '/api/v1/studio/platform-storage';
  @ViewChild('editor', { static: true }) public editor!: ElementRef<HTMLDialogElement>;
  public catalog = signal<Catalog>({ items: [], teams: [] });
  public busy = signal(false);
  public message = signal('');
  public formError = signal('');
  public draft?: StorageLocation;
  public scope: 'instance' | 'team' = 'instance';
  public editing = false;
  private initial = '';

  public ngOnInit() {
    void this.reload();
  }

  public async reload() {
    this.busy.set(true);
    try {
      this.catalog.set(await this.auth.request<Catalog>(this.endpoint));
    } catch (e) {
      this.message.set((e as Error).message);
    } finally {
      this.busy.set(false);
    }
  }

  public teamName(id: string) {
    return this.catalog().teams.find((t) => t.id === id)?.label || id;
  }

  public open(item?: StorageLocation) {
    const hasDefault = this.catalog().items.some((x) => !x.team_id && !x.disabled);
    this.scope = item ? (item.team_id ? 'team' : 'instance') : hasDefault ? 'team' : 'instance';
    this.draft = item
      ? structuredClone(item)
      : {
          team_id: '',
          connection: {
            id: 'platform-' + crypto.randomUUID(),
            name: hasDefault ? '' : 'Team storage',
            provider: 's3',
            container: '',
            prefix: '/',
            region: '',
            writable: true,
          },
        };
    this.editing = !!item;
    this.initial = JSON.stringify([this.scope, this.draft]);
    this.formError.set('');
    this.editor.nativeElement.showModal();
  }

  public async dismiss() {
    if (this.busy()) return;
    if (
      JSON.stringify([this.scope, this.draft]) !== this.initial &&
      !(await this.dialogs.confirm('Discard changes to this storage location?', {
        title: 'Discard changes?',
        confirmText: 'Discard',
      }))
    )
      return;
    this.editor.nativeElement.close();
  }

  public async save() {
    if (!this.draft || this.busy()) return;
    const record = structuredClone(this.draft);
    if (this.scope === 'instance') {
      record.team_id = '';
      record.existing_files = false;
    }
    if (record.connection.provider !== 's3') delete record.connection.region;
    if (record.connection.provider !== 'azure') delete record.connection.account;
    this.busy.set(true);
    this.formError.set('');
    try {
      await this.auth.request(this.endpoint + '/' + record.connection.id, record, 'PUT');
      this.editor.nativeElement.close();
      this.message.set('Storage location saved.');
      await this.reload();
    } catch (e) {
      this.formError.set((e as Error).message);
    } finally {
      this.busy.set(false);
    }
  }
}
