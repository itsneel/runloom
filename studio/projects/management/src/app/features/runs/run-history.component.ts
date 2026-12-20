import { CopyValue } from '../../shared/components/copy-value/copy-value.component';
import { RelatedRuns } from './components/related-runs/related-runs.component';
import { RunTree } from './components/run-tree/run-tree.component';
import { mergeTreePage } from './utils/run-tree';
import { readRunFilters, runFilterQuery } from './utils/run-filters';
import { WebhookHistory } from '../webhooks/history.component';
import { CommonModule, Location } from '@angular/common';
import { ActivatedRoute, Router } from '@angular/router';
import {
  ChangeDetectorRef,
  Component,
  Input,
  OnChanges,
  OnDestroy,
  inject,
  ElementRef,
  SimpleChanges,
  effect,
  viewChild,
} from '@angular/core';
import { ExecutionTimelineComponent } from './components/execution-timeline/execution-timeline.component';
import { FormsModule } from '@angular/forms';
import { TableAction, Notice, WorkspaceBridge } from '@runloom/studio-platform';
import { DashboardApi } from '../../core/api/dashboard-api.service';
import { errorMessage, sorted } from '../../shared/utils/dashboard-data';
import {
  duration,
  durationLabel,
  runTone,
  isTest,
  runStatus,
  runStatuses,
  runTagFields,
  runTags,
} from './utils/run-history.utils';
import type { RunCounts, RunHistory, RunRecord } from './models/run.models';

@Component({
  selector: 'runloom-run-history',
  imports: [
    CopyValue,
    RunTree,
    RelatedRuns,
    WebhookHistory,
    TableAction,
    CommonModule,
    FormsModule,
    Notice,
    ExecutionTimelineComponent,
  ],
  templateUrl: './run-history.component.html',
  styleUrls: ['../../shared/styles/dashboard.scss', './run-history.component.scss'],
})
export class RunHistoryDashboard implements OnChanges, OnDestroy {
  @Input() public teamId = '';
  @Input() public canTerminate = false;
  private readonly api = inject(DashboardApi);
  private readonly cd = inject(ChangeDetectorRef);
  private readonly detailsDialog = viewChild<ElementRef<HTMLDialogElement>>('detailsDialog');
  private readonly router = inject(Router);
  private readonly location = inject(Location);
  private readonly route = inject(ActivatedRoute);
  public readonly bridge = inject(WorkspaceBridge);
  private generation = 0;
  private detailGeneration = 0;
  private requestGeneration = 0;
  private countsGeneration = 0;
  private detailTimer?: ReturnType<typeof setTimeout>;
  private searchTimer?: ReturnType<typeof setTimeout>;
  // Cursor of each page visited, newest first ('' is page 1), so Previous re-reads the same page.
  private cursors = [''];
  // The server's cursor for the page after the one shown; empty on the last page.
  private nextCursor = '';
  public customTag = '';
  public listLink = '';
  public runLink = '';
  public wrongTeam = false;
  public tagKey = '';
  public tagValue = '';
  public readonly tagFields = runTagFields;
  public readonly tagsOf = runTags;
  public runs: RunRecord[] = [];
  public detail?: RunHistory;
  public showWebhooks = false;

  public openOperations(): void {
    void this.router.navigate(['/operations'], {
      queryParams: { failure: this.selectedId, team: this.teamId },
    });
  }

  public selectedId = '';
  public search = '';
  public workflow = '';
  public status = '';
  public classification = '';
  public from = '';
  public to = '';
  public busy = false;
  public detailBusy = false;
  public downloading = false;
  public downloadMessage = '';
  public terminationOpen = false;
  public terminationBusy = false;
  public terminationReason = '';
  public terminationMessage = '';
  private terminationGeneration = 0;
  private downloadGeneration = 0;
  public error = '';
  public detailError = '';
  public refreshed = '';
  public sort: 'started' | 'workflow' | 'status' | 'duration' = 'started';
  public ascending = false;
  public readonly pageSize = 10;
  public tree = true;

  public get switchingRun(): boolean {
    return !!this.detail && this.detail.run.workflow_id !== this.selectedId;
  }

  public setView(tree: boolean): void {
    if (this.tree === tree) return;
    this.tree = tree;
    this.resetPages();
    void this.load();
  }
  public page = 0;
  // Totals for every run matching the filters, from the server; null until loaded.
  public counts: RunCounts | null = null;
  // State of the latest Next or Previous fetch, shown beside the page buttons where the user clicked.
  public pageLoad: '' | 'loading' | 'failed' = '';
  public readonly statuses = runStatuses;
  public readonly statusOf = runStatus;
  public readonly testRun = isTest;
  private definitions: string[] = [];

  public get workflows(): string[] {
    return [...new Set([...this.definitions, ...this.runs.map((r) => r.definition_id)])].sort();
  }

  public get rows(): RunRecord[] {
    return sorted(
      this.runs,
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

  public get hasNext(): boolean {
    return Boolean(this.nextCursor);
  }

  public get pageLabel(): string {
    const pages =
      this.counts && !this.counts.capped ? Math.ceil(this.counts.total / this.pageSize) : 0;
    return pages > this.page ? `Page ${this.page + 1} of ${pages}` : `Page ${this.page + 1}`;
  }

  public get pageLoadMessage(): string {
    return this.pageLoad === 'loading'
      ? 'Loading runs…'
      : this.pageLoad === 'failed'
        ? 'Couldn’t load this page. Select Next runs or Previous runs to try again.'
        : '';
  }

  public total(value: number | undefined): string {
    return value === undefined ? '—' : value + (this.counts?.capped ? '+' : '');
  }

  public nextPage(): void {
    if (this.nextCursor) void this.load(this.page + 1);
  }

  public previousPage(): void {
    // The filters are unchanged, so the totals are too: don't rerun the costly count.
    if (this.page) void this.load(this.page - 1, false);
  }

  public setSort(sort: typeof this.sort): void {
    this.ascending = this.sort === sort ? !this.ascending : ['workflow', 'status'].includes(sort);
    this.sort = sort;
  }

  public ariaSort(sort: typeof this.sort): string {
    return this.sort === sort ? (this.ascending ? 'ascending' : 'descending') : 'none';
  }

  public resetFilters(reload = true): void {
    Object.assign(this, readRunFilters(new URLSearchParams()));
    this.wrongTeam = false;
    if (reload) this.searchChanged();
  }

  // Every filter is applied by the server, so a change reloads page 1 (typing is debounced).
  public searchChanged(): void {
    clearTimeout(this.searchTimer);
    this.requestGeneration++;
    this.resetPages();
    this.busy = true;
    this.searchTimer = setTimeout(() => void this.load(), 300);
  }

  // Drops the rows, totals and cursors of the previous filters or team, so none of them reaches the next request.
  private resetPages(): void {
    this.countsGeneration++;
    this.runs = [];
    this.counts = null;
    this.page = 0;
    this.cursors = [''];
    this.nextCursor = '';
    this.pageLoad = '';
  }

  public filterTag(key: string, value: string): void {
    this.tagKey = key;
    this.tagValue = value;
    this.searchChanged();
  }

  public filterCustomTag(tag: string): void {
    if (this.selectedId) this.close();
    this.customTag = tag;
    this.searchChanged();
  }

  // Share just the filters and the current team, never a cursor or an unrelated route parameter.
  private historyUrl(filters: URLSearchParams, runId = '') {
    return this.router.createUrlTree(runId ? ['runs', runId] : ['runs'], {
      relativeTo: this.route,
      queryParams: {
        ...Object.fromEntries(filters),
        history_team: this.teamId,
        view: this.tree ? 'tree' : 'list',
      },
    });
  }

  private shareLink(filters: URLSearchParams, runId = ''): string {
    const url = this.router.serializeUrl(this.historyUrl(filters, runId));
    return new URL(this.location.prepareExternalUrl(url), window.location.href).href;
  }

  public constructor() {
    // The dialog is rendered only after the team loads. A linked run need not be on this page.
    effect(() => {
      // The host keeps Management mounted as its child route changes.
      if (!this.router.lastSuccessfulNavigation()) return;
      const id = this.route.snapshot.firstChild?.paramMap.get('runId');
      if (!this.detailsDialog() || this.wrongTeam) return;
      if (id && id !== this.selectedId) void this.loadDetails(id);
      if (!id && this.selectedId) this.dismiss();
    });
  }

  public ngOnChanges(changes: SimpleChanges): void {
    if (!changes['teamId']) return;
    this.dismiss();
    if (changes['teamId'].previousValue && this.route.snapshot.firstChild?.paramMap.has('runId')) {
      void this.clearRunUrl();
    }
    this.generation++;
    this.requestGeneration++;
    this.resetPages();
    this.definitions = [];
    this.busy = false;
    this.error = '';
    this.refreshed = '';
    clearTimeout(this.searchTimer);
    this.resetFilters(false);
    const params = this.route.snapshot.queryParamMap;
    const linkedTeam = params.get('history_team');
    this.tree = params.get('view') !== 'list';
    if (linkedTeam === this.teamId || (!linkedTeam && !changes['teamId'].previousValue)) {
      Object.assign(this, readRunFilters(params));
    } else if (linkedTeam && !changes['teamId'].previousValue) {
      this.wrongTeam = true;
    }
    if (!this.wrongTeam) void this.load();
    void this.loadDefinitions();
  }

  public ngOnDestroy(): void {
    this.resetDownload();
    clearTimeout(this.detailTimer);
    clearTimeout(this.searchTimer);
    this.requestGeneration++;
    this.generation++;
    this.detailGeneration++;
  }

  // The Workflow filter lists every team workflow, not only those on the current page.
  private async loadDefinitions(): Promise<void> {
    const generation = this.generation;
    try {
      const definitions = await this.api.get<{ id: string }[]>(this.teamId, 'definitions');
      if (generation === this.generation) this.definitions = definitions.map((d) => d.id);
    } catch {
      // The filter still lists the workflows of the runs shown.
    }
    this.cd.markForCheck();
  }

  // Loads one page from the server. Page 1 (and Refresh) also reloads the totals.
  public async load(page = 0, counts = page === 0): Promise<void> {
    if (!this.teamId) return;
    clearTimeout(this.searchTimer);
    const generation = this.generation;
    const request = ++this.requestGeneration;
    const refreshId = this.selectedId;
    this.busy = true;
    this.error = '';
    this.pageLoad = page === this.page ? '' : 'loading';
    try {
      const filters = runFilterQuery(this);
      this.listLink = this.shareLink(filters);
      // Keep a pasted link accurate when it is edited or cleared.
      const route = this.route.snapshot;
      if (
        !this.selectedId &&
        !route.firstChild?.paramMap.has('runId') &&
        (!this.tree || route.queryParamMap.has('history_team'))
      ) {
        const target = this.historyUrl(filters);
        if (this.router.serializeUrl(target) !== this.router.url)
          void this.router.navigateByUrl(target, { replaceUrl: true });
      }
      const query = new URLSearchParams(filters);
      query.set('limit', this.tree ? '50' : String(this.pageSize));
      if (this.cursors[page]) query.set('cursor', this.cursors[page]);
      // Totals load on their own: the rows show as soon as they arrive, and still work if the totals fail.
      if (counts) void this.loadCounts(filters);
      const result = await this.api.page<RunRecord[]>(this.teamId, `runs?${query}`);
      if (generation !== this.generation || request !== this.requestGeneration) return;
      // Its runs left the filter since it was paged (a status changed, say): show the last page with runs.
      if (!this.tree && page > 0 && !result.body.length && !result.next)
        return await this.load(page - 1, false);
      // Tree pages accumulate so a later parent joins its existing children.
      this.runs = this.tree ? mergeTreePage(page ? this.runs : [], result.body) : result.body;
      this.page = page;
      this.nextCursor = result.next;
      this.cursors = [...this.cursors.slice(0, page + 1), ...(result.next ? [result.next] : [])];
      this.refreshed = new Date().toISOString();
      this.pageLoad = '';
      if (refreshId && this.selectedId === refreshId) await this.loadDetails(refreshId);
    } catch (e) {
      if (generation === this.generation && request === this.requestGeneration) {
        this.error = errorMessage(e);
        this.pageLoad = page === this.page ? '' : 'failed';
      }
    } finally {
      if (generation === this.generation && request === this.requestGeneration) this.busy = false;
      this.cd.markForCheck();
    }
  }

  // Only a successful count for this refresh can supply totals and a page count.
  private async loadCounts(filters: URLSearchParams): Promise<void> {
    const generation = this.generation;
    const request = ++this.countsGeneration;
    this.counts = null;
    try {
      const counts = await this.api.get<RunCounts>(this.teamId, `run-counts?${filters}`);
      if (generation === this.generation && request === this.countsGeneration) this.counts = counts;
    } catch {
      // Leave the totals unavailable. Rows and cursor navigation still work.
    }
    this.cd.markForCheck();
  }

  public open(id: string, related = false): void {
    // Related runs replace the dialog entry, preserving the original list or
    // the absence of a list entry for a pasted detail link.
    const state = this.location.getState() as { runListTeam?: string } | null;
    void this.router.navigate(['runs', id], {
      relativeTo: this.route,
      queryParamsHandling: 'preserve',
      preserveFragment: true,
      replaceUrl: related,
      state: { runListTeam: related ? state?.runListTeam : this.teamId },
    });
  }

  private clearRunUrl() {
    return this.router.navigate(['runs'], {
      relativeTo: this.route,
      queryParamsHandling: 'preserve',
      preserveFragment: true,
      replaceUrl: true,
    });
  }

  public async loadDetails(id: string): Promise<void> {
    clearTimeout(this.detailTimer);
    const generation = this.generation,
      detailGeneration = ++this.detailGeneration;
    if (this.selectedId !== id) {
      // Keep the displayed run and its tree mounted until the next history is ready.
      this.selectedId = id;
      // Direct links omit search text and tags from the list.
      this.runLink = this.shareLink(new URLSearchParams(), id);
      this.showWebhooks = false;
      this.resetDownload();
      this.resetTermination();
    }
    this.detailError = '';
    this.detailBusy = true;
    const dialog = this.detailsDialog()?.nativeElement;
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
          this.detailTimer = setTimeout(() => void this.loadDetails(id), 5000);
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

  public async downloadFiles(): Promise<void> {
    if (this.switchingRun || this.downloading || !this.detail) return;
    const run = this.detail.run;
    const generation = ++this.downloadGeneration;
    this.downloading = true;
    this.downloadMessage = '';
    try {
      const data = await this.api.download(
        this.teamId,
        `runs/${encodeURIComponent(run.workflow_id)}/files.zip`,
      );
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
        try {
          message = JSON.parse(await failure.error.text()).detail || message;
        } catch {
          /* Keep the fallback for network errors. */
        }
      }
      if (generation === this.downloadGeneration) this.downloadMessage = message;
    } finally {
      if (generation === this.downloadGeneration) this.downloading = false;
      this.cd.markForCheck();
    }
  }

  private resetTermination(): void {
    this.terminationGeneration++;
    this.terminationOpen = false;
    this.terminationBusy = false;
    this.terminationReason = '';
    this.terminationMessage = '';
  }

  public async terminate(): Promise<void> {
    const run = this.detail?.run;
    const reason = this.terminationReason.trim();
    if (
      this.switchingRun ||
      !this.canTerminate ||
      !this.terminationOpen ||
      this.terminationBusy ||
      !reason ||
      !run?.temporal_run_id ||
      run.temporal_status !== 'running'
    )
      return;
    const generation = ++this.terminationGeneration;
    this.terminationBusy = true;
    this.terminationMessage = '';
    try {
      await this.api.post(this.teamId, `runs/${encodeURIComponent(run.workflow_id)}/terminate`, {
        temporal_run_id: run.temporal_run_id,
        reason,
      });
      if (generation !== this.terminationGeneration) return;
      this.terminationOpen = false;
      this.terminationReason = '';
      this.terminationMessage = 'Run terminated.';
      await this.load(this.page, true);
    } catch (error) {
      if (generation !== this.terminationGeneration) return;
      this.terminationMessage = errorMessage(error);
      await this.loadDetails(run.workflow_id);
    } finally {
      if (generation === this.terminationGeneration) this.terminationBusy = false;
      this.cd.markForCheck();
    }
  }

  public close(): void {
    if (!this.selectedId) return;
    // Only pop entries opened from this list. A pasted link may have an unrelated previous page.
    const state = this.location.getState() as { runListTeam?: string } | null;
    if (state?.runListTeam === this.teamId) this.location.back();
    else void this.clearRunUrl();
  }

  private dismiss(): void {
    this.resetTermination();
    this.resetDownload();
    this.detailsDialog()?.nativeElement.close();
    clearTimeout(this.detailTimer);
    this.detailGeneration++;
    this.showWebhooks = false;
    this.selectedId = '';
    this.runLink = '';
    this.detail = undefined;
    this.detailError = '';
    this.detailBusy = false;
  }
  public readonly durationLabel = durationLabel;
  public readonly tone = runTone;
}
