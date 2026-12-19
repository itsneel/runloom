import {
  Component,
  ElementRef,
  EventEmitter,
  Input,
  OnChanges,
  Output,
  SimpleChanges,
  ViewChild,
  computed,
  inject,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import { AuthService, TableAction, UiIcon } from '@runloom/studio-platform';
import { CopyValue } from '../../shared/components/copy-value/copy-value.component';
import {
  assignments,
  reviewStats,
  groupKey,
  validName,
  type Roster,
  type Assignment,
  type Group,
} from './review-roster';

type Panel =
  | 'New group'
  | 'Rename group'
  | 'Archive group'
  | 'Restore group'
  | 'Add member'
  | 'Edit member'
  | 'Remove member'
  | 'Import CSV';
type Change = { email: string; action: string };

@Component({
  selector: 'runloom-review-groups',
  imports: [FormsModule, TableAction, UiIcon, CopyValue],
  templateUrl: './review-groups.component.html',
  styleUrl: './review-groups.component.scss',
})
export class ReviewGroups implements OnChanges {
  @Input({ required: true }) teamId = '';
  @Input({ required: true }) orgId = '';
  @Input({ required: true }) editable = false;
  @Input({ required: true }) groupsView = true;
  @Output() readonly showMembers = new EventEmitter<void>();
  @ViewChild('dialog') dialog?: ElementRef<HTMLDialogElement>;
  private readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private generation = 0;
  readonly data = signal<Roster | undefined>(undefined);
  readonly stats = computed(() => {
    const roster = this.data();
    return roster ? reviewStats(roster) : undefined;
  });
  readonly groupSearch = signal('');
  readonly groups = computed(() => {
    const term = this.groupSearch().trim().toLowerCase();
    return (
      this.stats()?.groups.filter(
        (group) => group.name.toLowerCase().includes(term) || group.id.includes(term),
      ) ?? []
    );
  });
  readonly usage = signal<Record<string, number> | undefined>(undefined);
  readonly error = signal('');
  readonly notice = signal('');
  readonly busy = signal(false);
  readonly preview = signal<Change[]>([]);
  readonly validName = validName;
  readonly groupKey = groupKey;
  readonly assignments = assignments;
  selected = '';
  groupAction?: Group;
  search = '';
  panel?: Panel;
  label = '';
  email = '';
  role: Assignment['role'] = 'reviewer';
  chosen: string[] = [];
  csv = '';
  get path() {
    return (
      '/api/v1/studio/orgs/' +
      encodeURIComponent(this.orgId) +
      '/teams/' +
      encodeURIComponent(this.teamId)
    );
  }
  get current() {
    return this.data()?.groups.find((g) => g.id === this.selected);
  }
  get filtered() {
    const term = this.search.toLowerCase().trim();
    return (
      this.data()?.members.filter(
        (m) =>
          (!this.selected || assignments(m).includes(this.selected)) &&
          m.email.toLowerCase().includes(term),
      ) ?? []
    );
  }
  viewGroup(id: string) {
    this.selected = id;
    this.search = '';
    this.notice.set('');
    this.showMembers.emit();
  }
  openGroup(panel: 'Rename group' | 'Archive group' | 'Restore group', group: Group) {
    this.groupAction = group;
    this.open(panel);
  }
  ngOnChanges(changes: SimpleChanges) {
    if (!changes['teamId'] && !changes['orgId'] && !changes['editable']) {
      this.notice.set('');
      return;
    }
    this.groupSearch.set('');
    this.generation++;
    this.dialog?.nativeElement.close();
    this.panel = undefined;
    this.selected = this.search = '';
    this.data.set(undefined);
    this.notice.set('');
    this.usage.set(undefined);
    void this.reload();
    const generation = this.generation;
    void firstValueFrom(
      this.http.get<Record<string, number>>('/api/v1/studio/review-group-usage', {
        headers: { 'X-Runloom-Team': this.teamId },
      }),
    )
      .then((counts) => {
        if (generation === this.generation) this.usage.set(counts);
      })
      .catch(() => {
        /* Usage is optional and never blocks roster management. */
      });
  }
  async reload() {
    const generation = this.generation;
    this.error.set('');
    this.busy.set(true);
    try {
      const result = await this.auth.request<Roster>(this.path + '/review-members');
      if (generation === this.generation) this.data.set(result);
    } catch (e) {
      if (generation === this.generation) {
        this.data.set(undefined);
        this.error.set((e as Error).message);
      }
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }
  open(panel: Panel, member?: Assignment) {
    if (!this.editable || this.busy()) return;
    this.panel = panel;
    this.label = panel === 'Rename group' ? (this.groupAction?.name ?? '') : '';
    this.email = member?.email ?? '';
    this.role = member?.role ?? 'reviewer';
    this.chosen = member
      ? assignments(member)
      : this.selected && !this.current?.archived
        ? [this.selected]
        : [];
    this.csv = '';
    this.preview.set([]);
    this.error.set('');
    this.notice.set('');
    this.dialog?.nativeElement.showModal();
  }
  close() {
    if (this.busy()) return;
    this.dialog?.nativeElement.close();
    this.panel = undefined;
    this.error.set('');
  }
  toggle(id: string) {
    this.chosen = this.chosen.includes(id)
      ? this.chosen.filter((g) => g !== id)
      : [...this.chosen, id];
  }
  async readFile(file?: File) {
    this.preview.set([]);
    this.csv = '';
    this.error.set('');
    if (!file) return;
    if (file.size > 256 * 1024) {
      this.error.set('Choose a CSV up to 256 KiB.');
      return;
    }
    const generation = this.generation;
    this.busy.set(true);
    try {
      const text = await file.text();
      if (generation !== this.generation) return;
      if (!text.trim()) throw new Error('The file is empty.');
      this.csv = text;
    } catch (e) {
      if (generation === this.generation) this.error.set((e as Error).message);
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }
  async save() {
    if (!this.editable || !this.panel || this.busy()) return;
    const generation = this.generation;
    const members = this.path + '/review-members';
    this.busy.set(true);
    this.error.set('');
    try {
      switch (this.panel) {
        case 'Add member':
        case 'Edit member': {
          const [group, ...additional_groups] = this.chosen;
          if (!group) throw new Error('Select a group.');
          await this.auth.request(members + (this.panel === 'Add member' ? '/add' : '/update'), {
            email: this.email.trim(),
            role: this.role,
            group,
            additional_groups,
          });
          if (
            generation === this.generation &&
            this.selected &&
            !this.chosen.includes(this.selected)
          )
            this.selected = group;
          break;
        }
        case 'Remove member':
          await this.auth.request(
            members + '/' + encodeURIComponent(this.email),
            undefined,
            'DELETE',
          );
          break;
        case 'Import CSV': {
          const preview = this.preview().length === 0;
          const result = await this.auth.request<{ changes: Change[] }>(
            members + (preview ? '/preview' : '/import'),
            { csv: this.csv },
          );
          if (preview) {
            if (generation === this.generation) this.preview.set(result.changes);
            return;
          }
          if (generation === this.generation) this.selected = '';
          break;
        }
        default: {
          const create = this.panel === 'New group';
          const body = create
            ? { name: this.label }
            : this.panel === 'Rename group'
              ? { id: this.groupAction?.id, name: this.label }
              : { id: this.groupAction?.id, archived: this.panel === 'Archive group' };
          await this.auth.request<Group>(
            this.path + '/review-groups',
            body,
            create ? 'POST' : 'PATCH',
          );
          if (generation === this.generation) {
            this.groupSearch.set('');
            this.groupAction = undefined;
          }
        }
      }
      if (generation !== this.generation) return;
      this.dialog?.nativeElement.close();
      this.panel = undefined;
      this.search = '';
      this.notice.set('Review access updated.');
      await this.reload();
    } catch (e) {
      if (generation === this.generation) this.error.set((e as Error).message);
    } finally {
      if (generation === this.generation) this.busy.set(false);
    }
  }
}
