import {
  ChangeDetectorRef,
  Component,
  EventEmitter,
  inject,
  Input,
  OnChanges,
  OnDestroy,
  Output,
} from '@angular/core';
import { DashboardApi } from '../../../../core/api/dashboard-api.service';
import type { RunRecord } from '../../models/run.models';
import { mergeTreePage } from '../../utils/run-tree';
import { RunTree } from '../run-tree/run-tree.component';

@Component({
  selector: 'runloom-related-runs',
  imports: [RunTree],
  templateUrl: './related-runs.component.html',
  styleUrl: './related-runs.component.scss',
})
export class RelatedRuns implements OnChanges, OnDestroy {
  @Input({ required: true }) public teamId = '';
  @Input({ required: true }) public run!: RunRecord;
  @Output() public openRun = new EventEmitter<string>();
  private readonly api = inject(DashboardApi);
  private readonly cd = inject(ChangeDetectorRef);
  private request = 0;
  private identity = '';
  private loaded = false;
  public retryCursor = '';
  public expanded = false;
  public busy = false;
  public failed = false;
  public next = '';
  public rows: RunRecord[] = [];

  public get root() {
    return this.run.metadata?.root_execution_id;
  }

  public get hasLinks() {
    return !!(
      this.run.state?.parent_workflow_id ||
      Object.keys(this.run.state?.child_workflows ?? {}).length
    );
  }

  public ngOnChanges(): void {
    const key = JSON.stringify([this.teamId, this.root || this.run.workflow_id]);
    if (key === this.identity) {
      // Polling and navigation within the same family keep open branches and loaded pages.
      this.rows = mergeTreePage(this.rows, [this.run]);
      return;
    }
    this.identity = key;
    this.request++;
    this.rows = mergeTreePage([], [this.run]);
    this.next = '';
    this.loaded = this.busy = this.failed = false;
    this.expanded = this.hasLinks || (!!this.root && this.root !== this.run.workflow_id);
    if (this.expanded && this.root) void this.load();
  }

  public toggle(): void {
    this.expanded = !this.expanded;
    if (this.expanded && this.root && !this.loaded && !this.busy) void this.load();
  }

  public async load(cursor = ''): Promise<void> {
    if (!this.root || this.busy) return;
    const request = ++this.request;
    this.retryCursor = cursor;
    this.busy = true;
    this.failed = false;
    const query = new URLSearchParams({
      tag_key: 'root_execution_id',
      tag_value: this.root,
      limit: '50',
    });
    if (cursor) query.set('cursor', cursor);
    try {
      const page = await this.api.page<RunRecord[]>(this.teamId, 'runs?' + query);
      if (request !== this.request) return;
      this.rows = mergeTreePage(cursor ? this.rows : [], [...page.body, this.run]);
      this.next = page.next;
      this.loaded = true;
    } catch {
      if (request === this.request) this.failed = true;
    } finally {
      if (request === this.request) {
        this.busy = false;
        this.cd.markForCheck();
      }
    }
  }

  public ngOnDestroy(): void {
    this.request++;
  }
}
