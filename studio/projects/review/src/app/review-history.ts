import { Component, computed, input, output, signal, OnInit, OnDestroy } from '@angular/core';
import { DatePipe } from '@angular/common';
import { ReviewSession } from './review-session';
import type { Task } from './review-desk';

interface Summary {
  workflow: string;
  run: string;
  definition: string;
  version: number;
  status: string;
  started_at: string;
  tags?: string[];
}
interface Node {
  sequence: number;
  parent?: number;
  step_id: string;
  name?: string;
  type: string;
  status: string;
  started_at: string;
  finished_at?: string;
}
interface Detail {
  activity?: { task: string; action: string; actor?: string; at: string; claim_until?: string }[];
  activity_truncated?: boolean;
  unreached: { id: string; name?: string; type: string }[] | null;
  summary: Summary;
  nodes: Node[] | null;
  omitted: number;
  tasks: Task[];
  decisions: {
    sequence: number;
    actor: string;
    operation: string;
    from_group?: string;
    group?: string;
    at: string;
  }[];
}

@Component({
  selector: 'rl-review-history',
  imports: [DatePipe],
  templateUrl: './review-history.html',
  styleUrl: './review-history.scss',
})
export class ReviewHistory implements OnInit, OnDestroy {
  public readonly session = input.required<ReviewSession>();
  public readonly team = input.required<string>();
  public readonly embedded = input(false);
  public readonly initial = input<Pick<Task, 'workflow' | 'run'>>();
  public readonly query = signal('');
  public readonly state = signal('');
  public readonly filtered = computed(() => {
    const q = this.query().trim().toLowerCase();
    return this.rows().filter(
      (r) =>
        (!this.state() || r.status === this.state()) &&
        [r.definition, r.workflow, r.run, ...(r.tags || [])].some((v) =>
          v.toLowerCase().includes(q),
        ),
    );
  });
  public readonly statuses = computed(() => [...new Set(this.rows().map((r) => r.status))].sort());
  public readonly related = computed(() => {
    const here = this.detail()?.summary;
    if (!here?.tags?.length) return [];
    return this.rows()
      .filter((r) => r.run !== here.run && r.tags?.some((tag) => here.tags!.includes(tag)))
      .slice(0, 5);
  });
  public readonly outcome: Record<string, string> = {
    open: 'Received',
    claim: 'Claimed',
    'save-draft': 'Draft saved',
    escalate: 'Handed off',
    timeout: 'Timed out',
    cancel: 'Cancelled',
    approve: 'Approved',
    reject: 'Rejected',
    submit: 'Submitted',
    confirm: 'Confirmed',
    submit_file: 'File submitted',
  };
  public readonly review = output<Task>();
  public readonly rows = signal<Summary[]>([]);
  public readonly detail = signal<Detail | undefined>(undefined);
  public readonly error = signal('');
  public readonly busy = signal(false);
  public readonly next = signal(0);
  private destroyed = false;
  private timer?: ReturnType<typeof setInterval>;
  private selected?: Pick<Summary, 'workflow' | 'run'>;
  private generation = 0;

  public async ngOnInit() {
    if (!this.embedded()) await this.page(0);
    const t = this.initial();
    if (t && !this.destroyed) await this.open(t);
    if (this.destroyed) return;
    this.timer = setInterval(() => {
      if (this.selected && !document.hidden && !this.busy()) void this.open(this.selected);
    }, 5000);
  }

  public ngOnDestroy() {
    this.destroyed = true;
    this.generation++;
    this.selected = undefined;
    clearInterval(this.timer);
  }

  private path() {
    return 'teams/' + encodeURIComponent(this.team()) + '/runs';
  }

  public async page(offset: number) {
    this.busy.set(true);
    try {
      const data = await this.session().call<{ runs: Summary[]; next: number }>(
        this.path() + '?offset=' + offset,
      );
      if (this.destroyed) return;
      this.rows.update((previous) =>
        offset
          ? [...previous, ...data.runs.filter((r) => !previous.some((p) => p.run === r.run))]
          : data.runs,
      );
      this.next.set(data.next);
      this.error.set('');
    } catch (e) {
      this.rows.set([]);
      this.detail.set(undefined);
      this.error.set(String(e));
    } finally {
      this.busy.set(false);
    }
  }

  public async open(s: Pick<Summary, 'workflow' | 'run'>) {
    const id = ++this.generation;
    if (this.selected?.run !== s.run) this.detail.set(undefined);
    this.selected = s;
    this.busy.set(true);
    try {
      const result = await this.session().call<Detail>(
        this.path() + '/' + encodeURIComponent(s.workflow) + '?run=' + encodeURIComponent(s.run),
      );
      if (id === this.generation) {
        this.detail.set(result);
        this.error.set('');
        this.rows.update((rows) => rows.map((row) => (row.run === s.run ? result.summary : row)));
      }
    } catch (e) {
      if (id === this.generation) {
        this.detail.set(undefined);
        this.rows.set([]);
        this.error.set(String(e));
      }
    } finally {
      if (id === this.generation) this.busy.set(false);
    }
  }
}
