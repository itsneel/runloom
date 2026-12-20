import { CommonModule } from '@angular/common';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import {
  ChangeDetectorRef,
  Component,
  DestroyRef,
  ElementRef,
  ViewChild,
  effect,
  inject,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { AuthService } from '@runloom/studio-platform';
import { firstValueFrom } from 'rxjs';

interface Failure {
  can_correct?: boolean;
  input_changes?: { added: number; removed: number; changed: number };
  workflow_id: string;
  run_id: string;
  definition_id: string;
  name: string;
  version: number;
  step: string;
  error: string;
  failed_at: string;
  status: string;
  blocked?: string;
  first?: string;
  retry_blocked?: string;
  reused?: string[];
  email_retry?: boolean;
  effects: string[];
  attempt_count: number;
}
interface Policy {
  corrected_enabled?: boolean;
  bulk_enabled?: boolean;
  retry_enabled?: boolean;
  enabled: boolean;
  operators: string[];
  max_attempts: number;
  window_days: number;
  revision: number;
}
interface Attempt {
  batch_id?: string;
  method: Method;
  step?: string;
  reused?: string[];
  id: string;
  workflow_id?: string;
  run_id?: string;
  actor: string;
  status: string;
  reason: string;
  evidence?: string;
  created: string;
  finished?: string;
  failure?: string;
}
interface Detail extends Failure {
  history: Attempt[];
  policy?: Policy;
  viewers?: { email: string; user_id: string }[];
  children?: Record<string, string>;
  can_resolve: boolean;
}
type Method = 'correct' | 'retry' | 'restart' | 'resolve';
interface Preview {
  method: Method;
  preview: string;
  plan: Failure;
  expires: string;
}

interface BatchRow {
  row: Failure;
  state: 'checking' | 'ready' | 'blocked' | 'sending' | 'accepted' | 'unknown';
  message: string;
  plan?: Preview;
}
@Component({
  selector: 'runloom-operations',
  imports: [CommonModule, FormsModule, RouterLink],
  templateUrl: './operations.component.html',
  styleUrl: './operations.component.scss',
})
export class OperationsComponent {
  private readonly auth = inject(AuthService);
  private readonly cd = inject(ChangeDetectorRef);
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  @ViewChild('dialog') public dialog!: ElementRef<HTMLDialogElement>;
  private generation = 0;
  private selection = 0;
  private poll?: ReturnType<typeof setTimeout>;
  public team = '';
  public rows: Failure[] = [];
  public next = '';
  public history = false;
  public search = '';
  public version: number | null = null;
  public from = '';
  public until = '';
  public eligibility = '';
  public busy = false;
  public inspecting = false;
  public submitting = false;
  public error = '';
  public detailError = '';
  public notice = '';
  public detail?: Detail;
  public preview?: Preview;
  public reason = '';
  public evidence = '';
  public discard = false;
  public confirmationError = '';
  public stale = false;
  public readonly labels: Record<string, string> = {
    unresolved: 'Unresolved',
    verification: 'Verify effects',
    dispatching: 'Starting',
    running: 'Recovering',
    completed: 'Recovered',
    manual: 'Resolved manually',
    not_started: 'Not started',
  };

  public constructor() {
    effect(() => {
      const team = this.auth.teamId();
      const role = [this.auth.profile()?.user.id, this.auth.teamAdmin(), this.auth.canEdit()];
      const navigation = this.router.lastSuccessfulNavigation();
      untracked(() => {
        if (!navigation) return;
        const key = [team, ...role].join('/');
        if (this.scope !== key) {
          this.scope = key;
          this.team = team;
          this.rows = [];
          this.next = '';
          this.reset();
          this.history = false;
          this.generation++;
          this.busy = false;
          this.error = '';
          if (team) void this.list();
        }
        const query = this.route.snapshot.queryParamMap;
        this.clearDetail();
        if (query.get('team') && query.get('team') !== team) {
          this.detailError = 'Select the original team to open this failure.';
        } else if (team && query.get('failure')) {
          void this.inspect(query.get('failure')!);
        }
        this.cd.markForCheck();
      });
    });
    inject(DestroyRef).onDestroy(() => {
      this.generation++;
      this.clearDetail();
    });
  }
  @ViewChild('batchDialog') public batchDialog!: ElementRef<HTMLDialogElement>;
  public readonly selected = new Set<string>();
  public batch: BatchRow[] = [];
  public batchId = '';
  public batchReason = '';
  public batchMethod: 'retry' | 'restart' = 'retry';
  public batchSent = false;
  public batchDiscard = false;
  public batchBusy = false;

  public toggleRow(id: string) {
    if (this.selected.has(id)) this.selected.delete(id);
    else if (this.selected.size < 20) this.selected.add(id);
  }

  public get chosen() {
    return this.filtered.filter((row) => this.selected.has(row.workflow_id));
  }

  public get remaining() {
    return this.batch.filter((entry) => entry.state === 'ready' || entry.state === 'unknown')
      .length;
  }

  private resetBatch() {
    this.batchDialog?.nativeElement.close();
    this.batch = [];
    this.batchReason = '';
    this.batchBusy = this.batchSent = this.batchDiscard = false;
    this.selected.clear();
  }

  public closeBatch(force = false) {
    if (this.batchBusy) return;
    if (!force && !this.batchSent && this.batchReason.trim()) {
      this.batchDiscard = true;
      return;
    }
    const changed = this.batchSent;
    this.resetBatch();
    if (changed) this.refresh();
  }

  public async previewBatch(method: 'retry' | 'restart') {
    if (this.batchBusy || !this.chosen.length) return;
    this.batchMethod = method;
    // getRandomValues is also available on development HTTP origins.
    const bytes = crypto.getRandomValues(new Uint8Array(16));
    bytes[6] = (bytes[6] & 15) | 64;
    bytes[8] = (bytes[8] & 63) | 128;
    this.batchId = Array.from(
      bytes,
      (v, i) => ([4, 6, 8, 10].includes(i) ? '-' : '') + v.toString(16).padStart(2, '0'),
    ).join('');
    this.batch = this.chosen.map((row) => ({ row, state: 'checking', message: 'Checking…' }));
    this.batchDialog.nativeElement.showModal();
    await this.processBatch(false);
  }

  public async processBatch(confirm: boolean) {
    if (this.batchBusy || (confirm && (!this.remaining || !this.batchReason.trim()))) return;
    this.batchBusy = true;
    if (confirm) this.batchSent = true;
    const batch = this.batch;
    // Serialize requests so each row rechecks authorization and consumes its
    // own reservation. A lost reply retries only that row with the same ID.
    for (const entry of batch) {
      if (this.batch !== batch) return;
      if (confirm && (!entry.plan || !['ready', 'unknown'].includes(entry.state))) continue;
      const path = '/' + encodeURIComponent(entry.row.workflow_id);
      const body = { method: this.batchMethod, batch_id: this.batchId };
      try {
        if (!confirm) {
          const plan = await this.request<Preview>(path + '/preview', body);
          entry.plan = plan;
          entry.state = 'ready';
          entry.message = 'Ready';
        } else {
          entry.state = 'sending';
          entry.message = 'Submitting…';
          this.cd.markForCheck();
          const attempt = await this.request<Attempt>(path + '/confirm', {
            ...body,
            preview: entry.plan!.preview,
            reason: this.batchReason.trim(),
          });
          entry.state = 'accepted';
          entry.message = 'Recorded · ' + (this.labels[attempt.status] || attempt.status);
        }
      } catch (error) {
        const status = error instanceof HttpErrorResponse ? error.status : 0;
        if (confirm && (!status || status >= 500 || status === 408)) {
          entry.state = 'unknown';
          entry.message = 'Response unknown. Retry this confirmation or check history.';
        } else {
          entry.state = 'blocked';
          entry.message =
            status === 403 ? 'Bulk access is disabled or access changed.' : this.message(error);
          if (!confirm && status === 409 && this.batch === batch) {
            try {
              const detail = await this.request<Detail>(path);
              entry.message = ['dispatching', 'running'].includes(detail.status)
                ? 'Already active'
                : (this.batchMethod === 'retry' ? detail.retry_blocked : detail.blocked) ||
                  entry.message;
            } catch {
              /* retain the original safe response */
            }
          }
        }
      }
      if (this.batch === batch) this.cd.markForCheck();
    }
    if (this.batch === batch) {
      this.batchBusy = false;
      this.cd.markForCheck();
    }
  }
  private scope = '';

  private clearDetail() {
    this.resetBatch();
    this.resetCorrection();
    clearTimeout(this.poll);
    this.selection++;
    this.dialog?.nativeElement.close();
    this.preview = this.detail = undefined;
    this.detailError = this.notice = this.reason = this.evidence = '';
    this.inspecting = this.submitting = false;
  }

  private request<T>(suffix: string, body?: unknown) {
    return firstValueFrom(
      this.http.request<T>(body ? 'POST' : 'GET', '/api/v1/studio/operations' + suffix, {
        headers: { 'X-Runloom-Team': this.team },
        body,
      }),
    );
  }

  private message(error: unknown) {
    if (error instanceof HttpErrorResponse) {
      switch (error.status) {
        case 403:
          return 'Operations requires editor access or an operator grant for this version.';
        case 404:
          return 'This failure is unavailable or outside your access.';
        case 409:
          return 'The recovery plan changed. Refresh and review it again.';
        case 422:
          return 'Check the policy limits, team members or length of your reason and evidence.';
      }
    }
    return 'Operations is unavailable. Try again.';
  }

  public async list(cursor = '') {
    if (this.busy) return;
    const generation = this.generation;
    this.busy = true;
    this.error = '';
    try {
      const page = await this.request<{ items: Failure[]; next: string }>(
        cursor ? '?cursor=' + encodeURIComponent(cursor) : '',
      );
      if (generation !== this.generation) return;
      this.rows = cursor ? [...this.rows, ...page.items] : page.items;
      this.next = page.next;
    } catch (e) {
      if (generation !== this.generation) return;
      this.error = this.message(e);
      if (e instanceof HttpErrorResponse && e.status === 403) {
        this.rows = [];
        this.next = '';
        this.clearDetail();
      }
    } finally {
      if (generation === this.generation) {
        this.busy = false;
        this.cd.markForCheck();
      }
    }
  }

  public select(id?: string) {
    if (this.submitting) return;
    if (
      id &&
      this.route.snapshot.queryParamMap.get('failure') === id &&
      this.route.snapshot.queryParamMap.get('team') === this.team
    ) {
      this.clearDetail();
      void this.inspect(id);
      return;
    }
    void this.router.navigate(['/operations'], {
      queryParams: id ? { failure: id, team: this.team } : {},
    });
  }

  public refresh() {
    void this.list();
    const id = this.route.snapshot.queryParamMap.get('failure');
    if (
      id &&
      (!this.route.snapshot.queryParamMap.get('team') ||
        this.route.snapshot.queryParamMap.get('team') === this.team)
    ) {
      this.clearDetail();
      void this.inspect(id);
    }
  }

  private async inspect(id: string, background = false) {
    const key = ++this.selection;
    clearTimeout(this.poll);
    this.inspecting = !background;
    this.detailError = '';
    try {
      const result = await this.request<Detail>('/' + encodeURIComponent(id));
      if (key !== this.selection) return;
      if (background && this.detail?.policy && result.policy) result.policy = this.detail.policy;
      this.detail = result;
      this.rows = this.rows.map((row) => (row.workflow_id === result.workflow_id ? result : row));
      if (!background && result.policy) {
        const active = new Set(result.viewers?.map((member) => member.user_id));
        result.policy.operators = result.policy.operators.filter((id) => active.has(id));
      }
      if (['dispatching', 'running'].includes(result.status)) {
        this.poll = setTimeout(() => {
          if (!this.submitting) void this.inspect(id, true);
        }, 6000);
      }
    } catch (e) {
      if (key !== this.selection) return;
      this.detailError = this.message(e);
      this.detail = undefined;
    } finally {
      if (key === this.selection) {
        this.inspecting = false;
        this.cd.markForCheck();
      }
    }
  }

  public reset() {
    this.search = this.eligibility = this.from = this.until = '';
    this.version = null;
  }

  public get filtered() {
    const term = this.search.trim().toLowerCase();
    return this.rows.filter((row) => {
      const day = row.failed_at.slice(0, 10);
      return (
        (this.history ? row.attempt_count > 0 : !['manual', 'completed'].includes(row.status)) &&
        (!this.from || day >= this.from) &&
        (!this.until || day <= this.until) &&
        (this.version === null || row.version === this.version) &&
        (!this.eligibility || (this.eligibility === 'blocked') === !!row.blocked) &&
        [
          row.name,
          row.step,
          row.error,
          row.workflow_id,
          row.run_id,
          row.definition_id,
          row.blocked,
        ].some((s) => s?.toLowerCase().includes(term))
      );
    });
  }

  public total(status: string) {
    return this.filtered.filter((row) => row.status === status).length;
  }

  public toggle(policy: Policy, id: string) {
    policy.operators = policy.operators.includes(id)
      ? policy.operators.filter((v) => v !== id)
      : [...policy.operators, id];
  }

  private async action<T>(action: string, body: unknown, success: (value: T) => void) {
    if (this.submitting || !this.detail) return;
    const key = ++this.selection;
    this.submitting = true;
    this.notice = this.detailError = this.confirmationError = '';
    clearTimeout(this.poll);
    const id = this.detail.workflow_id;
    try {
      const result = await this.request<T>('/' + encodeURIComponent(id) + '/' + action, body);
      if (key === this.selection) {
        this.submitting = false;
        success(result);
      }
    } catch (e) {
      if (key !== this.selection) return;
      if (this.preview) {
        this.stale = e instanceof HttpErrorResponse && [403, 404, 409].includes(e.status);
        this.confirmationError = this.message(e);
      } else if (this.correcting) {
        this.correctionError =
          e instanceof HttpErrorResponse && e.status === 422
            ? 'Provide a different complete input matching this published version’s schema.'
            : this.message(e);
      } else this.detailError = this.message(e);
    } finally {
      if (key === this.selection) {
        this.submitting = false;
        if (this.detail && ['dispatching', 'running'].includes(this.detail.status)) {
          this.poll = setTimeout(() => void this.inspect(id, true), 6000);
        }
      }
      this.cd.markForCheck();
    }
  }

  public save(policy: Policy) {
    void this.action<Policy>('policy', policy, () => {
      this.notice = 'Policy saved for this published version.';
      void this.list();
      void this.inspect(this.detail!.workflow_id);
    });
  }
  public correcting = false;
  public replacement = '';
  public correctionError = '';
  private corrected?: Record<string, unknown>;

  private resetCorrection() {
    this.correcting = false;
    this.corrected = undefined;
    this.replacement = this.correctionError = '';
  }

  public openCorrection() {
    this.resetCorrection();
    this.discard = this.stale = false;
    this.correcting = true;
    this.reason = this.evidence = this.confirmationError = '';
    this.cd.detectChanges();
    this.dialog.nativeElement.showModal();
  }

  public previewCorrection() {
    this.correctionError = '';
    try {
      const input: unknown = JSON.parse(this.replacement);
      if (input === null || typeof input !== 'object' || Array.isArray(input)) throw new Error();
      this.corrected = input as Record<string, unknown>;
    } catch {
      this.correctionError = 'Enter a complete JSON object.';
      return;
    }
    this.action<Preview>('preview', { method: 'correct', input: this.corrected }, (plan) => {
      this.preview = plan;
      this.correcting = false;
    });
  }

  public review(method: Method) {
    void this.action<Preview>('preview', { method }, (plan) => {
      this.preview = plan;
      this.discard = this.stale = false;
      this.reason = this.evidence = '';
      this.cd.detectChanges();
      this.dialog.nativeElement.showModal();
    });
  }

  public dismiss(force = false) {
    if (this.submitting) return;
    if (!force && (this.reason || this.evidence || this.replacement)) {
      this.discard = true;
      return;
    }
    this.dialog.nativeElement.close();
    this.preview = undefined;
    this.resetCorrection();
    if (this.stale) this.refresh();
  }

  public confirm(plan: Preview) {
    const body = {
      method: plan.method,
      ...(plan.method === 'correct' ? { input: this.corrected } : {}),
      preview: plan.preview,
      reason: this.reason.trim(),
      evidence: this.evidence.trim(),
    };
    void this.action<Attempt>('confirm', body, () => {
      this.dialog.nativeElement.close();
      this.preview = undefined;
      this.resetCorrection();
      this.notice =
        plan.method !== 'resolve'
          ? 'Attempt recorded. Follow its progress below.'
          : 'Manual resolution recorded.';
      void this.inspect(plan.plan.workflow_id);
    });
  }
}
