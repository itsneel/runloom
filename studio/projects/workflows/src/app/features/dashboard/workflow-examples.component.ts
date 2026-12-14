import { Component, EventEmitter, inject, Input, Output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { WorkflowApiService } from '../../core/api/workflow-api.service';
import guided from '../builder/model/guided-examples.json';
import {
  downloadSample,
  loadCatalog,
  type LibraryItem,
  type WorkflowExample,
} from './workflow-library';

const bundled = [guided.invoice.item, guided.parallel.item];
const greetingPath = 'basics/greeting-example';
const reviewPath = 'advanced/callback-review-demo';
// Use the shipped index until the user requests a refresh. Keep it across dashboard visits.
let cached: LibraryItem[] = guided.publicItems;

@Component({
  selector: 'runloom-workflow-examples',
  imports: [FormsModule],
  templateUrl: './workflow-examples.component.html',
  styleUrl: './workflow-examples.component.scss',
})
export class WorkflowExamplePicker {
  @Input() projectId = '';
  @Input() shared = false;
  @Input() disabled = false;
  @Output() example = new EventEmitter<WorkflowExample>();
  @Output() invoice = new EventEmitter<{ group: string; matched: boolean }>();

  private readonly api = inject(WorkflowApiService);
  private request = 0;
  private destroyed = false;
  readonly items = signal(cached);
  readonly refreshing = signal(false);
  readonly downloading = signal(false);
  readonly status = signal('');
  readonly issue = signal('');
  readonly groups = signal<string[]>([]);
  readonly groupStatus = signal('');
  group = '';
  matched = false;
  selection = this.defaultSelection();
  readonly guided = guided;

  ngOnChanges() {
    if (this.downloading()) {
      this.request++;
      this.downloading.set(false);
    }
    if (this.shared && this.selection === 'invoice') void this.select(this.defaultSelection());
  }
  ngOnDestroy() {
    this.destroyed = true;
    this.request++;
  }
  private defaultSelection() {
    return this.items().some((item) => item.path === reviewPath)
      ? reviewPath
      : 'parallel-subworkflows';
  }
  get hasGreeting() {
    return this.items().some((item) => item.path === greetingPath);
  }
  async tryGreeting() {
    if (!this.hasGreeting || this.disabled || this.downloading()) return;
    await this.select(greetingPath);
    await this.tryExample();
  }
  get selected(): LibraryItem | undefined {
    switch (this.selection) {
      case 'invoice':
        return guided.invoice.item;
      case 'parallel-subworkflows':
        return guided.parallel.item;
      default:
        return this.items().find((item) => item.path === this.selection);
    }
  }
  async refresh() {
    if (this.refreshing() || this.downloading()) return;
    this.refreshing.set(true);
    try {
      const items = await loadCatalog();
      if (this.destroyed) return;
      // Keep guided actions tied to reviewed local releases, never to downloaded code.
      cached = items.filter(
        (item) =>
          !bundled.some(
            (local) =>
              local.path === item.path &&
              local.sha256 === item.sha256 &&
              (!item.inputSha256 || local.inputSha256 === item.inputSha256),
          ),
      );
      this.items.set(cached);
      this.status.set('');
      if (!this.selected) {
        await this.select(this.defaultSelection());
        this.issue.set('The selected example is no longer available. Choose another example.');
      }
    } catch {
      this.status.set(
        'Could not refresh the public library. You can still try the bundled examples.',
      );
    } finally {
      this.refreshing.set(false);
    }
  }
  async select(value: string) {
    this.selection = value;
    const request = ++this.request;
    this.downloading.set(false);
    this.issue.set('');
    if (value !== 'invoice') return;
    this.group = '';
    this.groups.set([]);
    this.groupStatus.set('Loading groups…');
    try {
      const groups = await this.api.reviewGroups();
      if (this.request !== request) return;
      this.groups.set(groups);
      this.group = groups[0] || '';
      this.groupStatus.set(
        groups.length
          ? ''
          : 'Add a reviewer to a group in Review → Team members, then refresh groups.',
      );
    } catch {
      if (this.request === request) this.groupStatus.set('Review groups could not be loaded.');
    }
  }
  async tryExample() {
    if (this.destroyed || this.disabled || this.downloading()) return;
    if (this.selection === 'invoice') {
      if (!this.shared && this.group)
        this.invoice.emit({ group: this.group, matched: this.matched });
      return;
    }
    if (this.selection === 'parallel-subworkflows') {
      this.example.emit(this.selection);
      return;
    }
    const item = this.selected;
    if (!item) return;
    const request = ++this.request;
    const project = this.projectId;
    this.downloading.set(true);
    this.issue.set('');
    try {
      const sample = await downloadSample(item);
      if (
        this.request === request &&
        !this.disabled &&
        project === this.projectId &&
        this.selected?.sha256 === item.sha256 &&
        this.selected?.inputSha256 === item.inputSha256
      )
        this.example.emit(sample);
    } catch (error) {
      if (this.request === request)
        this.issue.set(
          error instanceof Error && !(error instanceof TypeError)
            ? error.message
            : 'Could not download this example. Check your connection or choose a bundled example.',
        );
    } finally {
      if (this.request === request) this.downloading.set(false);
    }
  }
}
