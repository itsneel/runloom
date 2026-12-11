import { CommonModule } from '@angular/common';
import {
  ChangeDetectorRef,
  Component,
  Input,
  OnChanges,
  OnDestroy,
  inject,
  ElementRef,
  ViewChild,
} from '@angular/core';
import { ExecutionTimelineComponent } from './components/execution-timeline/execution-timeline.component';
import { FormsModule } from '@angular/forms';
import { TableAction, Notice, WorkspaceBridge } from '@runloom/studio-platform';
import { DashboardApi } from '../../core/api/dashboard-api.service';
import { errorMessage, sorted, withinDates } from '../../shared/utils/dashboard-data';
import { duration, isTest, runStatus, runTagFields, runTags } from './utils/run-history.utils';
import { RunPages } from './utils/run-pages';
import type { RunHistory, RunRecord } from './models/run.models';

@Component({
  selector: 'runloom-run-history',
  imports: [TableAction, CommonModule, FormsModule, Notice, ExecutionTimelineComponent],
  templateUrl: './run-history.component.html',
  styleUrls: ['../../shared/styles/dashboard.scss', './run-history.component.scss'],
})
export class RunHistoryDashboard implements OnChanges, OnDestroy {
  @Input() teamId = '';
  private readonly api = inject(DashboardApi);
  private readonly cd = inject(ChangeDetectorRef);
  @ViewChild('detailsDialog') private detailsDialog?: ElementRef<HTMLDialogElement>;
  readonly bridge = inject(WorkspaceBridge);
  private generation = 0;
  private detailGeneration = 0;
  private requestGeneration = 0;
  private detailTimer?: ReturnType<typeof setTimeout>;
  private searchTimer?: ReturnType<typeof setTimeout>;
  private offset = 0;
  hasMore = false;
  tagKey = '';
  tagValue = '';
  readonly tagFields = runTagFields;
  readonly tagsOf = runTags;
  runs: RunRecord[] = [];
  detail?: RunHistory;
  selectedId = '';
  search = '';
  workflow = '';
  status = '';
  classification = '';
  from = '';
  to = '';
  busy = false;
  detailBusy = false;
  downloading = false;
  downloadMessage = '';
  private downloadGeneration = 0;
  error = '';
  detailError = '';
  refreshed = '';
  sort: 'started' | 'workflow' | 'status' | 'duration' = 'started';
  ascending = false;
  readonly pager = new RunPages(10);
  // State of the latest Next runs fetch, shown beside the page buttons where the user clicked.
  olderRuns: '' | 'loading' | 'failed' = '';
  readonly statusOf = runStatus;
  readonly testRun = isTest;
  get workflows(): string[] {
    return [...new Set(this.runs.map((r) => r.definition_id))].sort();
  }
  get statuses(): string[] {
    return [...new Set(this.runs.map(runStatus))].sort();
  }
  get filtered(): RunRecord[] {
    return this.runs.filter(
      (r) =>
        (!this.workflow || r.definition_id === this.workflow) &&
        (!this.status || runStatus(r) === this.status) &&
        (!this.classification || isTest(r) === (this.classification === 'test')) &&
        withinDates(r.created_at, this.from, this.to),
    );
  }
  get rows(): RunRecord[] {
    return sorted(
      this.pager.rows(this.filtered),
      (r) =>
        this.sort === 'workflow'
          ? r.definition_id
          : this.sort === 'status'
            ? runStatus(r)
            : this.sort === 'duration'
              ? duration(r)
              : r.created_at,
      this.ascending,
    );
  }
  get olderRunsMessage(): string {
    return this.olderRuns === 'loading'
      ? 'Loading older runs…'
      : this.olderRuns === 'failed'
        ? 'Couldn’t load older runs. Select Next runs to try again.'
        : '';
  }
  get page(): number {
    return this.pager.page;
  }
  get pages(): number {
    return this.pager.count(this.filtered.length);
  }
  get completed(): number {
    return this.filtered.filter((r) => r.temporal_status === 'completed').length;
  }
  get openCount(): number {
    return this.filtered.filter((r) => r.temporal_status === 'running').length;
  }
  get failed(): number {
    return this.filtered.filter((r) => ['failed', 'timedout'].includes(r.temporal_status)).length;
  }
  nextPage(): Promise<void> {
    return this.pager.next(
      () => this.filtered.length,
      () => this.hasMore,
      () => this.load(true),
    );
  }
  setSort(sort: typeof this.sort): void {
    this.ascending = this.sort === sort ? !this.ascending : ['workflow', 'status'].includes(sort);
    this.sort = sort;
    this.pager.reset();
  }
  ariaSort(sort: typeof this.sort): string {
    return this.sort === sort ? (this.ascending ? 'ascending' : 'descending') : 'none';
  }
  resetFilters(reload = true): void {
    this.search = '';
    this.tagKey = '';
    this.tagValue = '';
    this.workflow = '';
    this.status = '';
    this.classification = '';
    this.from = '';
    this.to = '';
    this.pager.reset();
    if (reload) this.searchChanged();
  }
  searchChanged(): void {
    clearTimeout(this.searchTimer);
    this.requestGeneration++;
    this.runs = [];
    this.pager.reset();
    this.hasMore = false;
    this.busy = true;
    this.searchTimer = setTimeout(() => void this.load(), 300);
  }
  filterTag(key: string, value: string): void {
    this.tagKey = key;
    this.tagValue = value;
    this.searchChanged();
  }
  ngOnChanges(): void {
    this.close();
    this.generation++;
    this.runs = [];
    this.busy = false;
    this.error = '';
    this.refreshed = '';
    clearTimeout(this.searchTimer);
    this.resetFilters(false);
    void this.load();
  }
  ngOnDestroy(): void {
    this.resetDownload();
    clearTimeout(this.detailTimer);
    clearTimeout(this.searchTimer);
    this.requestGeneration++;
    this.generation++;
    this.detailGeneration++;
  }
  // Resolves true once the runs are loaded, false if the request failed or was superseded.
  async load(more = false): Promise<boolean> {
    if (!this.teamId) return false;
    clearTimeout(this.searchTimer);
    const generation = this.generation;
    const request = ++this.requestGeneration;
    this.busy = true;
    this.error = '';
    this.olderRuns = more ? 'loading' : '';
    try {
      if (Boolean(this.tagKey) !== Boolean(this.tagValue.trim())) {
        throw new Error('Choose a tag and enter its exact value, or clear both fields.');
      }
      const query = new URLSearchParams({
        limit: String(this.pager.size),
        offset: String(more ? this.offset : 0),
        search: this.search.trim(),
      });
      if (this.tagKey) {
        query.set('tag_key', this.tagKey);
        query.set('tag_value', this.tagValue.trim());
      }
      const runs = await this.api.get<RunRecord[]>(this.teamId, `runs?${query}`);
      if (generation !== this.generation || request !== this.requestGeneration) return false;
      this.offset = (more ? this.offset : 0) + runs.length;
      this.hasMore = runs.length === this.pager.size && this.offset <= 1000000;
      // Older runs only append, and a run already shown keeps its place, so page boundaries hold.
      const loaded = new Set(this.runs.map((run) => run.workflow_id));
      this.runs = more ? [...this.runs, ...runs.filter((run) => !loaded.has(run.workflow_id))] : runs;
      this.refreshed = new Date().toISOString();
      this.olderRuns = '';
      if (!more) this.pager.reset();
      if (this.selectedId && !more) await this.open(this.selectedId);
      return true;
    } catch (e) {
      if (generation === this.generation && request === this.requestGeneration) {
        this.error = errorMessage(e);
        this.olderRuns = more ? 'failed' : '';
      }
    } finally {
      if (generation === this.generation && request === this.requestGeneration) this.busy = false;
      this.cd.markForCheck();
    }
    return false;
  }
  async open(id: string): Promise<void> {
    clearTimeout(this.detailTimer);
    const generation = this.generation,
      detailGeneration = ++this.detailGeneration;
    const reveal = this.selectedId !== id;
    this.selectedId = id;
    if (reveal) { this.detail = undefined; this.resetDownload(); }
    this.detailError = '';
    this.detailBusy = true;
    const dialog = this.detailsDialog?.nativeElement;
    if (dialog && !dialog.open) dialog.showModal();
    this.cd.markForCheck();
    try {
      const detail = await this.api.get<RunHistory>(
        this.teamId,
        `runs/${encodeURIComponent(id)}/history?trace=true`,
      );
      if (generation === this.generation && detailGeneration === this.detailGeneration) {
        this.detail = detail;
        if (detail.run.temporal_status === 'running') {
          this.detailTimer = setTimeout(() => void this.open(id), 5000);
        }
      }
    } catch (e) {
      if (generation === this.generation && detailGeneration === this.detailGeneration)
        this.detailError = errorMessage(e);
    } finally {
      if (generation === this.generation && detailGeneration === this.detailGeneration)
        this.detailBusy = false;
      this.cd.markForCheck();
    }
  }
  private resetDownload(): void {
    this.downloadGeneration++;
    this.downloading = false;
    this.downloadMessage = '';
  }
  async downloadFiles(): Promise<void> {
    if (this.downloading || !this.detail) return;
    const run = this.detail.run;
    const generation = ++this.downloadGeneration;
    this.downloading = true;
    this.downloadMessage = '';
    try {
      const data = await this.api.download(this.teamId, `runs/${encodeURIComponent(run.workflow_id)}/files.zip`);
      if (generation !== this.downloadGeneration) return;
      const url = URL.createObjectURL(data);
      const link = document.createElement('a');
      link.href = url;
      link.download = 'run-' + run.temporal_run_id + '-files.zip';
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (error) {
      const failure = error as { error?: Blob };
      let message = 'Could not download the run files. Try again.';
      if (failure.error instanceof Blob) {
        try { message = JSON.parse(await failure.error.text()).detail || message; } catch { /* Keep the fallback for network errors. */ }
      }
      if (generation === this.downloadGeneration) this.downloadMessage = message;
    } finally {
      if (generation === this.downloadGeneration) this.downloading = false;
      this.cd.markForCheck();
    }
  }
  close(): void {
    this.resetDownload();
    this.detailsDialog?.nativeElement.close();
    clearTimeout(this.detailTimer);
    this.detailGeneration++;
    this.selectedId = '';
    this.detail = undefined;
    this.detailError = '';
    this.detailBusy = false;
  }
  durationLabel(run: RunRecord): string {
    const ms = duration(run);
    return ms < 0
      ? '—'
      : ms < 1000
        ? ms + ' ms'
        : ms < 60000
          ? (ms / 1000).toFixed(1) + ' s'
          : (ms / 60000).toFixed(1) + ' min';
  }
  tone(run: RunRecord): string {
    return ['failed', 'timedout'].includes(run.temporal_status)
      ? 'danger'
      : run.temporal_status === 'completed'
        ? 'success'
        : run.temporal_status === 'running'
          ? 'warning'
          : '';
  }
}
