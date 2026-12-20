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
  retry_enabled?: boolean;
  enabled: boolean;
  operators: string[];
  max_attempts: number;
  window_days: number;
  revision: number;
}
interface Attempt {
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
type Method = 'retry' | 'restart' | 'resolve';
interface Preview {
  method: Method;
  preview: string;
  plan: Failure;
  expires: string;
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
  @ViewChild('dialog') dialog!: ElementRef<HTMLDialogElement>;
  private generation = 0;
  private selection = 0;
  private poll?: ReturnType<typeof setTimeout>;
  team = '';
  rows: Failure[] = [];
  next = '';
  history = false;
  search = '';
  version: number | null = null;
  from = '';
  until = '';
  eligibility = '';
  busy = false;
  inspecting = false;
  submitting = false;
  error = '';
  detailError = '';
  notice = '';
  detail?: Detail;
  preview?: Preview;
  reason = '';
  evidence = '';
  discard = false;
  confirmationError = '';
  stale = false;
  readonly labels: Record<string, string> = {
    unresolved: 'Unresolved',
    verification: 'Verify effects',
    dispatching: 'Starting',
    running: 'Recovering',
    completed: 'Recovered',
    manual: 'Resolved manually',
    not_started: 'Not started',
  };

  constructor() {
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
  private scope = '';

  private clearDetail() {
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
  async list(cursor = '') {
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
  select(id?: string) {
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
  refresh() {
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
  reset() {
    this.search = this.eligibility = this.from = this.until = '';
    this.version = null;
  }
  get filtered() {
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
  total(status: string) {
    return this.filtered.filter((row) => row.status === status).length;
  }
  toggle(policy: Policy, id: string) {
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
  save(policy: Policy) {
    void this.action<Policy>('policy', policy, () => {
      this.notice = 'Policy saved for this published version.';
      void this.list();
      void this.inspect(this.detail!.workflow_id);
    });
  }
  review(method: Method) {
    void this.action<Preview>('preview', { method }, (plan) => {
      this.preview = plan;
      this.discard = this.stale = false;
      this.reason = this.evidence = '';
      this.cd.detectChanges();
      this.dialog.nativeElement.showModal();
    });
  }
  dismiss(force = false) {
    if (this.submitting) return;
    if (!force && (this.reason || this.evidence)) {
      this.discard = true;
      return;
    }
    this.dialog.nativeElement.close();
    this.preview = undefined;
    if (this.stale) this.refresh();
  }
  confirm(plan: Preview) {
    const body = {
      method: plan.method,
      preview: plan.preview,
      reason: this.reason.trim(),
      evidence: this.evidence.trim(),
    };
    void this.action<Attempt>('confirm', body, () => {
      this.dialog.nativeElement.close();
      this.preview = undefined;
      this.notice =
        plan.method !== 'resolve'
          ? 'Attempt recorded. Follow its progress below.'
          : 'Manual resolution recorded.';
      void this.inspect(plan.plan.workflow_id);
    });
  }
}
